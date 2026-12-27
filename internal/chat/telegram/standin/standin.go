// Package standin is a stand-in for Telegram's Bot API, for the tests and the
// test hub, so that neither ever calls Telegram.
//
// Any token is a bot's, except one that begins with 401, which is refused,
// and one that begins with 409, which another program reads. As at Telegram,
// a message stays until a getUpdates asks past it, and a second getUpdates
// ends the first with 409.
//
// A message from a phone is put in with Say, or over HTTP:
//
//	curl -d '{"text":"hello"}' <address>/control/say
//	curl <address>/control/sent
//
// A file goes the same way, with its kind and its bytes in base64; text is
// then the caption, and messages with one album name arrive as Telegram's
// albums do:
//
//	curl -d '{"kind":"photo","file":"iVBORw0K...","text":"look"}' <address>/control/say
//
// and a button of a sent message is pressed with its id and the button's data:
//
//	curl -d '{"message_id":2,"data":"yes"}' <address>/control/press
package standin

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

// Sent is a message the bot sent, as it stands now.
type Sent struct {
	Chat int64  `json:"chat_id"`
	Text string `json:"text"`
	ID   int64  `json:"message_id"`
	// Buttons are the data of its buttons, in order; Labels their words.
	Buttons []string `json:"buttons,omitempty"`
	Labels  []string `json:"labels,omitempty"`
	// Entities are its formatting, as Telegram got it.
	Entities []Entity `json:"entities,omitempty"`
	// Of a file: the method that sent it, its name and what it holds. Text
	// is its caption.
	Method string `json:"method,omitempty"`
	File   string `json:"file,omitempty"`
	Data   []byte `json:"-"`
}

// Entity is one formatted place of a message, counted in UTF-16 units.
type Entity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}

// takes says whether Telegram would take these entities on text: inside it,
// no half of a character, and nested as it allows. rig-roll sends no other
// kinds, and no code inside a quote.
func takes(text string, entities []Entity) bool {
	u := utf16.Encode([]rune(text))
	inside := func(i int) bool { return i <= 0 || i >= len(u) || u[i] < 0xdc00 || u[i] > 0xdfff }
	code := func(e Entity) bool { return e.Type == "code" || e.Type == "pre" }
	for i, a := range entities {
		end := a.Offset + a.Length
		if !slices.Contains([]string{"bold", "code", "pre", "expandable_blockquote"}, a.Type) ||
			a.Offset < 0 || a.Length <= 0 || end > len(u) || !inside(a.Offset) || !inside(end) {
			return false
		}
		for _, b := range entities[i+1:] {
			last := b.Offset + b.Length
			if end <= b.Offset || last <= a.Offset {
				continue
			}
			holds := a.Offset <= b.Offset && last <= end || b.Offset <= a.Offset && end <= last
			// Only bold nests: not with code, and a quote not in a quote.
			if !holds || code(a) || code(b) || a.Type != "bold" && b.Type != "bold" {
				return false
			}
		}
	}
	return true
}

// From is who a message is from. The zero value is one person, ID 1000, in
// his private chat with the bot.
type From struct {
	Text  string `json:"text"`
	User  int64  `json:"user"`
	Chat  int64  `json:"chat"`
	Group bool   `json:"group"`
	// Kind makes a message with a file: photo, document, video, voice,
	// animation, sticker, audio or video_note. File is what it holds, Size
	// what it says it holds (0: that of File), Mime what a document says it
	// is, Album its media_group_id.
	Kind  string `json:"kind"`
	File  []byte `json:"file"`
	Size  int64  `json:"size"`
	Mime  string `json:"mime"`
	Album string `json:"album"`
	// ReplyTo is the message_id of the message this one answers.
	ReplyTo int64 `json:"reply_to"`
}

type update map[string]any

// Server is the stand-in; it is an http.Handler.
type Server struct {
	mu      sync.Mutex
	updates []update
	seq     int
	sent    []Sent
	acks    []string      // what each answered press said, oldest first
	reader  int           // the number of the latest getUpdates
	news    chan struct{} // closed when something changes
	fail    map[string][]int
	menu    []string // the commands of the bot's menu
	files   map[string][]byte
	said    map[int64]map[string]any // the phone's messages, by message_id
	fetched []string                 // the files asked for with getFile
}

// New makes an empty stand-in.
func New() *Server { return &Server{news: make(chan struct{}), fail: map[string][]int{}} }

func (s *Server) changed() {
	close(s.news)
	s.news = make(chan struct{})
}

// who fills in the sender and the chat of f.
func who(f From) (from, chat map[string]any) {
	if f.User == 0 {
		f.User = 1000
	}
	if f.Chat == 0 {
		f.Chat = f.User
	}
	kind := "private"
	if f.Group {
		kind = "group"
	}
	return map[string]any{"id": f.User, "first_name": "Ann"}, map[string]any{"id": f.Chat, "type": kind}
}

// Say puts a message in the bot's line and gives its message_id.
func (s *Server) Say(f From) int64 {
	from, chat := who(f)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	m := map[string]any{"message_id": s.seq, "from": from, "chat": chat}
	switch {
	case f.Kind != "":
		s.attach(m, f)
	default:
		m["text"] = f.Text
	}
	if s.said == nil {
		s.said = map[int64]map[string]any{}
	}
	s.said[int64(s.seq)] = maps.Clone(m) // before its own reply_to_message
	if f.ReplyTo != 0 {
		m["reply_to_message"] = s.replied(f.ReplyTo)
	}
	s.updates = append(s.updates, update{"update_id": s.seq, "message": m})
	s.changed()
	return int64(s.seq)
}

// replied is the message with this number as Telegram puts it in
// reply_to_message: who wrote it, and its text or a file's caption. Call with
// s.mu held.
func (s *Server) replied(id int64) map[string]any {
	if m, ok := s.said[id]; ok {
		return m
	}
	m := map[string]any{"message_id": id}
	if i := slices.IndexFunc(s.sent, func(x Sent) bool { return x.ID == id }); i >= 0 {
		m["from"] = map[string]any{"id": 1, "is_bot": true, "first_name": "rig-roll"}
		key := "text"
		if s.sent[i].Method != "" {
			key = "caption"
		}
		if s.sent[i].Text != "" {
			m[key] = s.sent[i].Text
		}
	}
	return m
}

// attach puts a file on the message m, as Telegram describes it. Call with
// s.mu held.
func (s *Server) attach(m map[string]any, f From) {
	id := "file" + strconv.Itoa(s.seq)
	if s.files == nil {
		s.files = map[string][]byte{}
	}
	s.files[id] = f.File
	size := f.Size
	if size == 0 {
		size = int64(len(f.File))
	}
	file := map[string]any{"file_id": id, "file_size": size}
	if f.Mime != "" {
		file["mime_type"] = f.Mime
	}
	switch f.Kind {
	case "photo": // several sizes, the largest last
		m["photo"] = []any{map[string]any{"file_id": "small" + id, "file_size": 10, "width": 90, "height": 90},
			map[string]any{"file_id": id, "file_size": size, "width": 900, "height": 900}}
	case "animation": // with document too, as at Telegram
		m["animation"], m["document"] = file, file
	default:
		m[f.Kind] = file
	}
	if f.Text != "" {
		m["caption"] = f.Text
	}
	if f.Album != "" {
		m["media_group_id"] = f.Album
	}
}

// Fetched are the files asked for with getFile, oldest first.
func (s *Server) Fetched() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.fetched)
}

// download hands out a file, at the address getFile gave. Fail("download", …)
// makes it fail.
func (s *Server) download(w http.ResponseWriter, r *http.Request, path string) {
	if status, ok := s.failing("download"); ok {
		switch status {
		case 0:
			panic(http.ErrAbortHandler)
		case Hang:
			<-r.Context().Done()
		default:
			http.Error(w, http.StatusText(status), status)
		}
		return
	}
	s.mu.Lock()
	data, ok := s.files[strings.TrimPrefix(path, "files/")]
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Write(data)
}

// Press puts a press of a button in the bot's line: data of the message with
// this id. A button that is gone can still be pressed, as on a phone that
// has not heard of the change yet.
func (s *Server) Press(f From, message int64, data string) {
	from, chat := who(f)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	s.updates = append(s.updates, update{"update_id": s.seq, "callback_query": map[string]any{
		"id": strconv.Itoa(s.seq), "from": from, "data": data,
		"message": map[string]any{"message_id": message, "chat": chat},
	}})
	s.changed()
}

// Acks are what the answered presses were told, oldest first.
func (s *Server) Acks() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.acks...)
}

// Sent are the messages the bot sent, oldest first.
func (s *Server) Sent() []Sent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Sent{}, s.sent...)
}

// Commands are the names in the bot's menu.
func (s *Server) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.menu...)
}

// Hang is a Fail that never answers: the call ends when its caller gives up.
const Hang = -1

// Failing is how many of method's failures are still to come.
func (s *Server) Failing(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.fail[method])
}

// Fail makes the next call of method answer with this HTTP status; status 0
// cuts the connection, as a lost network does.
func (s *Server) Fail(method string, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail[method] = append(s.fail[method], status)
}

// Recover forgets the failures still to come.
func (s *Server) Recover() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = map[string][]int{}
}

func (s *Server) failing(method string) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.fail[method]
	if len(q) == 0 {
		return 0, false
	}
	s.fail[method] = q[1:]
	return q[0], true
}

func answer(w http.ResponseWriter, status int, result any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	body := map[string]any{"ok": status == 200, "result": result}
	if status != 200 {
		body = map[string]any{"ok": false, "error_code": status, "description": http.StatusText(status), "parameters": map[string]any{"retry_after": 1}}
	}
	json.NewEncoder(w).Encode(body)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/control/say":
		var f From
		if json.NewDecoder(r.Body).Decode(&f) != nil {
			answer(w, 400, nil)
			return
		}
		s.Say(f)
		answer(w, 200, true)
		return
	case "/control/press":
		var in struct {
			From
			Message int64  `json:"message_id"`
			Data    string `json:"data"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			answer(w, 400, nil)
			return
		}
		s.Press(in.From, in.Message, in.Data)
		answer(w, 200, true)
		return
	case "/control/sent":
		answer(w, 200, s.Sent())
		return
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, "/file/bot"); ok {
		_, path, _ := strings.Cut(rest, "/")
		s.download(w, r, path)
		return
	}
	token, method, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/bot"), "/")
	if !ok {
		answer(w, 404, nil)
		return
	}
	var in struct {
		Offset  int    `json:"offset"`
		Timeout int    `json:"timeout"`
		ChatID  int64  `json:"chat_id"`
		Text    string `json:"text"`
		Message int64  `json:"message_id"`
		Ack     string `json:"callback_query_id"`
		File    string `json:"file_id"`
		// Entities format the text; ParseMode is refused, so that no
		// words are ever read as markup.
		Entities  []Entity `json:"entities"`
		ParseMode string   `json:"parse_mode"`
		Menu      []struct {
			Command string `json:"command"`
		} `json:"commands"`
		Markup struct {
			Rows [][]struct {
				Text string `json:"text"`
				Data string `json:"callback_data"`
			} `json:"inline_keyboard"`
		} `json:"reply_markup"`
	}
	var file Sent // of sendPhoto and sendDocument
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		field := "document"
		if method == "sendPhoto" {
			field = "photo"
		}
		f, head, err := r.FormFile(field)
		if err != nil {
			answer(w, 400, nil)
			return
		}
		data, _ := io.ReadAll(f)
		chat, _ := strconv.ParseInt(r.FormValue("chat_id"), 10, 64)
		file = Sent{Chat: chat, Text: r.FormValue("caption"), Method: method, File: head.Filename, Data: data}
	} else {
		json.NewDecoder(r.Body).Decode(&in)
	}
	if status, ok := s.failing(method); ok {
		switch status {
		case 0:
			panic(http.ErrAbortHandler)
		case Hang:
			<-r.Context().Done()
		case http.StatusRequestEntityTooLarge:
			// Telegram's front answers this one, not with JSON.
			http.Error(w, "<html>413 Request Entity Too Large</html>", status)
		default:
			answer(w, status, nil)
		}
		return
	}
	var buttons, labels []string
	for _, row := range in.Markup.Rows {
		for _, b := range row {
			buttons, labels = append(buttons, b.Data), append(labels, b.Text)
		}
	}
	switch {
	case strings.HasPrefix(token, "401"):
		answer(w, 401, nil)
	case method == "getMe":
		answer(w, 200, map[string]any{"id": 1, "is_bot": true, "username": "standin_bot"})
	case method == "getFile":
		s.mu.Lock()
		s.fetched = append(s.fetched, in.File)
		data, ok := s.files[in.File]
		s.mu.Unlock()
		if !ok {
			answer(w, 400, nil)
			return
		}
		answer(w, 200, map[string]any{"file_id": in.File, "file_size": len(data), "file_path": "files/" + in.File})
	case method == "sendMessage":
		if in.Text == "" || len(utf16.Encode([]rune(in.Text))) > 4096 || in.ParseMode != "" || !takes(in.Text, in.Entities) {
			answer(w, 400, nil)
			return
		}
		s.mu.Lock()
		s.seq++
		m := Sent{Chat: in.ChatID, Text: in.Text, ID: int64(s.seq), Buttons: buttons, Labels: labels, Entities: in.Entities}
		s.sent = append(s.sent, m)
		s.mu.Unlock()
		answer(w, 200, map[string]any{"message_id": m.ID})
	case method == "sendPhoto" || method == "sendDocument":
		if len(file.Data) == 0 || len(utf16.Encode([]rune(file.Text))) > 1024 {
			answer(w, 400, nil)
			return
		}
		s.mu.Lock()
		s.seq++
		file.ID = int64(s.seq)
		s.sent = append(s.sent, file)
		s.mu.Unlock()
		answer(w, 200, map[string]any{"message_id": file.ID})
	case method == "editMessageText":
		s.mu.Lock()
		i := slices.IndexFunc(s.sent, func(m Sent) bool { return m.ID == in.Message && m.Chat == in.ChatID })
		// As at Telegram: nothing to change is an error too.
		ok := i >= 0 && in.Text != "" && len(utf16.Encode([]rune(in.Text))) <= 4096 && in.ParseMode == "" && takes(in.Text, in.Entities) &&
			(s.sent[i].Text != in.Text || !slices.Equal(s.sent[i].Buttons, buttons) || !slices.Equal(s.sent[i].Entities, in.Entities))
		if ok {
			s.sent[i].Text, s.sent[i].Buttons, s.sent[i].Labels, s.sent[i].Entities = in.Text, buttons, labels, in.Entities
		}
		s.mu.Unlock()
		if !ok {
			answer(w, 400, nil)
			return
		}
		answer(w, 200, map[string]any{})
	case method == "setMyCommands":
		s.mu.Lock()
		s.menu = nil
		for _, c := range in.Menu {
			s.menu = append(s.menu, c.Command)
		}
		s.mu.Unlock()
		answer(w, 200, true)
	case method == "answerCallbackQuery":
		s.mu.Lock()
		s.acks = append(s.acks, in.Text)
		s.mu.Unlock()
		answer(w, 200, true)
	case method == "getUpdates" && strings.HasPrefix(token, "409"):
		answer(w, 409, nil)
	case method == "getUpdates":
		s.getUpdates(w, r, in.Offset, time.Duration(in.Timeout)*time.Second)
	default:
		answer(w, 404, nil)
	}
}

func (s *Server) getUpdates(w http.ResponseWriter, r *http.Request, offset int, wait time.Duration) {
	over := time.After(wait)
	s.mu.Lock()
	s.reader++
	me := s.reader
	s.changed()
	for {
		if me != s.reader {
			s.mu.Unlock()
			answer(w, 409, nil)
			return
		}
		if offset > 0 {
			kept := s.updates[:0:0]
			for _, u := range s.updates {
				if u["update_id"].(int) >= offset {
					kept = append(kept, u)
				}
			}
			s.updates = kept
		}
		if len(s.updates) > 0 {
			break
		}
		news := s.news
		s.mu.Unlock()
		select {
		case <-news:
		case <-over:
			answer(w, 200, []update{})
			return
		case <-r.Context().Done():
			return
		}
		s.mu.Lock()
	}
	got := append([]update{}, s.updates...)
	s.mu.Unlock()
	answer(w, 200, got)
}

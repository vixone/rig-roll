// Package telegram is chat's Service on Telegram's Bot API
// (core.telegram.org/bots/api). rig-roll asks for messages (getUpdates, long
// polling), so no address is opened on this computer.
//
// The token is part of every address Telegram is called at, the one a file is
// downloaded from too, so no error here
// carries the address or anything Go or the network said about it.
package telegram

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"rigroll/internal/chat"
)

const (
	real = "https://api.telegram.org"
	// poll is how long Telegram holds a getUpdates that has nothing.
	poll = 50 * time.Second
)

// Bot calls the Bot API.
type Bot struct {
	base string
	http *http.Client
}

// New calls Telegram. standIn, when it is an address on this computer, is
// called instead: the test hub and the tests use one (standin).
func New(standIn string) *Bot {
	base := real
	if u, err := url.Parse(standIn); err == nil && u.Scheme == "http" {
		if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsLoopback() {
			base = strings.TrimRight(standIn, "/")
		}
	}
	return &Bot{base: base, http: &http.Client{
		// The token goes nowhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (b *Bot) call(ctx context.Context, wait time.Duration, token, method string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return b.post(ctx, token, method, "application/json", body, out)
}

// post sends one request, which ctx ends, and reads Telegram's answer.
func (b *Bot) post(ctx context.Context, token, method, kind string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.base+"/bot"+token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return chat.ErrUnreachable
	}
	req.Header.Set("Content-Type", kind)
	resp, err := b.http.Do(req)
	if err != nil {
		return chat.ErrUnreachable
	}
	defer resp.Body.Close()
	// Before the body is read: this answer may not be JSON.
	if resp.StatusCode == http.StatusRequestEntityTooLarge {
		return chat.ErrTooBig
	}
	var r struct {
		OK         bool            `json:"ok"`
		Result     json.RawMessage `json:"result"`
		Parameters struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&r); err != nil {
		return chat.ErrUnreachable
	}
	if r.OK {
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(r.Result, out); err != nil {
			return chat.ErrUnreachable
		}
		return nil
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusNotFound:
		return chat.ErrRefused
	case http.StatusConflict:
		return chat.ErrTaken
	case http.StatusBadRequest, http.StatusForbidden:
		return chat.ErrRejected
	case http.StatusTooManyRequests:
		return chat.RetryAfter(time.Duration(max(r.Parameters.RetryAfter, 1)) * time.Second)
	}
	return fmt.Errorf("Telegram answered with error %d", resp.StatusCode)
}

func (b *Bot) Name() string { return "Telegram" }

// Longest is Telegram's limit of one message.
func (b *Bot) Longest() int { return 4096 }

func (b *Bot) Check(ctx context.Context, token string) (string, error) {
	var me struct {
		Username string `json:"username"`
	}
	err := b.call(ctx, 15*time.Second, token, "getMe", struct{}{}, &me)
	return me.Username, err
}

type user struct {
	ID       int64  `json:"id"`
	First    string `json:"first_name"`
	Username string `json:"username"`
}

type message struct {
	ID   int64  `json:"message_id"`
	Text string `json:"text"`
	From user   `json:"from"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	// ReplyTo is the whole message this one answers.
	ReplyTo *message `json:"reply_to_message"`
	// What is not words: Caption is then what is written under it, and
	// Group names the album it is part of. A photo comes in several sizes,
	// the largest last. An animation has document set too.
	Caption   string     `json:"caption"`
	Group     string     `json:"media_group_id"`
	Photo     []document `json:"photo"`
	Document  *document  `json:"document"`
	Animation *document  `json:"animation"`
	Video     *document  `json:"video"`
	Voice     *document  `json:"voice"`
	VideoNote *document  `json:"video_note"`
	Audio     *document  `json:"audio"`
	Sticker   *document  `json:"sticker"`
}

type document struct {
	ID   string `json:"file_id"`
	Size int64  `json:"file_size"`
	Mime string `json:"mime_type"`
}

// attached is what a message holds besides words, nil for none. What rig-roll
// may take is a photo or a file; Other names what it does not.
func (x *message) attached() []chat.Attached {
	other := ""
	switch {
	// A GIF sent as a file may be called an animation.
	case x.Animation != nil && x.Animation.Mime != "image/gif":
		other = "an animation"
	case len(x.Photo) > 0:
		p := x.Photo[len(x.Photo)-1]
		return []chat.Attached{{File: p.ID, Size: p.Size}}
	case x.Document != nil:
		return []chat.Attached{{File: x.Document.ID, Size: x.Document.Size}}
	case x.Video != nil:
		other = "a video"
	case x.Voice != nil:
		other = "a voice message"
	case x.VideoNote != nil:
		other = "a video message"
	case x.Audio != nil:
		other = "an audio file"
	case x.Sticker != nil:
		other = "a sticker"
	default:
		return nil
	}
	return []chat.Attached{{Other: other}}
}

type update struct {
	ID      int64    `json:"update_id"`
	Message *message `json:"message"`
	// Press is a button of one of the bot's messages (Message).
	Press *struct {
		ID      string   `json:"id"`
		From    user     `json:"from"`
		Data    string   `json:"data"`
		Message *message `json:"message"`
	} `json:"callback_query"`
}

func (b *Bot) Receive(ctx context.Context, token string, after int64) ([]chat.Message, error) {
	in := map[string]any{"timeout": int(poll / time.Second), "allowed_updates": []string{"message", "callback_query"}}
	if after != 0 {
		in["offset"] = after + 1
	}
	var ups []update
	// Longer than the poll: a connection that died in the computer's sleep
	// is given up.
	if err := b.call(ctx, poll+15*time.Second, token, "getUpdates", in, &ups); err != nil {
		return nil, err
	}
	out := make([]chat.Message, 0, len(ups))
	for _, u := range ups {
		m := chat.Message{Seq: u.ID}
		if x := u.Message; x != nil {
			m.ID, m.Text, m.Chat, m.From, m.Private = x.ID, cmp.Or(x.Text, x.Caption), x.Chat.ID, x.From.ID, x.Chat.Type == "private"
			m.Attached, m.Group = x.attached(), x.Group
			m.Name = x.From.First
			if x.From.Username != "" {
				m.Name = strings.TrimSpace(m.Name + " (@" + x.From.Username + ")")
			}
			if r := x.ReplyTo; r != nil {
				m.ReplyTo = r.ID
				if r.From.ID != x.From.ID { // his own is not quoted
					m.Quote = cmp.Or(r.Text, r.Caption)
				}
			}
		}
		if p := u.Press; p != nil && p.Message != nil {
			x := p.Message
			m.ID, m.Chat, m.From, m.Private = x.ID, x.Chat.ID, p.From.ID, x.Chat.Type == "private"
			m.Press, m.PressID = p.Data, p.ID
		}
		out = append(out, m)
	}
	return out, nil
}

// Send sends plain words and says where they are formatted (entities): no
// parse_mode, so nothing in them is read as markup.
func (b *Bot) Send(ctx context.Context, token string, to int64, text chat.Text, buttons []chat.Button) (int64, error) {
	var sent struct {
		ID int64 `json:"message_id"`
	}
	err := b.call(ctx, 15*time.Second, token, "sendMessage", words(map[string]any{"chat_id": to}, text, buttons), &sent)
	return sent.ID, err
}

// Download asks getFile where the file is and fetches it from there. That
// address holds the token: every error here is one of our own.
func (b *Bot) Download(ctx context.Context, token, file string, limit int) ([]byte, error) {
	var f struct {
		Path string `json:"file_path"`
		Size int    `json:"file_size"`
	}
	if err := b.call(ctx, 15*time.Second, token, "getFile", map[string]any{"file_id": file}, &f); err != nil {
		return nil, err
	}
	if f.Size > limit {
		return nil, chat.ErrTooBig
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.base+"/file/bot"+token+"/"+(&url.URL{Path: f.Path}).EscapedPath(), nil)
	if err != nil {
		return nil, errDownload
	}
	resp, err := b.http.Do(req)
	if err != nil {
		return nil, chat.ErrUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		return nil, chat.RetryAfter(time.Duration(max(seconds, 1)) * time.Second)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errDownload
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	switch {
	case err != nil:
		return nil, errDownload
	case len(data) > limit:
		return nil, chat.ErrTooBig
	}
	return data, nil
}

var errDownload = errors.New("Telegram did not hand out the file")

// Largest are Telegram's limits of a file and of a photo.
func (b *Bot) Largest() (file, photo int) { return 50 << 20, 10 << 20 }

// SendFile uploads a file, as a photo or as a document, with a caption of at
// most 1024 units. ctx ends it: how long it takes depends on its size.
func (b *Bot) SendFile(ctx context.Context, token string, to int64, u chat.Upload) (int64, error) {
	method, field := "sendDocument", "document"
	if u.Photo {
		method, field = "sendPhoto", "photo"
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	// Writing into memory does not fail.
	w.WriteField("chat_id", strconv.FormatInt(to, 10))
	w.WriteField("caption", u.Caption)
	part, err := w.CreateFormFile(field, u.Name)
	if err != nil {
		return 0, err
	}
	part.Write(u.Data)
	w.Close()
	var sent struct {
		ID int64 `json:"message_id"`
	}
	err = b.post(ctx, token, method, w.FormDataContentType(), body.Bytes(), &sent)
	return sent.ID, err
}

// Edit rewrites a message the bot sent. Without buttons it loses those it
// had.
func (b *Bot) Edit(ctx context.Context, token string, to, id int64, text chat.Text, buttons []chat.Button) error {
	return b.call(ctx, 15*time.Second, token, "editMessageText", words(map[string]any{"chat_id": to, "message_id": id}, text, buttons), nil)
}

// Ack ends a press: the phone stops waiting and shows text, if any.
func (b *Bot) Ack(ctx context.Context, token, press, text string) error {
	return b.call(ctx, 15*time.Second, token, "answerCallbackQuery", map[string]any{"callback_query_id": press, "text": text}, nil)
}

// SetCommands sets the commands the bot's menu lists.
func (b *Bot) SetCommands(ctx context.Context, token string, commands []chat.Command) error {
	list := make([]map[string]string, len(commands))
	for i, c := range commands {
		list[i] = map[string]string{"command": c.Name, "description": c.About}
	}
	return b.call(ctx, 15*time.Second, token, "setMyCommands", map[string]any{"commands": list}, nil)
}

// entity is one formatted place, counted in UTF-16 units.
type entity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}

// entities are t's marks as Telegram takes them. It allows no code inside a
// quote, and no bold around or inside code: that one is cut around it.
func entities(t chat.Text) (out []entity) {
	units := func(i int) (n int) {
		for _, r := range t.Text[:i] {
			n += utf16.RuneLen(r)
		}
		return n
	}
	add := func(kind string, from, to int) {
		if from < to {
			out = append(out, entity{kind, units(from), units(to) - units(from)})
		}
	}
	var quoted, code []chat.Mark
	for _, m := range t.Marks {
		if m.Kind == chat.Details {
			quoted = append(quoted, m)
			add("expandable_blockquote", m.At, m.At+m.Len)
		}
	}
	for _, m := range t.Marks {
		inQuote := slices.ContainsFunc(quoted, func(q chat.Mark) bool { return m.At < q.At+q.Len && q.At < m.At+m.Len })
		if (m.Kind == chat.Code || m.Kind == chat.Block) && !inQuote {
			kind := "code"
			if m.Kind == chat.Block || strings.Contains(t.Text[m.At:m.At+m.Len], "\n") {
				kind = "pre"
			}
			code = append(code, m)
			add(kind, m.At, m.At+m.Len)
		}
	}
	slices.SortFunc(code, func(a, b chat.Mark) int { return a.At - b.At })
	for _, m := range t.Marks {
		if m.Kind != chat.Bold {
			continue
		}
		from, to := m.At, m.At+m.Len
		for _, c := range code {
			if c.At < to && from < c.At+c.Len {
				add("bold", from, min(c.At, to))
				from = c.At + c.Len
			}
		}
		add("bold", from, to)
	}
	return out
}

// words adds a message's text, its formatting and its buttons: two in one
// row, more one under another.
func words(in map[string]any, text chat.Text, buttons []chat.Button) map[string]any {
	in["text"] = text.Text
	if e := entities(text); len(e) > 0 {
		in["entities"] = e
	}
	if len(buttons) == 0 {
		return in
	}
	row := make([]map[string]string, len(buttons))
	for i, x := range buttons {
		row[i] = map[string]string{"text": x.Text, "callback_data": x.Data}
	}
	rows := [][]map[string]string{row}
	if len(row) > 2 {
		rows = slices.Collect(slices.Chunk(row, 1))
	}
	in["reply_markup"] = map[string]any{"inline_keyboard": rows}
	return in
}

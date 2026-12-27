package usage

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The categories of what a context holds, in the order they are drawn.
const (
	catPi     = iota // Pi's own system prompt
	catTools         // tool definitions
	catPrompt        // rig-roll's prompt
	catIn            // messages to the seat
	catOut           // the seat's replies
	catRes           // tool results
	cats
)

// Conv is one conversation: its requests, and every item that was ever in
// its context. The items' texts are asked for one by one (Text).
type Conv struct {
	ID       string    `json:"id"`
	Model    string    `json:"model"`
	Thinking string    `json:"thinking"`
	Cost     float64   `json:"cost"`
	Requests []Request `json:"requests"`
	Marks    []Mark    `json:"marks"`
	Items    []Item    `json:"items"`
}

// Request is one call to the model.
type Request struct {
	At      int64   `json:"at"` // ms
	Context int     `json:"context"`
	Output  int     `json:"output"`
	Cost    float64 `json:"cost"`
	Cached  float64 `json:"cached"` // the share read from the cache
	// By is the size of each category. Pi reports the whole only: the parts
	// are estimated from their length and scaled to it by Scale.
	By    [cats]int `json:"by"`
	Scale float64   `json:"scale"`
}

// Mark is something that happened before a request.
type Mark struct {
	Request int    `json:"request"`
	At      int64  `json:"at"`
	Kind    string `json:"kind"` // turn, resend, compact, model
	Task    string `json:"task,omitempty"`
	Why     string `json:"why,omitempty"` // of a turn to the Lead: size, report, owner, retro, ...
	Text    string `json:"text,omitempty"`
}

// Item is one thing in the context.
type Item struct {
	ID    int    `json:"id"`
	Cat   int    `json:"cat"`
	Label string `json:"label"`
	At    int64  `json:"at"`
	// From is the first request it was part of (the number of requests when
	// it came after the last one), Until the first it was gone from, or -1.
	From  int `json:"from"`
	Until int `json:"until"`
	Size  int `json:"size"` // estimated tokens, before Scale
	// Kind is text, thinking or call for a reply; the reason of a message.
	Kind   string `json:"kind,omitempty"`
	Tool   string `json:"tool,omitempty"`
	Task   string `json:"task,omitempty"`
	Failed bool   `json:"failed,omitempty"`
	// Copy counts how often rig-roll's prompt was sent, for its parts;
	// Changed says the part differs from the copy before.
	Copy    int  `json:"copy,omitempty"`
	Changed bool `json:"changed,omitempty"`
	// Removed is set on a tool's definition that was taken away later: the
	// number of the first request without the tool, plus one. Its text stays
	// in the context, since Pi only adds to a conversation.
	Removed int `json:"removed,omitempty"`

	entry string // the file's id of its line
	text  string
}

type parsed struct {
	size    int64
	changed time.Time
	conv    *Conv
}

// kept is how many opened conversations stay in memory.
const kept = 4

// HandoverOpening is how factory.HandoverPrompt begins: a conversation shows
// the request for a handover note as one.
const HandoverOpening = "You are about to continue in a fresh session"

// errNoConversation is given for a session with no file.
var errNoConversation = errors.New("There is no such conversation.")

// ErrNoItem is given for an item a conversation does not have.
var ErrNoItem = errors.New("There is no such item in this conversation.")

// Conversation reads one conversation in full.
func (x *Index) Conversation(id string) (*Conv, error) {
	path, info, err := x.find(id)
	if err != nil {
		return nil, err
	}
	x.mu.Lock()
	if p := x.convs[id]; p != nil && p.size == info.Size() && p.changed.Equal(info.ModTime()) {
		x.mu.Unlock()
		return p.conv, nil
	}
	x.mu.Unlock()
	c, err := readConv(path, id)
	if err != nil {
		return nil, err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.convs == nil {
		x.convs = map[string]*parsed{}
	}
	if x.convs[id] == nil {
		x.convSeen = append(x.convSeen, id)
		if len(x.convSeen) > kept {
			delete(x.convs, x.convSeen[0])
			x.convSeen = x.convSeen[1:]
		}
	}
	x.convs[id] = &parsed{info.Size(), info.ModTime(), c}
	return c, nil
}

// find gives the file of a session. The id is only compared with the names
// in the folder, never made into a path.
func (x *Index) find(id string) (string, fs.FileInfo, error) {
	entries, err := os.ReadDir(x.Dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", nil, err
	}
	for _, e := range slices.Backward(entries) { // the newest first
		if id != "" && !e.IsDir() && sessionID(e.Name()) == id {
			info, err := e.Info()
			return filepath.Join(x.Dir, e.Name()), info, err
		}
	}
	for _, e := range x.removed() {
		if id != "" && sessionID(sessionOf(e.Name())) == id {
			return "", nil, errRemoved
		}
	}
	return "", nil, errNoConversation
}

// Text is an item's full text.
func (c *Conv) Text(item int) (string, bool) {
	if item < 0 || item >= len(c.Items) {
		return "", false
	}
	return c.Items[item].text, true
}

// Find gives the items whose name or text holds the words.
func (c *Conv) Find(words string) []int {
	out := []int{}
	words = strings.ToLower(strings.TrimSpace(words))
	if words == "" {
		return out
	}
	for _, it := range c.Items {
		if strings.Contains(strings.ToLower(it.Label), words) || strings.Contains(strings.ToLower(it.text), words) {
			out = append(out, it.ID)
		}
	}
	return out
}

type entry struct {
	Type          string    `json:"type"`
	ID            string    `json:"id"`
	Timestamp     time.Time `json:"timestamp"`
	ModelID       string    `json:"modelId"`
	ThinkingLevel string    `json:"thinkingLevel"`
	TargetID      string    `json:"targetId"`
	FirstKept     string    `json:"firstKeptEntryId"`
	Summary       string    `json:"summary"`
	Usage         *tokens   `json:"usage"`
	System        *message  `json:"systemMessage"`
	Message       *message  `json:"message"`
}

type message struct {
	Role       string            `json:"role"`
	Content    json.RawMessage   `json:"content"`
	Sections   json.RawMessage   `json:"sections"` // an object; its order is kept
	ToolsAdded []json.RawMessage `json:"toolsAdded"`
	Removed    []struct {
		Name string `json:"name"`
	} `json:"toolsRemoved"`
	Usage      *tokens `json:"usage"`
	ToolName   string  `json:"toolName"`
	ToolCallID string  `json:"toolCallId"`
	IsError    bool    `json:"isError"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// blocks gives a message's content, which is a text or a list.
func (m *message) blocks() []block {
	var s string
	if json.Unmarshal(m.Content, &s) == nil {
		return []block{{Type: "text", Text: s}}
	}
	var out []block
	json.Unmarshal(m.Content, &out)
	return out
}

// plain is a message's text; an image counts as imageSize tokens.
func (m *message) plain() (text string, images int) {
	var b strings.Builder
	for _, x := range m.blocks() {
		switch x.Type {
		case "text":
			b.WriteString(x.Text)
		case "image":
			images++
			b.WriteString("[image]")
		}
	}
	return b.String(), images
}

const imageSize = 1500

// piSections names the parts of Pi's own prompt.
var piSections = map[string]string{"preamble": "Opening words", "tools": "Tool list", "rules": "Rules", "docs": "Pi's documentation",
	"project_context": "Project files", "skills": "Skills on offer", "model": "Model", "cwd": "Folder"}

var (
	headingRE = regexp.MustCompile(`(?m)^## `)
	leadRE    = regexp.MustCompile(`^\[([^\]\n]+)\]\s*`)
	taskRE    = regexp.MustCompile(`^[A-Z]-\d+$`)
	titleRE   = regexp.MustCompile(`^# ([A-Z]-\d+)\b`)
)

type reader struct {
	c      *Conv
	copies int
	before map[string]string // rig-roll's prompt as last sent, by heading
	calls  map[string]string // a tool call's short form, by its id
	pos    map[string]int    // an entry's place in the file
}

func readConv(path, id string) (*Conv, error) {
	r := &reader{c: &Conv{ID: id, Requests: []Request{}, Marks: []Mark{}, Items: []Item{}}, before: map[string]string{}, calls: map[string]string{}, pos: map[string]int{}}
	err := eachLine(path, func(b []byte) {
		var e entry
		if json.Unmarshal(b, &e) == nil {
			r.pos[e.ID] = len(r.pos)
			r.entry(&e)
		}
	})
	if err != nil {
		return nil, err
	}
	r.sizes()
	return r.c, nil
}

func (r *reader) add(e *entry, it Item) {
	it.ID, it.At, it.From, it.Until, it.entry = len(r.c.Items), e.Timestamp.UnixMilli(), len(r.c.Requests), -1, e.ID
	it.Size += (utf8.RuneCountInString(it.text) + 3) / 4
	it.Label = firstLine(it.Label)
	r.c.Items = append(r.c.Items, it)
}

func (r *reader) mark(e *entry, m Mark) {
	m.Request, m.At = len(r.c.Requests), e.Timestamp.UnixMilli()
	r.c.Marks = append(r.c.Marks, m)
}

func (r *reader) entry(e *entry) {
	c := r.c
	switch e.Type {
	case "model_change":
		if c.Model != "" && c.Model != e.ModelID && len(c.Requests) > 0 {
			r.mark(e, Mark{Kind: "model", Text: e.ModelID})
		}
		c.Model = e.ModelID
	case "thinking_level_change":
		c.Thinking = e.ThinkingLevel
	case "usage":
		if e.Usage != nil {
			c.Cost += e.Usage.Cost.Total
		}
	case "context_edit": // the message it names is taken out
		for i := range c.Items {
			if it := &c.Items[i]; it.entry == e.TargetID && it.Until < 0 {
				it.Until = len(c.Requests)
			}
		}
	case "compaction":
		if e.Usage != nil {
			c.Cost += e.Usage.Cost.Total
		}
		keep, ok := r.pos[e.FirstKept]
		for i := range c.Items {
			if it := &c.Items[i]; it.Until < 0 && (!ok || r.pos[it.entry] < keep) {
				it.Until = len(c.Requests)
			}
		}
		r.mark(e, Mark{Kind: "compact"})
		if e.System != nil {
			r.system(e, e.System, false)
		}
		r.add(e, Item{Cat: catIn, Label: "Summary of what was compacted", Kind: "summary", text: e.Summary})
	case "message":
		if e.Message != nil {
			r.message(e, e.Message)
		}
	}
}

// mailMark ends a message to a member; it says nothing to the owner.
var mailMark = regexp.MustCompile(`\n\n\[m-[0-9a-f]{8}\]$`)

func (r *reader) message(e *entry, m *message) {
	c := r.c
	switch m.Role {
	case "system":
		r.system(e, m, true)
	case "user":
		text, images := m.plain()
		text = mailMark.ReplaceAllString(text, "") // factory/mail.go
		task, why, first := turn(text)
		r.add(e, Item{Cat: catIn, Label: first, Kind: why, Task: task, Size: images * imageSize, text: text})
		r.mark(e, Mark{Kind: "turn", Task: task, Why: why, Text: firstLine(first)})
	case "assistant":
		if m.Usage == nil || m.Usage.context() == 0 {
			return // it failed before it was sent
		}
		u, n := m.Usage, m.Usage.context()
		c.Cost += u.Cost.Total
		c.Requests = append(c.Requests, Request{At: e.Timestamp.UnixMilli(), Context: n, Output: u.Output, Cost: u.Cost.Total, Cached: float64(u.CacheRead) / float64(n)})
		for _, b := range m.blocks() {
			switch b.Type {
			case "text":
				if strings.TrimSpace(b.Text) != "" {
					r.add(e, Item{Cat: catOut, Kind: "text", Label: b.Text, text: b.Text})
				}
			case "thinking":
				label := b.Thinking
				if strings.TrimSpace(label) == "" {
					label = "Thinking, not shown by the model"
				}
				r.add(e, Item{Cat: catOut, Kind: "thinking", Label: label, text: b.Thinking})
			case "toolCall":
				r.calls[b.ID] = brief(b.Arguments)
				r.add(e, Item{Cat: catOut, Kind: "call", Tool: b.Name, Label: strings.TrimSpace(b.Name + " " + r.calls[b.ID]), text: indent(b.Arguments)})
			}
		}
	case "toolResult":
		text, images := m.plain()
		r.add(e, Item{Cat: catRes, Tool: m.ToolName, Label: strings.TrimSpace(m.ToolName + " " + r.calls[m.ToolCallID]), Failed: m.IsError, Size: images * imageSize, text: text})
	}
}

// system adds the parts of a system message. rig-roll's own prompt is the
// section "addendum", one item for each of its headings.
func (r *reader) system(e *entry, m *message, counts bool) {
	for _, s := range ordered(m.Sections) {
		if s.key != "addendum" {
			label := piSections[s.key]
			if label == "" {
				label = s.key
			}
			r.add(e, Item{Cat: catPi, Label: label, text: s.text})
			continue
		}
		r.copies++
		if counts && r.copies > 1 {
			r.mark(e, Mark{Kind: "resend"})
		}
		text := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s.text), "<addendum>"), "</addendum>")
		now := map[string]string{}
		for _, part := range split(text) {
			head := "Opening"
			if h, ok := strings.CutPrefix(part, "## "); ok {
				head = firstLine(h)
			}
			now[head] = part
			r.add(e, Item{Cat: catPrompt, Label: head, Copy: r.copies, Changed: r.copies > 1 && r.before[head] != part, text: part})
		}
		r.before = now
	}
	for _, raw := range m.ToolsAdded {
		var d struct {
			Name string `json:"name"`
		}
		json.Unmarshal(raw, &d)
		r.add(e, Item{Cat: catTools, Tool: d.Name, Label: d.Name, text: indent(raw)})
	}
	for _, t := range m.Removed {
		for i := len(r.c.Items) - 1; i >= 0; i-- {
			if it := &r.c.Items[i]; it.Cat == catTools && it.Tool == t.Name {
				if it.Removed == 0 {
					it.Removed = len(r.c.Requests) + 1
				}
				break
			}
		}
	}
}

// sizes works out each request's categories.
func (r *reader) sizes() {
	for i := range r.c.Requests {
		q := &r.c.Requests[i]
		sum := 0
		for _, it := range r.c.Items {
			if it.From <= i && (it.Until < 0 || it.Until > i) {
				q.By[it.Cat] += it.Size
				sum += it.Size
			}
		}
		if sum == 0 {
			continue
		}
		q.Scale = float64(q.Context) / float64(sum)
		for k := range q.By {
			q.By[k] = int(float64(q.By[k])*q.Scale + .5)
		}
	}
}

// turn reads what a message to a seat is about: a turn of the Lead's queue
// opens with [task · turn · reason], a stage with the task's title.
func turn(text string) (task, why, first string) {
	body := text
	if m := leadRE.FindStringSubmatch(text); m != nil {
		body = text[len(m[0]):]
		parts := strings.Split(m[1], " · ")
		if taskRE.MatchString(parts[0]) {
			task = parts[0]
		}
		if len(parts) > 1 {
			why = parts[len(parts)-1]
		}
	} else if m := titleRE.FindStringSubmatch(text); m != nil {
		task = m[1]
	} else if strings.HasPrefix(text, HandoverOpening) {
		return "", "handover", "Write a handover note"
	}
	for l := range strings.SplitSeq(body, "\n") {
		if l = strings.TrimSpace(strings.TrimLeft(l, "# ")); l != "" && !strings.HasPrefix(l, "Team: ") {
			return task, why, l
		}
	}
	return task, why, "Message"
}

type section struct{ key, text string }

// ordered gives the sections in the order of the file.
func ordered(raw json.RawMessage) []section {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []section
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return out
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return out
		}
		var s string
		if json.Unmarshal(v, &s) != nil {
			s = indent(v)
		}
		key, _ := k.(string)
		out = append(out, section{key, s})
	}
	return out
}

// split cuts a prompt before each second-level heading.
func split(text string) []string {
	var out []string
	at := 0
	cut := func(to int) {
		if p := strings.TrimSpace(text[at:to]); p != "" {
			out = append(out, p)
		}
		at = to
	}
	for _, m := range headingRE.FindAllStringIndex(text, -1) {
		cut(m[0])
	}
	cut(len(text))
	return out
}

// brief is what a call is about, for its name in a list.
func brief(args json.RawMessage) string {
	var a map[string]any
	json.Unmarshal(args, &a)
	for _, k := range []string{"command", "path", "title", "query", "words", "id"} {
		if s, ok := a[k].(string); ok && s != "" {
			return firstLine(s)
		}
	}
	return ""
}

func indent(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	e.Encode(v)
	return strings.TrimSpace(b.String())
}

// firstLine is a text's first line with words in it, at most 160 characters.
func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > 160 {
		return string(r[:160]) + " …"
	}
	return s
}

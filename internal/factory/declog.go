package factory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rigroll/internal/mission"
)

// The decisions log: one per team, in .rig-roll/decisions.jsonl, one JSON
// object per line, appended only (hub design, section 9, "The decisions
// log"). Every member reads it with log_search; the Lead writes with
// log_add and copies the mission's decisions and findings in once with
// log_import; the owner adds and reads on the page.

// LogEntry is one entry of the decisions log.
type LogEntry struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // decision | finding
	At       string `json:"at"`   // RFC 3339, UTC
	Title    string `json:"title"`
	Why      string `json:"why,omitempty"`
	Task     string `json:"task,omitempty"`
	By       string `json:"by,omitempty"`
	Replaces string `json:"replaces,omitempty"`
	Source   string `json:"source,omitempty"` // mx:<id> for an imported entry
	// ReplacedBy is worked out on read, never written: the later entry
	// that names this one in replaces.
	ReplacedBy string `json:"replacedBy,omitempty"`
}

// LogIn is what an add gives.
type LogIn struct {
	Kind, Title, Why, Task, Replaces string
	// Set only by the import.
	At, Source string
}

// LogQuery is a search of the log.
type LogQuery struct {
	Words string // all must match, any case, in id, title, why and task
	Kind  string // decision | finding | "" for both
	Task  string
	ID    string // one entry
	Limit int    // 0: all
}

// LogPage is a search's answer: the newest Limit matches, how many match
// and how many entries the log has.
type LogPage struct {
	Entries []LogEntry `json:"entries"`
	Total   int        `json:"total"`
	All     int        `json:"all"`
}

// The limits of an entry.
const (
	LogTitleMax = 160
	LogWhyMax   = 4000
)

// LogLeadOnlyText is the refusal a member who is not the Lead gets.
const LogLeadOnlyText = "Only the Lead writes to the decisions log. Put it in your hand-over under 'For the decisions log:' and the Lead will record it."

var logTaskRe = regexp.MustCompile(`^[A-Za-z]+-[0-9]+$`)

func (f *Factory) logPath() string { return filepath.Join(f.dir, "decisions.jsonl") }

// readLog reads every entry in file order. A last line without its newline
// is a write cut short and is skipped, as is any line that does not parse.
// It also gives the file's bytes so an add can see how it ends.
func (f *Factory) readLog() ([]LogEntry, []byte, error) {
	data, err := os.ReadFile(f.logPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("The decisions log could not be read: %v", err)
	}
	whole := data
	if i := bytes.LastIndexByte(whole, '\n'); i < len(whole)-1 {
		whole = whole[:i+1] // drop the cut last line
	}
	var out []LogEntry
	for _, line := range bytes.Split(whole, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var e LogEntry
		if json.Unmarshal(line, &e) != nil || logNum(e.ID) <= 0 {
			continue
		}
		e.ReplacedBy = ""
		out = append(out, e)
	}
	by := map[string]string{}
	for _, e := range out {
		if e.Replaces != "" {
			by[e.Replaces] = e.ID
		}
	}
	for i := range out {
		out[i].ReplacedBy = by[out[i].ID]
	}
	return out, data, nil
}

// logNum is n of E-n, 0 when id is not one.
func logNum(id string) int {
	s, ok := strings.CutPrefix(id, "E-")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// logClean checks an add and gives it back tidied.
func logClean(in LogIn, entries []LogEntry) (LogIn, error) {
	in.Kind = strings.ToLower(strings.TrimSpace(in.Kind))
	if in.Kind != "decision" && in.Kind != "finding" {
		return in, errors.New("The kind is decision or finding.")
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return in, errors.New("Give the entry a title: one line that says what was decided or found.")
	}
	if strings.ContainsAny(in.Title, "\r\n") {
		return in, errors.New("The title is one line; put the rest in why.")
	}
	if n := utf8.RuneCountInString(in.Title); n > LogTitleMax {
		return in, fmt.Errorf("The title is %d characters; keep it to %d and put the rest in why.", n, LogTitleMax)
	}
	in.Why = strings.TrimSpace(strings.ReplaceAll(in.Why, "\r\n", "\n"))
	if n := utf8.RuneCountInString(in.Why); n > LogWhyMax {
		return in, fmt.Errorf("Why is %d characters; keep it to %d and name files for the rest.", n, LogWhyMax)
	}
	in.Task = strings.ToUpper(strings.TrimSpace(in.Task))
	if in.Task != "" && !logTaskRe.MatchString(in.Task) {
		return in, fmt.Errorf("The task is an id such as T-12, not %q.", in.Task)
	}
	in.Replaces = strings.ToUpper(strings.TrimSpace(in.Replaces))
	if in.Replaces != "" {
		var old *LogEntry
		for i := range entries {
			if entries[i].ID == in.Replaces {
				old = &entries[i]
			}
		}
		switch {
		case old == nil:
			return in, fmt.Errorf("The log has no entry %s to replace.", in.Replaces)
		case old.ReplacedBy != "":
			return in, fmt.Errorf("%s is already replaced by %s; replace that one instead.", old.ID, old.ReplacedBy)
		}
	}
	return in, nil
}

// LogAdd adds an entry for by (a member, "owner" or "import") and gives it
// back. Who may add is checked by the callers (LogAddTool, the page).
func (f *Factory) LogAdd(by string, in LogIn) (LogEntry, error) {
	f.logMu.Lock()
	defer f.logMu.Unlock()
	entries, data, err := f.readLog()
	if err != nil {
		return LogEntry{}, err
	}
	return f.logAppend(by, in, entries, data)
}

// logAppend writes one entry. Call with f.logMu held, entries and data
// fresh from readLog.
func (f *Factory) logAppend(by string, in LogIn, entries []LogEntry, data []byte) (LogEntry, error) {
	in, err := logClean(in, entries)
	if err != nil {
		return LogEntry{}, err
	}
	n := 0
	for _, e := range entries {
		n = max(n, logNum(e.ID))
	}
	at := in.At
	if at == "" {
		at = time.Now().UTC().Format(time.RFC3339)
	}
	e := LogEntry{ID: fmt.Sprintf("E-%d", n+1), Kind: in.Kind, At: at, Title: in.Title, Why: in.Why, Task: in.Task, By: by, Replaces: in.Replaces, Source: in.Source}
	line, err := json.Marshal(e)
	if err != nil {
		return LogEntry{}, err
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		line = append([]byte("\n"), line...) // end a line a restart cut short
	}
	line = append(line, '\n')
	if err := os.MkdirAll(f.dir, 0o755); err != nil {
		return LogEntry{}, err
	}
	fh, err := os.OpenFile(f.logPath(), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return LogEntry{}, fmt.Errorf("The decisions log could not be written: %v", err)
	}
	_, werr := fh.Write(line)
	if cerr := fh.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return LogEntry{}, fmt.Errorf("The decisions log could not be written: %v", werr)
	}
	return e, nil
}

// LogSearch searches the log: the newest matches first.
func (f *Factory) LogSearch(q LogQuery) (LogPage, error) {
	f.logMu.Lock()
	entries, _, err := f.readLog()
	f.logMu.Unlock()
	if err != nil {
		return LogPage{}, err
	}
	return logSearch(entries, q), nil
}

// logSearch is LogSearch on entries read already.
func logSearch(entries []LogEntry, q LogQuery) LogPage {
	p := LogPage{All: len(entries), Entries: []LogEntry{}}
	words := strings.Fields(strings.ToLower(q.Words))
	kind := strings.ToLower(strings.TrimSpace(q.Kind))
	task := strings.ToUpper(strings.TrimSpace(q.Task))
	id := strings.ToUpper(strings.TrimSpace(q.ID))
	var hits []LogEntry
	for _, e := range entries {
		if (kind != "" && e.Kind != kind) || (task != "" && e.Task != task) || (id != "" && e.ID != id) {
			continue
		}
		hay := strings.ToLower(e.ID + "\n" + e.Title + "\n" + e.Why + "\n" + e.Task)
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			hits = append(hits, e)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := logTime(hits[i].At), logTime(hits[j].At)
		if !a.Equal(b) {
			return a.After(b)
		}
		return logNum(hits[i].ID) > logNum(hits[j].ID)
	})
	p.Total = len(hits)
	if q.Limit > 0 && q.Limit < len(hits) {
		hits = hits[:q.Limit]
	}
	if hits != nil {
		p.Entries = hits
	}
	return p
}

func logTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// LogAddTool is log_add: the Lead adds, anyone else is refused.
func (f *Factory) LogAddTool(member string, in LogIn) (string, error) {
	if f.RoleOf(member) != f.Lead() {
		return "", errors.New(LogLeadOnlyText)
	}
	e, err := f.LogAdd(f.RoleOf(member), in)
	if err != nil {
		return "", err
	}
	out := "Added " + e.ID + " to the decisions log."
	if e.Replaces != "" {
		out += " It replaces " + e.Replaces + "."
	}
	return out, nil
}

// LogSearchTool is log_search, as text for a member: at most 100 entries,
// 20 by default; with id, that one entry in full.
func (f *Factory) LogSearchTool(q LogQuery) (string, error) {
	switch {
	case q.Limit <= 0:
		q.Limit = 20
	case q.Limit > 100:
		q.Limit = 100
	}
	p, err := f.LogSearch(q)
	if err != nil {
		return "", err
	}
	if p.All == 0 {
		return "The log is empty.", nil
	}
	if p.Total == 0 {
		if q.ID != "" {
			return "The log has no entry " + strings.ToUpper(strings.TrimSpace(q.ID)) + ".", nil
		}
		return fmt.Sprintf("No entry matches (the log has %d).", p.All), nil
	}
	var b strings.Builder
	if p.Total > len(p.Entries) {
		fmt.Fprintf(&b, "%d entries match; the newest %d, newest first:\n\n", p.Total, len(p.Entries))
	} else {
		fmt.Fprintf(&b, "%d %s, newest first:\n\n", p.Total, plural2(p.Total, "entry matches", "entries match"))
	}
	for _, e := range p.Entries {
		b.WriteString(logText(e, q.ID != ""))
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// logText is one entry for a member; full gives the whole why.
func logText(e LogEntry, full bool) string {
	var b strings.Builder
	day := e.At
	if len(day) >= 10 {
		day = day[:10]
	}
	fmt.Fprintf(&b, "%s [%s] %s: %s", e.ID, e.Kind, day, e.Title)
	var tags []string
	if e.Task != "" {
		tags = append(tags, e.Task)
	}
	if e.By != "" {
		tags = append(tags, "by "+e.By)
	}
	if e.Replaces != "" {
		tags = append(tags, "replaces "+e.Replaces)
	}
	if e.ReplacedBy != "" {
		tags = append(tags, "REPLACED by "+e.ReplacedBy)
	}
	if e.Source != "" {
		tags = append(tags, "from "+e.Source)
	}
	if len(tags) > 0 {
		b.WriteString(" (" + strings.Join(tags, "; ") + ")")
	}
	b.WriteString("\n")
	why := e.Why
	if !full {
		if r := []rune(why); len(r) > 300 {
			why = string(r[:300]) + "… (log_search with id " + e.ID + " for all of it)"
		}
	}
	if why != "" {
		b.WriteString("  " + strings.ReplaceAll(why, "\n", "\n  ") + "\n")
	}
	return b.String()
}

// The import: the decisions and findings of the mission in focus, copied
// in once.

// importTag is the tag of a mission child the import takes, and its kind.
var importTags = map[string]string{"[decision]": "decision", "[finding]": "finding"}

// LogImport is log_import: the Lead copies the closed [decision] and
// [finding] children of the mission in focus into the log, oldest first,
// each with its own date and source mx:<id>. A child already in the log
// is skipped, so a second run adds none.
func (f *Factory) LogImport(member string) (string, error) {
	if f.RoleOf(member) != f.Lead() {
		return "", errors.New("Only the Lead can import into the decisions log.")
	}
	id, state := f.Mission()
	if id == "" {
		return "", errors.New("No mission is in focus for this team, so there is nothing to import.")
	}
	if state != MissionOn {
		return "", fmt.Errorf("The mission store is off for this team (%s), so nothing can be imported.", state)
	}
	kids, err := mission.Children(context.Background(), f.Project, id)
	if err != nil {
		return "", err
	}
	type take struct {
		in  LogIn
		key time.Time
		id  string
	}
	var takes []take
	for _, k := range kids {
		if k.Status != "closed" {
			continue
		}
		title := strings.TrimSpace(k.Title)
		kind := ""
		for tag, kd := range importTags {
			if len(title) >= len(tag) && strings.EqualFold(title[:len(tag)], tag) {
				kind, title = kd, strings.TrimSpace(title[len(tag):])
			}
		}
		if kind == "" {
			continue
		}
		at := logTime(k.ClosedAt)
		if at.IsZero() {
			at = logTime(k.CreatedAt)
		}
		if at.IsZero() {
			at = time.Now()
		}
		if r := []rune(title); len(r) > LogTitleMax {
			title = strings.TrimSpace(string(r[:LogTitleMax-1])) + "…"
		}
		why := strings.TrimSpace(k.Description)
		if r := []rune(why); len(r) > LogWhyMax {
			why = strings.TrimSpace(string(r[:LogWhyMax-60])) + "… (the rest is in mx: " + k.ID + ")"
		}
		takes = append(takes, take{in: LogIn{Kind: kind, Title: title, Why: why, At: at.UTC().Format(time.RFC3339), Source: "mx:" + k.ID}, key: at, id: k.ID})
	}
	sort.SliceStable(takes, func(i, j int) bool {
		if !takes[i].key.Equal(takes[j].key) {
			return takes[i].key.Before(takes[j].key)
		}
		return mxOrder(takes[i].id) < mxOrder(takes[j].id)
	})
	f.logMu.Lock()
	defer f.logMu.Unlock()
	entries, data, err := f.readLog()
	if err != nil {
		return "", err
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Source != "" {
			seen[e.Source] = true
		}
	}
	added, skipped := 0, 0
	for _, t := range takes {
		if seen[t.in.Source] {
			skipped++
			continue
		}
		e, err := f.logAppend("import", t.in, entries, data)
		if err != nil {
			return "", fmt.Errorf("Imported %d entries, then %s failed: %v", added, t.id, err)
		}
		entries, data = append(entries, e), []byte("\n")
		seen[t.in.Source] = true
		added++
	}
	return fmt.Sprintf("Imported %d %s from %s, skipped %d already in the log.", added, plural2(added, "entry", "entries"), id, skipped), nil
}

// mxOrder is n of mission-x.n, for a stable order among children closed in
// the same second.
func mxOrder(id string) int {
	i := strings.LastIndexByte(id, '.')
	n, _ := strconv.Atoi(id[i+1:])
	return n
}

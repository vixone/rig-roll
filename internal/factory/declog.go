package factory

import (
	"bytes"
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
)

// The decisions log: one per team, in .rig-roll/decisions.jsonl, one JSON
// object per line, appended only (hub design, section 9, "The decisions
// log"). Every member reads it with log_search; the Lead writes with
// log_add, and a No to a retro proposal goes in as the owner's. There is no
// page for it. Entries imported from the old mission store keep their source.

// LogEntry is one entry of the decisions log. Exported for the storing trial
// (architecture/trials/store).
type LogEntry struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // decision | finding | retro (rig-roll's own, retro.go)
	At       string `json:"at"`   // RFC 3339, UTC
	Title    string `json:"title"`
	Why      string `json:"why,omitempty"`
	Task     string `json:"task,omitempty"`
	By       string `json:"by,omitempty"`
	Replaces string `json:"replaces,omitempty"`
	Source   string `json:"source,omitempty"` // mx:<id> for an entry imported from the old mission store
	// ReplacedBy is worked out on read, never written: the later entry
	// that names this one in replaces.
	ReplacedBy string `json:"replacedBy,omitempty"`
	// Lacks is the words of a ranked search this entry does not hold.
	Lacks []string `json:"-"`
}

// LogIn is what an add gives.
type LogIn struct {
	Kind, Title, Why, Task, Replaces string
	// retro lets rig-roll itself write an entry of kind retro.
	retro bool
}

// LogQuery is a search of the log.
type LogQuery struct {
	Words string // all must match (any one when ranked), any case, in id, title, why and task
	Kind  string // decision | finding | retro | "" for all
	Task  string
	ID    string // one entry
	Limit int    // 0: all
	now   bool   // leave out the entries a later one replaced; ID still finds one
	// ranked: any word may match, best first (rank.go). Only the tool asks
	// for it; rig-roll's own searches want every word, newest first.
	ranked bool
}

// logPage is a search's answer: the first Limit matches, how many match
// and how many entries the log has.
type logPage struct {
	Entries []LogEntry `json:"entries"`
	Total   int        `json:"total"`
	All     int        `json:"all"`
}

// The limits of an entry.
const (
	logTitleMax = 160
	logWhyMax   = 4000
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
	for line := range bytes.SplitSeq(whole, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var e LogEntry
		if json.Unmarshal(line, &e) != nil || logNum(e.ID) <= 0 {
			continue
		}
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
	if in.Kind != "decision" && in.Kind != "finding" && !(in.retro && in.Kind == "retro") {
		return in, errors.New("The kind is decision or finding.")
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return in, errors.New("Give the entry a title: one line that says what was decided or found.")
	}
	if strings.ContainsAny(in.Title, "\r\n") {
		return in, errors.New("The title is one line; put the rest in why.")
	}
	if n := utf8.RuneCountInString(in.Title); n > logTitleMax {
		return in, fmt.Errorf("The title is %d characters; keep it to %d and put the rest in why.", n, logTitleMax)
	}
	in.Why = strings.TrimSpace(strings.ReplaceAll(in.Why, "\r\n", "\n"))
	if n := utf8.RuneCountInString(in.Why); n > logWhyMax {
		return in, fmt.Errorf("Why is %d characters; keep it to %d and name files for the rest.", n, logWhyMax)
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

// logAdd adds an entry for by (a member, "owner" or "rig-roll") and gives it
// back. Who may add is checked by the callers (LogAddTool, the page).
func (f *Factory) logAdd(by string, in LogIn) (LogEntry, error) {
	f.logMu.Lock()
	defer f.logMu.Unlock()
	entries, data, err := f.readLog()
	if err != nil {
		return LogEntry{}, err
	}
	in, err = logClean(in, entries)
	if err != nil {
		return LogEntry{}, err
	}
	n := 0
	for _, e := range entries {
		n = max(n, logNum(e.ID))
	}
	e := LogEntry{ID: fmt.Sprintf("E-%d", n+1), Kind: in.Kind, At: time.Now().UTC().Format(time.RFC3339), Title: in.Title, Why: in.Why, Task: in.Task, By: by, Replaces: in.Replaces}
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

// logSearch searches the log: the newest matches first, or the best when
// ranked.
func (f *Factory) logSearch(q LogQuery) (logPage, error) {
	f.logMu.Lock()
	entries, _, err := f.readLog()
	f.logMu.Unlock()
	if err != nil {
		return logPage{}, err
	}
	return logSearch(entries, q), nil
}

// logSearch is logSearch on entries read already.
func logSearch(entries []LogEntry, q LogQuery) logPage {
	p := logPage{All: len(entries), Entries: []LogEntry{}}
	words := strings.Fields(strings.ToLower(q.Words))
	kind := strings.ToLower(strings.TrimSpace(q.Kind))
	task := strings.ToUpper(strings.TrimSpace(q.Task))
	id := strings.ToUpper(strings.TrimSpace(q.ID))
	var hits []LogEntry
	for _, e := range entries {
		if (kind != "" && e.Kind != kind) || (task != "" && e.Task != task) || (id != "" && e.ID != id) ||
			(q.now && id == "" && e.ReplacedBy != "") {
			continue
		}
		if q.ranked || hasAll(logHay(e), words) {
			hits = append(hits, e)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := atTime(hits[i].At), atTime(hits[j].At)
		if !a.Equal(b) {
			return a.After(b)
		}
		return logNum(hits[i].ID) > logNum(hits[j].ID)
	})
	if q.ranked {
		hits = ranked(hits, q.Words, logHay, func(e *LogEntry, lacks []string) { e.Lacks = lacks })
	}
	p.Total = len(hits)
	if q.Limit > 0 && q.Limit < len(hits) {
		hits = hits[:q.Limit]
	}
	if hits != nil {
		p.Entries = hits
	}
	return p
}

// logHay is what of an entry a search looks in.
func logHay(e LogEntry) string { return e.ID + "\n" + e.Title + "\n" + e.Why + "\n" + e.Task }

// LogAddTool is log_add: the Lead adds, anyone else is refused.
func (f *Factory) LogAddTool(member string, in LogIn) (string, error) {
	if f.RoleOf(member) != f.Lead() {
		return "", errors.New(LogLeadOnlyText)
	}
	e, err := f.logAdd(f.RoleOf(member), in)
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
// 20 by default, without those a later one replaced; with id, that one entry
// in full. With words any of them may match and the best fit comes first,
// with text for the first 8 only.
func (f *Factory) LogSearchTool(q LogQuery) (string, error) {
	switch {
	case q.Limit <= 0:
		q.Limit = 20
	case q.Limit > 100:
		q.Limit = 100
	}
	q.now = true
	q.ranked = strings.TrimSpace(q.ID) == "" && strings.TrimSpace(q.Words) != ""
	p, err := f.logSearch(q)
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
	order, the := "newest first", "the newest"
	if q.ranked {
		order, the = "best first", "the best"
	}
	if p.Total > len(p.Entries) {
		fmt.Fprintf(&b, "%d entries match; %s %d, %s:\n\n", p.Total, the, len(p.Entries), order)
	} else {
		fmt.Fprintf(&b, "%d %s, %s:\n\n", p.Total, plural2(p.Total, "entry matches", "entries match"), order)
	}
	terms := queryTerms(q.Words)
	for i, e := range p.Entries {
		full := q.ID != ""
		if q.ranked {
			// The best 8 show the text around a word, the rest only the title.
			full = true
			if i < 8 {
				e.Why = around(e.Why, terms)
			} else {
				e.Why = ""
			}
		}
		b.WriteString(logText(e, full))
		b.WriteString("\n")
	}
	if q.ranked {
		b.WriteString("Ask for an id to read an entry in full.")
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// SearchLog is log_search on a project's team from outside the hub, for the
// command line. It only reads.
func SearchLog(project string, q LogQuery) (string, error) {
	return (&Factory{dir: filepath.Join(project, ".rig-roll")}).LogSearchTool(q)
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
	if len(e.Lacks) > 0 {
		tags = append(tags, "lacks: "+strings.Join(e.Lacks, ", "))
	}
	if len(tags) > 0 {
		b.WriteString(" (" + strings.Join(tags, "; ") + ")")
	}
	b.WriteString("\n")
	why := e.Why
	if !full {
		if r := []rune(why); len(r) > 300 {
			why = string(r[:300]) + "… (ask for the id " + e.ID + " to read all of it)"
		}
	}
	if why != "" {
		b.WriteString("  " + strings.ReplaceAll(why, "\n", "\n  ") + "\n")
	}
	return b.String()
}

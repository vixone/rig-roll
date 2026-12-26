package factory

// Work passed between a server and a computer (design 8.3). The team a link
// reads from keeps a feed of its finished tasks, with copies of the files
// each report names, in .rig-roll/passed/out; the team it goes to takes each
// piece once, by its key. Who reads the feed, and where it goes, is the hub's
// business (hub/farlinks.go): a team knows nothing of the link.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// What travels with one piece of work, at most.
const (
	PassedMaxFiles = 20
	PassedMaxFile  = 5 << 20
	PassedMaxAll   = 10 << 20
)

// PassedFile is a copy of one file a report names, and LeftFile one that
// does not travel, with why.
type PassedFile struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

type LeftFile struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

// Passed is one finished task in a team's feed.
type Passed struct {
	Seq    int      `json:"seq"`
	Task   string   `json:"task"`
	Title  string   `json:"title,omitempty"`
	Report string   `json:"report,omitempty"`
	Chain  []string `json:"chain,omitempty"` // the sender last
	// Nothing is why the team did nothing with work that came to it.
	Nothing string       `json:"nothing,omitempty"`
	Files   []PassedFile `json:"files,omitempty"`
	Left    []LeftFile   `json:"left,omitempty"`
}

// passFeed is passed/feed.json. Subs are the computers that read it, each with
// the last entry it has safely taken.
type passFeed struct {
	ID   string         `json:"id"`
	Last int            `json:"last"`
	Subs map[string]int `json:"subs"`
}

func (f *Factory) feedPath() string { return filepath.Join(f.dir, "passed", "feed.json") }

func (f *Factory) entryPath(seq int) string {
	return filepath.Join(f.dir, "passed", "out", strconv.Itoa(seq)+".json")
}

// readFeed reads the feed, making its id when there is none. Call with f.mu held.
func (f *Factory) readFeed() (passFeed, error) {
	var d passFeed
	_, err := store.ReadJSON(f.feedPath(), &d)
	if d.Subs == nil {
		d.Subs = map[string]int{}
	}
	return d, err
}

func (f *Factory) saveFeed(d passFeed) error {
	// Entries every reader has are done with.
	low := d.Last
	for _, ack := range d.Subs {
		low = min(low, ack)
	}
	for seq := low; seq > 0; seq-- {
		if os.Remove(f.entryPath(seq)) != nil {
			break
		}
	}
	return store.WriteJSON(f.feedPath(), d)
}

// FeedNext is what the reader sub has not taken yet: after is the last entry
// it has. join starts reading (head is where the feed stands: only later
// work is for a new link), leave stops.
func (f *Factory) FeedNext(sub string, after int, join, leave bool) (id string, head int, e *Passed, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, err := f.readFeed()
	if err != nil {
		return "", 0, nil, err
	}
	was, known := d.Subs[sub]
	switch {
	case leave:
		if !known {
			return d.ID, d.Last, nil, nil
		}
		delete(d.Subs, sub)
		return d.ID, d.Last, nil, f.saveFeed(d)
	case join:
		if d.ID == "" {
			b := make([]byte, 8)
			rand.Read(b)
			d.ID = hex.EncodeToString(b)
		}
		if !known {
			d.Subs[sub] = d.Last
		}
		return d.ID, d.Last, nil, f.saveFeed(d)
	}
	if known && after > was && after <= d.Last {
		d.Subs[sub] = after
		if err := f.saveFeed(d); err != nil {
			return "", 0, nil, err
		}
	}
	for seq := after + 1; seq <= d.Last; seq++ {
		var p Passed
		ok, err := store.ReadJSON(f.entryPath(seq), &p)
		if err != nil {
			return "", 0, nil, err
		}
		if ok {
			return d.ID, d.Last, &p, nil
		}
	}
	return d.ID, d.Last, nil, nil
}

// passOut puts a finished task in the feed, when somebody reads it. It runs
// before the task's folder is tidied away. Call with f.mu held.
func (f *Factory) passOut(it *Item, done *Done) {
	d, err := f.readFeed()
	if err == nil && len(d.Subs) == 0 {
		return
	}
	if err == nil {
		p := Passed{Seq: d.Last + 1, Task: done.ID, Title: done.Title, Nothing: done.Nothing,
			Chain: append(append([]string(nil), done.Chain...), f.ID)}
		if done.Nothing == "" {
			p.Report = done.Report
			p.Files, p.Left = f.namedFiles(it, done.Report)
		}
		if err = store.WriteJSON(f.entryPath(p.Seq), p); err == nil {
			d.Last = p.Seq
			err = store.WriteJSON(f.feedPath(), d)
		}
	}
	if err != nil {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "This work could not be kept for the linked team: " + err.Error(), At: now()})
		f.saveItem(it)
	}
}

// --- the files a report names ---

var lineSuffix = regexp.MustCompile(`(:\d+)+$|#L\d+.*$`)

// spanned is where a report gives a name whole, spaces and all: in
// backticks, or as where a link leads.
var spanned = regexp.MustCompile("`([^`\n]+)`|\\]\\(<([^>\n]+)>\\)|\\]\\(([^)\n]+)\\)")

// namedPaths are the parts of a report that may name a file.
func namedPaths(report string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(w string) {
		w = lineSuffix.ReplaceAllString(strings.TrimRight(w, ".:!?"), "")
		if len(out) == 200 || len(w) > 300 || strings.Contains(w, "://") || !strings.ContainsAny(w, "./") || seen[w] {
			return
		}
		seen[w] = true
		out = append(out, w)
	}
	for _, m := range spanned.FindAllStringSubmatch(report, -1) {
		link := m[2] + m[3]
		if p, err := url.PathUnescape(link); err == nil {
			link = p
		}
		add(strings.TrimSpace(m[1] + link)) // only one of them is there
	}
	for _, w := range strings.FieldsFunc(report, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("`\"'()[]<>{},;*|=", r)
	}) {
		add(w)
	}
	return out
}

// namedFiles copies the files a finished task's report names: from the task's
// folder, else its merge commit or branch, else the project. Call with f.mu held.
func (f *Factory) namedFiles(it *Item, report string) (files []PassedFile, left []LeftFile) {
	roots := []string{f.Project}
	work := f.workOf(it)
	if work != f.Project && work != f.work {
		roots = []string{work, f.Project} // the task folder is inside the project
	}
	var revs []string
	if f.git {
		for _, r := range []string{it.MergeCommit, it.Branch} {
			if r != "" {
				revs = append(revs, r)
			}
		}
	}
	total := 0
	got := map[string]bool{}
	for _, name := range namedPaths(report) {
		rel, outside, ok := relIn(roots, name)
		if !ok {
			// Outside the project: named as left out when it is there.
			if st, err := os.Stat(outside); outside != "" && err == nil && st.Mode().IsRegular() {
				left = append(left, LeftFile{name, "it is outside the project folder"})
			}
			continue
		}
		if got[rel] {
			continue
		}
		size, read, why := findFile(work, f.Project, revs, rel)
		if read == nil && why == "" {
			continue // no such file: the word was not a path
		}
		got[rel] = true
		switch {
		case why != "":
		case hiddenPath(rel):
			why = "it is a hidden file or folder"
		case size > PassedMaxFile:
			why = fmt.Sprintf("it is larger than %d MB", PassedMaxFile>>20)
		case len(files) == PassedMaxFiles:
			why = fmt.Sprintf("only %d files travel with one piece of work", PassedMaxFiles)
		case total+int(size) > PassedMaxAll:
			why = fmt.Sprintf("the files together are larger than %d MB", PassedMaxAll>>20)
		}
		if why != "" {
			left = append(left, LeftFile{rel, why})
			continue
		}
		data, err := read()
		if err != nil || len(data) > PassedMaxFile {
			left = append(left, LeftFile{rel, "it could not be read"})
			continue
		}
		total += len(data)
		files = append(files, PassedFile{rel, data})
	}
	return files, left
}

// relIn is name as a path inside one of the roots. A name that leads outside
// them gives the path it means instead.
func relIn(roots []string, name string) (rel, outside string, ok bool) {
	p := filepath.FromSlash(name)
	if !filepath.IsAbs(p) {
		if filepath.IsLocal(p) {
			return filepath.ToSlash(filepath.Clean(p)), "", true
		}
		return "", filepath.Join(roots[0], p), false
	}
	for _, root := range roots {
		bases := []string{root}
		if real, err := filepath.EvalSymlinks(root); err == nil {
			bases = append(bases, real)
		}
		for _, base := range bases {
			if r, err := filepath.Rel(base, p); err == nil && filepath.IsLocal(r) {
				return filepath.ToSlash(r), "", true
			}
		}
	}
	return "", p, false
}

func hiddenPath(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

// findFile finds the regular file rel: its size and how to read it, or why
// it does not travel. All zero means there is no such file.
func findFile(work, project string, revs []string, rel string) (size int64, read func() ([]byte, error), why string) {
	onDisk := func(root string) bool {
		p := filepath.Join(root, filepath.FromSlash(rel))
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			return false
		}
		st, err := os.Stat(real)
		if err != nil || !st.Mode().IsRegular() {
			return false
		}
		base, err := filepath.EvalSymlinks(root)
		r, rerr := filepath.Rel(base, real)
		if err != nil || rerr != nil || !filepath.IsLocal(r) {
			why = "it leads outside the project folder"
			return true
		}
		if hiddenPath(filepath.ToSlash(r)) {
			why = "it is a hidden file or folder"
			return true
		}
		size, read = st.Size(), func() ([]byte, error) {
			file, err := os.Open(real)
			if err != nil {
				return nil, err
			}
			defer file.Close()
			return io.ReadAll(io.LimitReader(file, PassedMaxFile+1))
		}
		return true
	}
	if work != project && onDisk(work) {
		return
	}
	for _, rev := range revs {
		if id, n, ok := worktree.FileAt(project, rev, rel); ok {
			return n, func() ([]byte, error) { return worktree.Blob(project, id) }, ""
		}
	}
	onDisk(project)
	return
}

// --- taking work ---

var passedKey = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

// passedName is a sent file's name made safe to write into one folder.
func passedName(name string, used map[string]bool) string {
	n := path.Base(strings.ReplaceAll(name, `\`, "/"))
	n = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`/:<>"|?*`, r) {
			return -1
		}
		return r
	}, n)
	n = strings.TrimRight(strings.TrimLeft(n, ". "), ". ")
	if ext := path.Ext(n); len(n) > 100 {
		if len(ext) > 20 {
			ext = ""
		}
		n = strings.ToValidUTF8(n[:100-len(ext)], "") + ext
	}
	if n == "" {
		n = "file"
	}
	out := n
	for i := 2; used[strings.ToLower(out)]; i++ {
		out = strconv.Itoa(i) + "-" + n
	}
	used[strings.ToLower(out)] = true
	return out
}

// ClipLine is ClipRunes on one line.
func ClipLine(s string, n int) string {
	return ClipRunes(oneLine(s), n)
}

// filesText writes the files into .rig-roll/passed/in/<key> and says where
// they are, and which did not come.
func (f *Factory) filesText(key string, files []PassedFile, left []LeftFile) (string, error) {
	var b strings.Builder
	used := map[string]bool{}
	dir := filepath.Join(f.dir, "passed", "in", key)
	total := 0
	for _, file := range files {
		name := passedName(file.Name, used)
		if total += len(file.Data); len(used) > PassedMaxFiles || len(file.Data) > PassedMaxFile || total > PassedMaxAll {
			total -= len(file.Data)
			left = append(left, LeftFile{name, "it is over the size limit"})
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, name), file.Data, 0o644); err != nil {
			return "", err
		}
		if b.Len() == 0 {
			b.WriteString("\n\nFiles that came with it, copied to this computer:\n")
		}
		fmt.Fprintf(&b, "- %s (%s there)\n", filepath.Join(dir, name), ClipLine(file.Name, 200))
	}
	if len(left) > 0 {
		b.WriteString("\n\nNamed in the report and not sent:\n")
		for _, l := range left[:min(len(left), 50)] {
			fmt.Fprintf(&b, "- %s: %s\n", ClipLine(l.Name, 200), ClipLine(l.Why, 200))
		}
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// receivedTask is the task opened for this key, however long ago. Call with
// f.mu held.
func (f *Factory) receivedTask(key string) string {
	if id := f.st.Received[key]; id != "" {
		return id
	}
	for _, it := range f.items {
		if it.Origin != nil && it.Origin.Key == key {
			return it.ID
		}
	}
	return ""
}

// remember keeps a key as taken. Call with f.mu held.
func (f *Factory) remember(key, id string) {
	if f.st.Received == nil {
		f.st.Received = map[string]string{}
	}
	f.st.Received[key] = id
	f.saveState()
}

// ErrStopping says the team takes no work now; the sender tries again.
var ErrStopping = errors.New("the factory is stopping")

// OpenPassed opens a task with work a link sent, once per key: a second
// call answers with the first one's task.
func (f *Factory) OpenPassed(key, text, title string, o Origin, lane string, files []PassedFile, left []LeftFile) (string, error) {
	if !passedKey.MatchString(key) {
		return "", errors.New("the work has no key")
	}
	f.passMu.Lock()
	defer f.passMu.Unlock()
	f.mu.Lock()
	id, shut := f.receivedTask(key), f.shut || f.isClosed()
	f.mu.Unlock()
	if id != "" {
		return id, nil
	}
	if shut {
		return "", ErrStopping
	}
	add, err := f.filesText(key, files, left)
	if err != nil {
		return "", err
	}
	o.Key = key
	if id, err = f.OpenLinked(text+add, title, o, lane); err != nil {
		return "", err
	}
	f.mu.Lock()
	f.remember(key, id)
	f.mu.Unlock()
	return id, nil
}

// NotePassed adds rig-roll's line about passed work to a task, once per key.
func (f *Factory) NotePassed(key, task, text string) {
	f.passMu.Lock()
	defer f.passMu.Unlock()
	f.mu.Lock()
	_, seen := f.st.Received[key]
	f.mu.Unlock()
	if seen {
		return
	}
	f.Note(task, ClipRunes(text, 2000))
	f.mu.Lock()
	f.remember(key, task)
	f.mu.Unlock()
}

// NotePassedCard says what became of the work a card here asked about, when
// there is such a card.
func (f *Factory) NotePassedCard(key, text string) {
	f.mu.Lock()
	id := f.st.Received["card "+key]
	f.mu.Unlock()
	if id != "" {
		f.Note(id, text)
	}
}

// RaisePassedCard asks the owner about work that waits on a server, on a
// card of its own in the team it would go to, once per h.Key. holds is the
// report and the files, for the owner to read before he answers.
func (f *Factory) RaisePassedCard(title, question, holds string, evidence []string, h Handover) error {
	f.passMu.Lock()
	defer f.passMu.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shut {
		return ErrStopping
	}
	if f.st.Received["card "+h.Key] != "" {
		return nil
	}
	for _, it := range f.items {
		for _, d := range it.Decisions {
			if d.Handover != nil && d.Handover.Key == h.Key {
				return nil
			}
		}
	}
	id := f.nextID("C")
	it := &Item{ID: id, Kind: "team", Member: f.def.Foreman, Title: title, State: "open", Created: now()}
	f.items[id] = it
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: question, At: now()},
		Block{Who: "rig-roll", To: "you", Text: holds, At: now()})
	h.Owner = true
	f.raiseCard(it, &Decision{Kind: "link", Question: question, Evidence: evidence, Handover: &h})
	f.remember("card "+h.Key, id)
	return nil
}

package factory

// A clean-up of junk code (design 8.13). The team finds, checks and fixes
// with ordinary tasks, as the slop-check skill's clean-up.md says; rig-roll
// keeps the list in .rig-roll/cleanup/ and holds its rules: a finding goes
// only after someone who did not write it tried to prove it wrong, what stays
// is not listed again while its text is unchanged, what only the owner may
// say needs his Yes, and fixes that share a file run one after another.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// EndListed is how a task ends that made no commits because it wrote to a
// clean-up's list. Nothing is left to merge, so what needs it may start.
const EndListed = "listed"

const (
	junkPart    = 10000 // lines one member goes through in one task
	junkDollars = 5.0   // finding and second look per junkPart lines: $0.74 for 1,650 in T-323's trial; T-305, with web research, about $10
)

type junkFinding struct {
	ID     string   `json:"id"`
	Type   string   `json:"type"`
	File   string   `json:"file"`
	From   int      `json:"from"`
	To     int      `json:"to"`
	What   string   `json:"what"`
	Proof  string   `json:"proof"`
	Action string   `json:"action"` // delete | merge | simplify | keep
	Risk   string   `json:"risk"`   // none | low | high
	Lines  int      `json:"lines"`  // lines that go
	Also   []string `json:"also,omitempty"`
	Owner  string   `json:"owner,omitempty"` // why only the owner may say
	Win    string   `json:"win,omitempty"`   // what gets better
	By     string   `json:"by"`              // the copy that wrote it, and its task
	Task   string   `json:"task"`
	Text   string   `json:"text,omitempty"` // the lines as they were listed: what a stay holds

	Session string `json:"session,omitempty"` // the Pi session that wrote it

	Holds     *bool  `json:"holds,omitempty"` // the second look; nil: none yet
	Why       string `json:"why,omitempty"`
	CheckedBy string `json:"checkedBy,omitempty"`
	Fix       string `json:"fix,omitempty"` // the task that removes it
}

type junkList struct {
	Name     string         `json:"name"`
	Findings []*junkFinding `json:"findings"`
	Tasks    []string       `json:"tasks"` // those that found or checked
	Fixes    []string       `json:"fixes,omitempty"`
	Reported bool           `json:"reported,omitempty"`
}

// junkStay is one line of stays.jsonl: junk-looking text that stays, with the
// reason. It holds while text still stands in file.
type junkStay struct {
	File string `json:"file"`
	From int    `json:"from"`
	To   int    `json:"to"`
	Type string `json:"type"`
	What string `json:"what"`
	Why  string `json:"why"`
	Text string `json:"text"`
	List string `json:"list"`
	At   string `json:"at"`
}

type junkRequest struct {
	Action   string         `json:"action"` // size | show | add | check | keep | file
	List     string         `json:"list"`
	Paths    []string       `json:"paths"`
	Since    string         `json:"since"`
	Findings []*junkFinding `json:"findings"`
	Verdicts []struct {
		ID    string `json:"id"`
		Holds *bool  `json:"holds"`
		Why   string `json:"why"`
		Lines *int   `json:"lines"`
		Owner string `json:"owner"`
	} `json:"verdicts"`
	Groups []struct {
		Title string   `json:"title"`
		IDs   []string `json:"ids"`
	} `json:"groups"`
	Card string `json:"card"` // the owner's Yes for findings only he may say
}

// junkBy is who calls junk_list: a copy, the task it works on, if any, and
// the Pi session it is in.
type junkBy struct {
	copy, task, session string
	lead                bool
	again               bool // a check was refused for want of a fresh session
}

var junkName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,60}$`)

// junkEnv makes the extension register junk_list: a team that works on code.
func (f *Factory) junkEnv() []string {
	if f.def.Report {
		return nil
	}
	return []string{"RIGROLL_JUNK=1"}
}

// junkTools is junk_list's name, for a worker's own list of tools.
func (f *Factory) junkTools() []string {
	if f.def.Report {
		return nil
	}
	return []string{"junk_list"}
}

// JunkList is the junk_list tool.
func (f *Factory) JunkList(copyName string, raw []byte) (string, error) {
	var in junkRequest
	if err := json.Unmarshal(raw, &in); err != nil {
		return "", errors.New("The request could not be read: " + err.Error())
	}
	m := f.Member(copyName)
	if m == nil {
		return "", fmt.Errorf("There is no member %q.", copyName)
	}
	m.mu.Lock()
	by := &junkBy{copy: m.Copy, task: m.current, session: m.piID, lead: m.Name == f.def.Foreman}
	m.mu.Unlock()
	out, err := f.junk(by, in)
	if by.again {
		// Asked before the answer goes back, so it comes after this step.
		if err := m.fresh("a finding is checked in another session than the one that wrote it"); err != nil {
			log.Printf("clean-up: %v", err)
		}
	}
	return out, err
}

func (f *Factory) junk(by *junkBy, in junkRequest) (string, error) {
	if f.def.Report {
		return "", errors.New("A research team has no code to clean.")
	}
	if in.Action == "size" {
		return f.junkSize(in.Paths, in.Since)
	}
	if !junkName.MatchString(in.List) || in.List == "stays" {
		return "", errors.New("Name the clean-up (list): small letters, digits, dots and dashes, as in tests-dec.")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	l, err := f.junkRead(in.List)
	if err != nil {
		return "", err
	}
	switch in.Action {
	case "show":
		return f.junkShow(l, in.Paths), nil
	case "add", "check":
		it := f.find(by.task)
		if !isTask(it) {
			return "", errors.New("Findings are added and checked in a task: file one with task_create.")
		}
		if in.Action == "add" {
			return f.junkAdd(l, by, it, in.Findings)
		}
		return f.junkCheck(l, by, in)
	case "keep":
		if !by.lead {
			return "", errors.New("Only the Lead keeps what the owner said No to.")
		}
		return f.junkDeclined(l, in)
	case "file":
		if !by.lead {
			return "", errors.New("Only the Lead files the fixes.")
		}
		return f.junkFile(l, in)
	}
	return "", errors.New("action is size, show, add, check, keep or file.")
}

// junkSize counts the lines in scope and says how the run is done. A large
// one has its expected cost said in the Lead's chat. Called without f.mu.
func (f *Factory) junkSize(paths []string, since string) (string, error) {
	if !f.git {
		return "", fmt.Errorf("This folder is not a git repository, so rig-roll cannot count its lines: count them yourself. Up to %d is one part; finding costs about $%.0f per %d lines.", junkPart, junkDollars, junkPart)
	}
	files, err := worktree.Lines(f.Project, since, paths)
	if err != nil {
		return "", err
	}
	total, folders := 0, map[string]int{}
	for name, n := range files {
		total += n
		folders[folderOf(name)] += n
	}
	if total == 0 {
		return "No tracked text file is in that scope: nothing to look at.", nil
	}
	if total <= junkPart {
		return fmt.Sprintf("Small: %d lines in %d files. One part, one member.", total, len(files)), nil
	}
	line := fmt.Sprintf("A clean-up of about %d lines: finding costs about $%.0f at list prices, and fixing comes on top.", total, math.Ceil(float64(total)*junkDollars/junkPart))
	f.emit(Event{Kind: "note", Member: f.def.Foreman, Text: line})
	f.changed()
	var b strings.Builder
	fmt.Fprintf(&b, "Large: %d lines in %d files. Cut it into about %d parts of up to %d lines each.\nrig-roll showed the owner this line in your chat; say it in your answer too: %s\n\nLines by folder:", total, len(files), (total+junkPart-1)/junkPart, junkPart, line)
	for i, dir := range byCount(folders) {
		if i == 40 {
			b.WriteString("\n- and smaller folders")
			break
		}
		fmt.Fprintf(&b, "\n- %s: %d", dir, folders[dir])
	}
	return b.String(), nil
}

// folderOf is the folder a file counts under, two levels at most.
func folderOf(name string) string {
	parts := strings.Split(name, "/")
	return cmp.Or(strings.Join(parts[:min(2, len(parts)-1)], "/"), "the top folder")
}

func byCount(n map[string]int) []string {
	var keys []string
	for k := range n {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int { return cmp.Or(n[b]-n[a], strings.Compare(a, b)) })
	return keys
}

func (f *Factory) junkDir() string { return filepath.Join(f.dir, "cleanup") }

func (f *Factory) junkRead(name string) (*junkList, error) {
	l := &junkList{Name: name}
	_, err := store.ReadJSON(filepath.Join(f.junkDir(), name+".json"), l)
	return l, err
}

// junkSave keeps the list and its readable form beside it.
func (f *Factory) junkSave(l *junkList) error {
	if err := store.WriteJSON(filepath.Join(f.junkDir(), l.Name+".json"), l); err != nil {
		return err
	}
	return store.WriteFile(filepath.Join(f.junkDir(), l.Name+".md"), []byte(f.junkText(l, true, nil)))
}

// junkLines are the lines of a project's file as task it sees it.
func (f *Factory) junkLines(it *Item, file string) ([]string, error) {
	if !filepath.IsLocal(filepath.FromSlash(file)) {
		return nil, fmt.Errorf("%q is not a path inside the project", file)
	}
	dir := f.Project
	if it != nil {
		dir = f.workOf(it)
	}
	root, err := os.OpenRoot(dir) // a link must not lead out of the project
	if err != nil {
		return nil, err
	}
	defer root.Close()
	b, err := root.ReadFile(filepath.FromSlash(file))
	if err != nil {
		return nil, fmt.Errorf("there is no file %s in the project", file)
	}
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n"), nil
}

// stays are the lines of stays.jsonl. One that cannot be read is passed over.
func (f *Factory) junkStays() (out []junkStay) {
	b, _ := os.ReadFile(filepath.Join(f.junkDir(), "stays.jsonl"))
	for _, line := range strings.Split(string(b), "\n") {
		var s junkStay
		if json.Unmarshal([]byte(line), &s) == nil && s.File != "" && s.Text != "" {
			out = append(out, s)
		}
	}
	return out
}

// standsAt is the line the stay's text now starts at, nearest to where it was
// judged, or 0 when the place has changed.
func (s junkStay) standsAt(lines []string) int {
	want := strings.Split(s.Text, "\n")
	best := 0
	for i := 0; i+len(want) <= len(lines); i++ {
		if slices.Equal(lines[i:i+len(want)], want) && (best == 0 || abs(i+1-s.From) < abs(best-s.From)) {
			best = i + 1
		}
	}
	return best
}

func abs(n int) int { return max(n, -n) }

// junkKeep holds a finding's text as one that stays.
func (f *Factory) junkKeep(l *junkList, x *junkFinding, why string) error {
	return store.Append(filepath.Join(f.junkDir(), "stays.jsonl"), junkStay{File: x.File, From: x.From, To: x.To, Type: x.Type, What: x.What, Why: why,
		Text: x.Text, List: l.Name, At: now()})
}

func (f *Factory) junkAdd(l *junkList, by *junkBy, it *Item, in []*junkFinding) (string, error) {
	stays := f.junkStays()
	var added, refused []string
	for i, x := range in {
		if x == nil {
			continue
		}
		x.File = path.Clean(filepath.ToSlash(strings.TrimSpace(x.File)))
		x.What, x.Proof, x.Win, x.Owner = oneLine(x.What), oneLine(x.Proof), oneLine(x.Win), oneLine(x.Owner)
		x.Holds, x.Why, x.CheckedBy, x.Fix = nil, "", "", ""
		no := func(why string) {
			refused = append(refused, fmt.Sprintf("finding %d (%s:%d-%d): %s", i+1, x.File, x.From, x.To, why))
		}
		lines, err := f.junkLines(it, x.File)
		switch {
		case err != nil:
			no(err.Error())
			continue
		case x.From < 1 || x.To < x.From || x.To > len(lines):
			no(fmt.Sprintf("the file has %d lines; from and to lie in it", len(lines)))
			continue
		case x.Type == "" || x.What == "" || x.Proof == "":
			no("type, what and proof are needed")
			continue
		case !slices.Contains([]string{"delete", "merge", "simplify", "keep"}, x.Action):
			no("action is delete, merge, simplify or keep")
			continue
		case !slices.Contains([]string{"none", "low", "high"}, x.Risk):
			no("risk is none, low or high")
			continue
		}
		if why := stayed(stays, lines, x); why != "" {
			no("it was judged to stay, and the place has not changed: " + why)
			continue
		}
		if j := slices.IndexFunc(l.Findings, func(y *junkFinding) bool {
			return y.File == x.File && y.Type == x.Type && y.From <= x.To && x.From <= y.To
		}); j >= 0 {
			no("already in the list as " + l.Findings[j].ID)
			continue
		}
		x.ID, x.By, x.Task, x.Session = fmt.Sprintf("F%d", len(l.Findings)+1), by.copy, by.task, by.session
		x.Text = strings.Join(lines[x.From-1:x.To], "\n")
		if x.Action == "keep" {
			x.Lines = 0
			if err := f.junkKeep(l, x, x.Proof); err != nil {
				return "", err
			}
		}
		x.Lines = max(x.Lines, 0)
		l.Findings = append(l.Findings, x)
		added = append(added, x.ID)
	}
	l.looked(by.task) // also when nothing was added: it looked
	if err := f.junkSave(l); err != nil {
		return "", err
	}
	out := fmt.Sprintf("Added %d to the list %s", len(added), l.Name)
	if len(added) > 0 {
		out += ": " + strings.Join(added, ", ")
	}
	out += "."
	if len(refused) > 0 {
		out += "\nNot added:\n- " + strings.Join(refused, "\n- ")
	}
	return out, nil
}

// stayed is why a finding is about text that was judged to stay: most of its
// lines are a stay's that still stands.
func stayed(stays []junkStay, lines []string, x *junkFinding) string {
	for _, s := range stays {
		if s.File != x.File {
			continue
		}
		at := s.standsAt(lines)
		if at == 0 {
			continue
		}
		end := at + strings.Count(s.Text, "\n")
		if both := min(end, x.To) - max(at, x.From) + 1; 2*both > x.To-x.From+1 {
			return s.Why
		}
	}
	return ""
}

func (f *Factory) junkCheck(l *junkList, by *junkBy, in junkRequest) (string, error) {
	var done int
	var refused []string
	for _, v := range in.Verdicts {
		x := l.finding(v.ID)
		switch {
		case x == nil:
			refused = append(refused, v.ID+": no such finding in "+l.Name)
		case v.Holds == nil || strings.TrimSpace(v.Why) == "":
			refused = append(refused, v.ID+": say holds (true or false) and why")
		case x.Action == "keep":
			refused = append(refused, v.ID+": it stays already")
		case x.By == by.copy && x.Task == by.task:
			refused = append(refused, v.ID+": you wrote it in this task. Another member checks it, or you in a later task.")
		case x.By == by.copy && x.Session == by.session:
			// Only the Lead keeps one session from task to task.
			by.again = true
			refused = append(refused, v.ID+": you wrote it in this session. A fresh one starts after this step: check it there.")
		case x.Holds != nil && (*v.Holds || !*x.Holds):
			refused = append(refused, v.ID+": it is checked already")
		default:
			// A finding that held may still prove wrong while it is fixed.
			x.Holds, x.Why, x.CheckedBy = v.Holds, oneLine(v.Why), by.copy
			x.Owner = cmp.Or(oneLine(v.Owner), x.Owner)
			if v.Lines != nil {
				x.Lines = max(*v.Lines, 0)
			}
			if !*v.Holds {
				if err := f.junkKeep(l, x, x.Why); err != nil {
					return "", err
				}
			}
			done++
		}
	}
	l.looked(by.task)
	if err := f.junkSave(l); err != nil {
		return "", err
	}
	out := fmt.Sprintf("Checked %d. %d of the list %s wait for a check.", done, len(l.unchecked()), l.Name)
	if len(refused) > 0 {
		out += "\nNot taken:\n- " + strings.Join(refused, "\n- ")
	}
	return out, nil
}

// looked notes a task that found or checked: it ends listed.
func (l *junkList) looked(task string) {
	if !slices.Contains(l.Tasks, task) {
		l.Tasks = append(l.Tasks, task)
	}
}

func (l *junkList) finding(id string) *junkFinding {
	i := slices.IndexFunc(l.Findings, func(x *junkFinding) bool { return strings.EqualFold(x.ID, strings.TrimSpace(id)) })
	if i < 0 {
		return nil
	}
	return l.Findings[i]
}

func (x *junkFinding) stays() bool { return x.Action == "keep" || x.Holds != nil && !*x.Holds }

func (l *junkList) unchecked() (out []*junkFinding) {
	for _, x := range l.Findings {
		if !x.stays() && x.Holds == nil {
			out = append(out, x)
		}
	}
	return out
}

// sorted splits the findings: removable, those only the owner may say, and
// those that stay. Unchecked ones are in none.
func (l *junkList) sorted() (removable, owner, stays []*junkFinding) {
	for _, x := range l.Findings {
		switch {
		case x.stays():
			stays = append(stays, x)
		case x.Holds == nil:
		case x.Owner != "":
			owner = append(owner, x)
		default:
			removable = append(removable, x)
		}
	}
	best := func(a, b *junkFinding) int { return b.Lines - a.Lines }
	slices.SortStableFunc(removable, best)
	slices.SortStableFunc(owner, best)
	return removable, owner, stays
}

func (x *junkFinding) place() string { return fmt.Sprintf("%s:%d-%d", x.File, x.From, x.To) }

// entry is a finding in full.
func (x *junkFinding) entry() string {
	s := fmt.Sprintf("- **%s** · %s · `%s` · %s · risk %s · %s\n  - %s\n  - Proof: %s", x.ID, x.Type, x.place(), x.Action, x.Risk, junkLinesOf(x.Lines), x.What, x.Proof)
	if x.Win != "" {
		s += "\n  - Gets better: " + x.Win
	}
	if x.Why != "" {
		s += "\n  - Second look: " + x.Why
	}
	if x.Owner != "" {
		s += "\n  - Needs your word: " + x.Owner
	}
	if len(x.Also) > 0 {
		s += "\n  - Also changes: " + strings.Join(x.Also, ", ")
	}
	if x.Fix != "" {
		s += "\n  - Fixed in " + x.Fix
	}
	return s
}

func junkStays(n int) string {
	return plural2(n, "looks like junk and stays", "look like junk and stay")
}

func junkLinesOf(n int) string { return fmt.Sprintf("%d line%s", n, plural2(n, "", "s")) }

// junkShort is the part of the list in plain words.
func junkShort(l *junkList) string {
	removable, owner, stays := l.sorted()
	lines, types, folders := 0, map[string]int{}, map[string]int{}
	for _, x := range removable {
		lines += x.Lines
		types[x.Type] += x.Lines
		folders[folderOf(x.File)] += x.Lines
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d finding%s can be removed, about %s. %d %s your word. %d %s for a second look. %d %s.\n",
		len(removable), plural2(len(removable), "", "s"), junkLinesOf(lines), len(owner), plural2(len(owner), "needs", "need"), len(l.unchecked()), plural2(len(l.unchecked()), "waits", "wait"), len(stays), junkStays(len(stays)))
	counted := func(title string, n map[string]int) {
		var parts []string
		for i, k := range byCount(n) {
			if i == 6 {
				break
			}
			parts = append(parts, fmt.Sprintf("%s (%s)", k, junkLinesOf(n[k])))
		}
		if len(parts) > 0 {
			fmt.Fprintf(&b, "\n%s: %s.\n", title, strings.Join(parts, ", "))
		}
	}
	counted("Types", types)
	counted("Where most of it is", folders)
	if len(removable) > 0 {
		b.WriteString("\nBest first:\n\n")
		for i, x := range removable[:min(5, len(removable))] {
			fmt.Fprintf(&b, "%d. %s, %s: %s (%s).", i+1, x.ID, x.File, x.What, junkLinesOf(x.Lines))
			if x.Win != "" {
				b.WriteString(" Gets better: " + x.Win)
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// junkText is the list as it is read: the short part, then every finding,
// or only those under paths.
func (f *Factory) junkText(l *junkList, stays bool, paths []string) string {
	removable, owner, kept := l.sorted()
	var b strings.Builder
	fmt.Fprintf(&b, "# Clean-up %s\n\n%s", l.Name, junkShort(l))
	part := func(title string, list []*junkFinding) {
		n := 0
		for _, x := range list {
			if len(paths) > 0 && !slices.ContainsFunc(paths, func(p string) bool { return under(x.File, p) }) {
				continue
			}
			if n == 0 {
				fmt.Fprintf(&b, "\n## %s\n\n", title)
			}
			n++
			b.WriteString(x.entry() + "\n")
		}
	}
	part("Can be removed", removable)
	part("Needs your word", owner)
	part("Not checked yet", l.unchecked())
	if stays {
		part("Stays", kept)
	}
	return b.String()
}

func under(file, p string) bool {
	p = strings.TrimSuffix(p, "/")
	ok, _ := path.Match(p, file)
	base, _ := path.Match(p, path.Base(file))
	return ok || base || file == p || strings.HasPrefix(file, p+"/")
}

// junkShow is the list and what earlier clean-ups judged to stay.
func (f *Factory) junkShow(l *junkList, paths []string) string {
	s := f.junkText(l, true, paths)
	var kept []string
	for _, x := range f.junkStays() {
		if len(paths) > 0 && !slices.ContainsFunc(paths, func(p string) bool { return under(x.File, p) }) {
			continue
		}
		if lines, err := f.junkLines(nil, x.File); err == nil {
			if at := x.standsAt(lines); at > 0 {
				kept = append(kept, fmt.Sprintf("- %s:%d-%d (%s): %s Stays: %s", x.File, at, at+strings.Count(x.Text, "\n"), x.Type, x.What, x.Why))
			}
		}
	}
	if len(kept) > 0 {
		s += "\n## Judged to stay, still unchanged: do not list these again\n\n" + strings.Join(kept, "\n") + "\n"
	}
	return s
}

// junkFile files the fixes, one task for each group, in the order given.
// Call with f.mu held.
func (f *Factory) junkFile(l *junkList, in junkRequest) (string, error) {
	if len(in.Groups) == 0 {
		return "", errors.New("Give the groups: [{title, ids}], best first; each becomes a task.")
	}
	seen := map[string]bool{}
	groups := make([][]*junkFinding, len(in.Groups))
	for i, g := range in.Groups {
		if strings.TrimSpace(g.Title) == "" || len(g.IDs) == 0 {
			return "", errors.New("Each group has a title and ids.")
		}
		for _, id := range g.IDs {
			x := l.finding(id)
			switch {
			case x == nil:
				return "", fmt.Errorf("There is no finding %s in %s. Nothing was filed.", id, l.Name)
			case x.stays():
				return "", fmt.Errorf("%s stays: it is not to be removed. Nothing was filed.", x.ID)
			case x.Holds == nil:
				return "", fmt.Errorf("%s had no second look: someone who did not write it checks it first. Nothing was filed.", x.ID)
			case x.Owner != "" && !f.ownerSaidYes(in.Card, l.Name, x.ID):
				return "", fmt.Errorf("%s needs the owner's word (%s), in auto mode too: ask him with ask_owner, naming %s and the clean-up %s in the question, and after his Yes file it with card set to that card's id. Nothing was filed.", x.ID, x.Owner, x.ID, l.Name)
			case seen[x.ID] || x.Fix != "" && !f.junkGaveUp(x.Fix):
				return "", fmt.Errorf("%s is filed already. Nothing was filed.", x.ID)
			}
			seen[x.ID] = true
			groups[i] = append(groups[i], x)
		}
	}
	if err := f.partsHold(); err != nil {
		return "", err
	}
	// The files of each fix that is not merged yet, of any clean-up: a new one
	// that shares any of them waits for it.
	busy := map[string][]string{}
	open := []string{}
	for _, other := range f.junkLists() {
		for _, x := range other.Findings {
			if it := f.find(x.Fix); it != nil && it.Lane != LaneDone && !f.junkGaveUp(x.Fix) {
				if busy[x.Fix] == nil {
					open = append(open, x.Fix)
				}
				busy[x.Fix] = append(busy[x.Fix], x.files()...)
			}
		}
	}
	var out []string
	for i, g := range groups {
		var files, needs []string
		for _, x := range g {
			files = append(files, x.files()...)
		}
		for _, id := range open {
			if slices.ContainsFunc(files, func(p string) bool { return slices.Contains(busy[id], p) }) {
				needs = append(needs, id)
			}
		}
		title := "Clean-up: " + oneLine(in.Groups[i].Title)
		var b strings.Builder
		fmt.Fprintf(&b, "%s\n\nRemove these findings of junk code, from the clean-up %s. Each held under a second look. Read the slop-check skill, \"How to remove\", and \"A fix task\" in its clean-up.md: behaviour stays the same, and the project's check passes before and after.\n\n", title, l.Name)
		for _, x := range g {
			b.WriteString(x.entry() + "\n")
		}
		id := f.openTask(LaneWaiting, b.String(), title, f.def.Foreman, nil, nil, nil, needs...)
		for _, x := range g {
			x.Fix = id
		}
		l.Fixes = append(l.Fixes, id)
		open, busy[id] = append(open, id), files
		row := id + " " + title
		if len(needs) > 0 {
			row += " (after " + strings.Join(needs, ", ") + ")"
		}
		out = append(out, row)
	}
	l.Reported = false
	f.wakeEngine()
	if err := f.junkSave(l); err != nil {
		return "", err
	}
	return "Filed:\n- " + strings.Join(out, "\n- ") + "\nrig-roll posts the clean-up's report itself when the last of them ends.", nil
}

func (x *junkFinding) files() []string {
	out := []string{x.File}
	for _, p := range x.Also {
		out = append(out, path.Clean(filepath.ToSlash(strings.TrimSpace(p))))
	}
	return out
}

// junkOver says a fix task is at its end: done, or stopped with an end word.
// One parked with none (a failed model, a No on a spend card, a stopped
// stage) is paused: Continue goes on with it.
func junkOver(it *Item) bool {
	return it == nil || it.Lane == LaneDone || it.Lane == LaneStopped && it.Ended != ""
}

// junkGaveUp says a fix task ended or stopped with nothing of it merged.
func (f *Factory) junkGaveUp(id string) bool {
	it := f.find(id)
	return junkOver(it) && (it == nil || it.Ended == EndListed || it.Ended == EndKept || !f.needMet(it))
}

// junkDeclined keeps the findings the owner said No to, so that no later run
// lists them and asks him again. Call with f.mu held.
func (f *Factory) junkDeclined(l *junkList, in junkRequest) (string, error) {
	if len(in.Verdicts) == 0 {
		return "", errors.New("Give verdicts: [{id, why}].")
	}
	for _, v := range in.Verdicts {
		x := l.finding(v.ID)
		switch {
		case x == nil:
			return "", fmt.Errorf("There is no finding %s in %s. Nothing was kept.", v.ID, l.Name)
		case strings.TrimSpace(v.Why) == "":
			return "", fmt.Errorf("Say why %s stays, in the owner's words. Nothing was kept.", x.ID)
		case x.Fix != "" && !f.junkGaveUp(x.Fix):
			return "", fmt.Errorf("%s is filed already, in %s. Nothing was kept.", x.ID, x.Fix)
		}
		if d := f.ownerAnswer(in.Card, l.Name, x.ID); d == nil || d.Answer == "yes" {
			return "", fmt.Errorf("card is your question that names %s and the clean-up %s, and that the owner himself answered with a No. Nothing was kept.", x.ID, l.Name)
		}
	}
	for _, v := range in.Verdicts {
		x := l.finding(v.ID)
		if x.stays() {
			continue
		}
		x.Action, x.Why = "keep", oneLine(v.Why)
		if err := f.junkKeep(l, x, x.Why); err != nil {
			return "", err
		}
	}
	if err := f.junkSave(l); err != nil {
		return "", err
	}
	return "Kept: no later clean-up lists them while their text is unchanged.", nil
}

// ownerAnswer is card, when it is the Lead's question that names finding id
// and its clean-up and that the owner himself answered. Ids start at F1 in
// every list, so the id alone would let an old answer count for another
// finding.
func (f *Factory) ownerAnswer(card, list, id string) *Decision {
	named := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(id) + `\b`)
	of := regexp.MustCompile(`(?i)(^|[^a-z0-9._-])` + regexp.QuoteMeta(list) + `($|[^a-z0-9_-])`)
	for _, it := range f.items {
		for _, d := range it.Decisions {
			asked := d.Question + "\n" + strings.Join(d.Evidence, "\n")
			if d.ID == card && d.Kind == "ask" && d.From == f.def.Foreman && d.Answer != "" && d.By == "you" &&
				named.MatchString(asked) && of.MatchString(asked) {
				return d
			}
		}
	}
	return nil
}

// ownerSaidYes says whether the owner answered that question with a Yes.
func (f *Factory) ownerSaidYes(card, list, id string) bool {
	d := f.ownerAnswer(card, list, id)
	return d != nil && d.Answer == "yes"
}

// junkLists are the team's clean-ups.
func (f *Factory) junkLists() (out []*junkList) {
	files, _ := filepath.Glob(filepath.Join(f.junkDir(), "*.json"))
	for _, p := range files {
		l, err := f.junkRead(strings.TrimSuffix(filepath.Base(p), ".json"))
		if err != nil {
			log.Printf("clean-up %s: %v", p, err)
			continue
		}
		out = append(out, l)
	}
	return out
}

// junkOf is the clean-up that task it, or a piece of the goal it, found or
// checked in.
func (f *Factory) junkOf(it *Item) *junkList {
	for _, l := range f.junkLists() {
		if slices.ContainsFunc(l.Tasks, func(id string) bool {
			x := f.find(id)
			return id == it.ID || x != nil && x.PartOf == it.ID
		}) {
			return l
		}
	}
	return nil
}

// junkEnd ends a task with no commits that wrote to a clean-up: it is listed,
// and the list is shown on it. false for any other task. Call with f.mu held;
// the caller saves.
func (f *Factory) junkEnd(it *Item) bool {
	l := f.junkOf(it)
	if l == nil {
		return false
	}
	if slices.Contains(l.Fixes, it.ID) {
		// A fix whose findings proved wrong: nothing to merge, so what needs
		// it goes on, but nothing was removed. junkMoved adds the report.
		it.Summary = "Nothing removed: the list says why."
		f.finish(it, EndListed)
		f.junkDrop(it)
		return true
	}
	waiting := len(l.unchecked())
	removable, owner, stays := l.sorted()
	short := junkShort(l)
	f.finish(it, EndListed)
	it.Summary = fmt.Sprintf("Listed: %d finding%s can be removed, %d %s your word, %d not checked yet.", len(removable), plural2(len(removable), "", "s"), len(owner), plural2(len(owner), "needs", "need"), waiting)
	head := fmt.Sprintf("In short: The junk code is listed, and %d finding%s can be removed.\n", len(removable), plural2(len(removable), "", "s"))
	if n := len(owner); n == 1 {
		head += "You need to: say whether the finding that needs your word can go.\n"
	} else if n > 1 {
		head += fmt.Sprintf("You need to: say which of the %d findings that need your word can go.\n", n)
	}
	it.Report = "# Clean-up " + l.Name + "\n\n" + head + "\n" + short
	it.Run.Work = it.Report // what the phone gets, not the finder's hand-over
	text := it.Report
	if waiting == 0 {
		text = f.junkText(l, true, nil)
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, Files: []string{filepath.Join(f.junkDir(), l.Name+".md")}, At: now(), Result: true})
	f.junkDrop(it)
	if waiting == 0 && len(removable)+len(owner)+len(stays) > 0 {
		// The Lead files the fixes, or asks the owner which.
		next := "Auto mode is off: tell the owner the best clean-ups with their ids and ask which to do. File what he picks with junk_list file."
		if f.st.Config.Auto {
			next = "Auto mode is on: file the fixes now with junk_list file. Findings that need the owner's word go to him as a question, never straight to a task."
		}
		if len(removable)+len(owner) == 0 {
			next = "There is nothing to remove: tell the owner so in a line."
		}
		note := fmt.Sprintf("rig-roll: the clean-up %s is listed on %s and checked: %d findings can be removed, %d need the owner's word, %d stay. If other find or check tasks of this list are still open, wait for them. %s Read \"Fixing\" in clean-up.md of your slop-check skill first.", l.Name, it.ID, len(removable), len(owner), len(stays), next)
		f.job(func() { f.queueLeadNote("", "note", note, "", false, nil) })
	}
	return true
}

// junkPiece ends a goal's piece that only found or checked: nothing of it
// goes onto the goal's branch, and what needs it goes on. false for any other
// piece. Call with f.mu held.
func (f *Factory) junkPiece(it, goal *Item) bool {
	if f.junkOf(it) == nil {
		return false
	}
	it.Summary = "Listed, for its goal " + goal.ID + "."
	f.finish(it, endOnGoal)
	f.junkDrop(it)
	f.saveItem(it)
	return true
}

// junkDrop removes the folder and the empty branch of a task that only listed,
// so the project's branches are as they were.
func (f *Factory) junkDrop(it *Item) {
	f.dropWork(it)
	if f.git && it.Branch != "" && it.Run != nil && worktree.DeleteUnmerged(f.Project, it.Branch, it.Run.BaseCommit) == nil {
		it.Branch, it.Work = "", ""
	}
}

// junkMoved posts a clean-up's report when it moved, the last of its fixes to
// end. One that goes on again after the report makes another due. Call with
// f.mu held; the caller saves it.
func (f *Factory) junkMoved(it *Item) {
	if _, err := os.Stat(f.junkDir()); err != nil || !isTask(it) {
		return
	}
	for _, l := range f.junkLists() {
		if !slices.Contains(l.Fixes, it.ID) {
			continue
		}
		open := slices.ContainsFunc(l.Fixes, func(id string) bool {
			x := f.find(id)
			if junkOver(x) {
				return false
			}
			// One in Blocked for a fix that gave up waits for good.
			return x.Lane != LaneBlocked || !slices.ContainsFunc(x.Needs, func(n string) bool { return f.needLost(n) != "" && junkOver(f.find(n)) })
		})
		if open == !l.Reported {
			continue
		}
		if !open {
			report := f.junkReport(l)
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: report, At: now(), Result: true})
			it.Report = strings.TrimSpace(it.Report + "\n\n" + report)
			f.emit(Event{Kind: "note", Member: f.def.Foreman, Text: report})
		}
		l.Reported = !open
		if err := f.junkSave(l); err != nil {
			log.Printf("clean-up %s: %v", l.Name, err)
		}
	}
}

// junkReport is the one report at a clean-up's end.
func (f *Factory) junkReport(l *junkList) string {
	removable, owner, stays := l.sorted()
	var went, left []string
	added, gone := 0, 0
	var merged []string
	for _, id := range l.Fixes {
		it := f.find(id)
		if it == nil || it.Ended == EndListed || it.Ended == EndKept || !f.needMet(it) {
			continue // a listed fix merged nothing
		}
		merged = append(merged, id)
		if f.git && it.MergeCommit != "" {
			files, err := worktree.Numstat(f.Project, it.MergeCommit+"^1", it.MergeCommit)
			if err != nil {
				log.Printf("clean-up %s: %v", l.Name, err)
			}
			for _, c := range files {
				added, gone = added+c.Added, gone+c.Removed
			}
		}
	}
	for _, x := range append(slices.Clone(removable), owner...) {
		if slices.Contains(merged, x.Fix) {
			went = append(went, x.ID)
		} else {
			left = append(left, x.ID)
		}
	}
	// One only the owner may say, and that stays, is his No or close to it:
	// it is not counted as proved wrong.
	wrong, declined := 0, 0
	for _, x := range stays {
		switch {
		case x.Holds == nil:
		case x.Owner != "":
			declined++
		default:
			wrong++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The clean-up %s is done.\n\n- Found: %d finding%s; %d proved wrong, %d %s", l.Name, len(l.Findings), plural2(len(l.Findings), "", "s"), wrong, len(stays)-wrong-declined, junkStays(len(stays)-wrong-declined))
	if declined > 0 {
		fmt.Fprintf(&b, ", %d that needed your word %s", declined, plural2(declined, "stays", "stay"))
	}
	b.WriteString(".\n")
	fmt.Fprintf(&b, "- Removed: %d finding%s, merged in %s.\n", len(went), plural2(len(went), "", "s"), cmp.Or(strings.Join(merged, ", "), "no task"))
	fmt.Fprintf(&b, "- Lines: %d gone, %d added: %d fewer.\n", gone, added, gone-added)
	fmt.Fprintf(&b, "- Cost of its tasks: $%.2f at list prices.\n", f.junkCost(l))
	if len(left) > 0 {
		fmt.Fprintf(&b, "- Left: %d finding%s (%s).\n", len(left), plural2(len(left), "", "s"), strings.Join(left[:min(20, len(left))], ", "))
	} else {
		b.WriteString("- Left: nothing.\n")
	}
	return b.String()
}

// junkCost is what the tasks of a clean-up cost, a goal's pieces with it.
func (f *Factory) junkCost(l *junkList) (sum float64) {
	ids := map[string]bool{}
	var add func(id string)
	add = func(id string) {
		it := f.find(id)
		if it == nil || ids[id] {
			return
		}
		ids[id] = true
		sum += it.Cost
		if it.PartOf != "" {
			add(it.PartOf)
		}
		if it.Goal != nil {
			for _, p := range it.Goal.Pieces {
				add(p.Task)
			}
		}
	}
	for _, id := range append(slices.Clone(l.Tasks), l.Fixes...) {
		add(id)
	}
	return sum
}

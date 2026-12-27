package factory

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"rigroll/internal/store"
	"rigroll/internal/usage"
	"rigroll/internal/worktree"
)

// The tidy-up (task-architecture design, §4): an ended task leaves nothing
// behind but its record. owns names everything a task has on disk, in git
// and in state.json. A sweep works out a plan, what no task owns (or, for
// what is needed only while a task is open, no open task), and removes it
// one thing at a time. The plan is never saved and every removal is final on
// its own, so a sweep that is cut short is finished by the next one.
//
// It runs when the team opens, once a day, on "Tidy now", and for one task
// when that task ends or the last turn on it does. Each removal checks its
// condition again with f.mu held, just before it is made, and leaves one
// line in the tidy log, logs/tidy-<month>.jsonl. A branch that was never
// merged goes only through the owner's card (branches.go).
//
// Deleting is for good, so in doubt a thing is kept and the plan says why.

const (
	tidyEvery  = 24 * time.Hour
	tmpAge     = time.Minute         // a write that takes longer was cut short
	uploadAge  = 30 * 24 * time.Hour // a picture no one named
	branchAge  = 30 * 24 * time.Hour // from a task's end to the branches card, and from a No to the next
	backupAge  = 90 * 24 * time.Hour
	rawLogDays = 7 // days a copy's raw output is kept
	// Go marks a cache file it uses at most once an hour, so less than a few
	// hours could take a file a running build still needs.
	goCacheAge = 3 * time.Hour
)

// workFolders are the folders in rig-roll's own that hold work, not its files.
var workFolders = []string{"tasks", "work", "check", "lead-scratch"}

// tidyClock is the sweep's clock; tidyCut, set by a test, is asked before
// each removal and ends the sweep there when it says true, as a crash would.
var (
	tidyClock = time.Now
	tidyCut   func() bool
)

// tidyState is what is kept between sweeps.
type tidyState struct {
	Last string `json:"last,omitempty"` // when the last whole sweep began
	// Kept are the unmerged branches the owner chose to keep, with the
	// time until which they are not asked about again.
	Kept map[string]string `json:"kept,omitempty"`
}

// TidyEntry is one thing the next sweep removes, or keeps and why.
type TidyEntry struct {
	Group string `json:"group"` // archive | folders | branches | sessions | files
	What  string `json:"what"`  // a path in .rig-roll, a branch, or an entry of state.json
	Task  string `json:"task,omitempty"`
	Why   string `json:"why"`
	Size  int64  `json:"size,omitempty"` // bytes on disk
	// Failed is what the last try to remove it said.
	Failed string `json:"failed,omitempty"`
}

// TidyPlan is what a sweep would do now.
type TidyPlan struct {
	Remove []TidyEntry `json:"remove"`
	Keep   []TidyEntry `json:"keep"`
	Size   int64       `json:"size"`           // of everything in Remove
	Last   string      `json:"last,omitempty"` // when the last whole sweep began
	// Card is the open branches card, on the item CardItem.
	Card     string `json:"card,omitempty"`
	CardItem string `json:"cardItem,omitempty"`
}

// TidyLine is one line of the tidy log.
type TidyLine struct {
	At     string `json:"at"`
	Group  string `json:"group,omitempty"`
	What   string `json:"what"`
	Task   string `json:"task,omitempty"`
	Why    string `json:"why"`
	Size   int64  `json:"size,omitempty"`
	Result string `json:"result"` // "removed", "moved" (to the archive), or "failed: ..."
	Failed bool   `json:"failed,omitempty"`
}

// removal is one step of a plan. keep says why it must not be made after
// all ("" when it may), do makes it; both are called with f.mu held.
type removal struct {
	TidyEntry
	keep func() string
	do   func() error
}

// --- what a task owns ---

// Owned is everything one task has. The record stays as long as its file;
// the work is needed only while the task is open.
type Owned struct {
	// The record, as paths in .rig-roll.
	Items        []string // its file and its work items'
	Conversation string   // its folder in conversations/
	Uploads      []string // the pictures its words name
	// The work.
	Folder    string            // its worktree, tasks/<id>
	GitRecord string            // git's record of a worktree whose folder is gone
	Branches  []worktree.Branch // rig-roll/<id>-...
	Sessions  []string          // Pi's session files
	Entries   []string          // keys of State.Sessions
	Costs     [][2]string       // role and session of MemberState.SessionCost
	Turns     []string          // the Lead's turns about it
	Mail      []string          // and their pictures
	Copies    []string          // the copies that work on it
}

var (
	itemIDRE     = regexp.MustCompile(`^[A-Z]-\d+$`)
	itemFileRE   = regexp.MustCompile(`^([A-Z]-\d+)(\.\d+)?\.json$`)
	taskBranchRE = regexp.MustCompile(`^rig-roll/(?:goal-)?([A-Z]-\d+)(?:-|$)`)
	// A session of a task ends in its id, and in .n after fresh starts; a
	// role's own chat and a copy's scratch line do not.
	taskSessionRE = regexp.MustCompile(`-([A-Z]-\d+)(\.\d+)?$`)
	mailFileRE    = regexp.MustCompile(`^(L-\d+)\.json$`)
	uploadRE      = regexp.MustCompile(`^\d{8}-\d{6}-`)
	tmpFileRE     = regexp.MustCompile(`^\..+\.\d+\.tmp$`)
	backupRE      = regexp.MustCompile(`^(format-\d+|notes|prompts)-(\d{8}T\d{6}Z)(-\d+)?$`)
	rawLogRE      = regexp.MustCompile(`-(\d{4}-\d{2})(-\d{2})?(\.\d+)?(\.jsonl|\.stderr\.log)$`)
)

// sessionTask is the task a session belongs to, by its id, or "".
func sessionTask(session string) string {
	if m := taskSessionRE.FindStringSubmatch(session); m != nil {
		return m[1]
	}
	return ""
}

// sessionIn is the session a file in sessions/ holds:
// 2026-12-20T15-41-03-598Z_<session>.jsonl.
func sessionIn(file string) string {
	_, s, ok := strings.Cut(file, "_")
	if !ok {
		return ""
	}
	return strings.TrimSuffix(s, ".jsonl")
}

// readDir lists a folder of .rig-roll; one that is not there is empty.
func (f *Factory) readDir(parts ...string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(filepath.Join(append([]string{f.dir}, parts...)...))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}

// owns names everything every task has on disk, in git and in state.json,
// by the task's id, also for an id with no task: that is what a sweep is
// after. It is the one place that knows where a task leaves something.
// With only, the pictures are not looked for: that reads every item.
// loose are the branches under rig-roll/ that no task's id is in.
// Called without f.mu held. An error means that something could not be
// read, and then nothing may be removed.
func (f *Factory) owns(only string) (all map[string]*Owned, loose []worktree.Branch, err error) {
	all = map[string]*Owned{}
	of := func(id string) *Owned {
		if all[id] == nil {
			all[id] = &Owned{}
		}
		return all[id]
	}
	dirs := func(name string, add func(o *Owned, path string)) error {
		entries, err := f.readDir(name)
		for _, e := range entries {
			if e.IsDir() && itemIDRE.MatchString(e.Name()) {
				add(of(e.Name()), filepath.Join(name, e.Name()))
			}
		}
		return err
	}
	if err := dirs("tasks", func(o *Owned, p string) { o.Folder = p }); err != nil {
		return nil, nil, err
	}
	if err := dirs("conversations", func(o *Owned, p string) { o.Conversation = p }); err != nil {
		return nil, nil, err
	}
	if f.git {
		for _, p := range worktree.Gone(f.Project, filepath.Join(f.dir, "tasks")) {
			if id := filepath.Base(filepath.FromSlash(p)); itemIDRE.MatchString(id) {
				of(id).GitRecord = p
			}
		}
		branches, err := worktree.Branches(f.Project)
		if err != nil {
			return nil, nil, err
		}
		for _, b := range branches {
			if m := taskBranchRE.FindStringSubmatch(b.Name); m != nil {
				of(m[1]).Branches = append(of(m[1]).Branches, b)
			} else {
				loose = append(loose, b)
			}
		}
	}
	files, err := f.readDir("sessions")
	if err != nil {
		return nil, nil, err
	}
	for _, e := range files {
		if id := sessionTask(sessionIn(e.Name())); id != "" && !e.IsDir() {
			of(id).Sessions = append(of(id).Sessions, filepath.Join("sessions", e.Name()))
		}
	}
	mail, err := f.readDir("lead-mail")
	if err != nil {
		return nil, nil, err
	}
	uploads, err := f.readDir("uploads")
	if err != nil {
		return nil, nil, err
	}

	f.mu.Lock()
	var items []*Item
	for id, it := range f.items {
		o := of(id)
		o.Items = append(o.Items, filepath.Join("items", id+".json"))
		if it.Parent != "" {
			of(it.Parent).Items = append(of(it.Parent).Items, filepath.Join("items", id+".json"))
		}
		items = append(items, it)
	}
	for key := range f.st.Sessions {
		if id := sessionTask(key); id != "" {
			of(id).Entries = append(of(id).Entries, key)
		}
	}
	for role, ms := range f.st.Members {
		for s := range ms.SessionCost {
			if id := sessionTask(s); id != "" {
				of(id).Costs = append(of(id).Costs, [2]string{role, s})
			}
		}
	}
	for _, t := range f.st.LeadQueue {
		if t.Task == "" {
			continue
		}
		o := of(t.Task)
		o.Turns = append(o.Turns, t.ID)
		for _, e := range mail {
			if e.Name() == t.ID+".json" {
				o.Mail = append(o.Mail, filepath.Join("lead-mail", e.Name()))
			}
		}
	}
	for copy, id := range f.busy {
		of(id).Copies = append(of(id).Copies, copy)
	}
	f.mu.Unlock()
	if len(uploads) > 0 && only == "" {
		for _, it := range items {
			f.mu.Lock()
			b, err := json.Marshal(it)
			f.mu.Unlock()
			if err != nil {
				return nil, nil, err
			}
			id := it.ID
			if it.Parent != "" {
				id = it.Parent
			}
			for _, e := range uploads {
				if bytes.Contains(b, []byte(e.Name())) {
					of(id).Uploads = append(of(id).Uploads, filepath.Join("uploads", e.Name()))
				}
			}
		}
	}
	for _, o := range all {
		for _, l := range [][]string{o.Items, o.Uploads, o.Sessions, o.Entries, o.Turns, o.Mail, o.Copies} {
			slices.Sort(l)
		}
		slices.SortFunc(o.Costs, func(a, b [2]string) int { return cmp.Compare(a[1], b[1]) })
	}
	return all, loose, nil
}

// --- where a task stands ---

// aside are the tasks whose files are not in items/: the damaged ones,
// which must lose nothing, and the archived ones.
type aside struct{ damaged, archived map[string]bool }

func (f *Factory) setAside() (aside, error) {
	a := aside{map[string]bool{}, map[string]bool{}}
	for dir, ids := range map[string]map[string]bool{"damaged": a.damaged, "archive": a.archived} {
		entries, err := f.readDir("items", dir)
		if err != nil {
			return a, err
		}
		for _, e := range entries {
			if m := itemFileRE.FindStringSubmatch(e.Name()); m != nil {
				ids[m[1]] = true
			}
		}
	}
	return a, nil
}

// standing is what the rules ask of a task.
type standing struct {
	known   bool   // its file is there
	open    string // why its work is still needed, "" when it has ended
	stopped bool   // ended, but it may go on from its branch
	since   time.Time
	words   string // "T-9 was merged 3 days ago"
}

// stands says where the task with this id stands now. Call with f.mu held.
func (f *Factory) stands(id string, a aside) standing {
	it := f.find(id)
	now := tidyClock()
	switch {
	case a.damaged[id]:
		return standing{known: true, open: id + "'s file is in items/damaged/"}
	case it == nil && a.archived[id]:
		return standing{known: true, words: id + " is in the archive"} // its file cannot be read
	case it == nil:
		return standing{words: "there is no task " + id}
	case it.Kind != "conversation":
		return standing{known: true, open: id + " is not a task"}
	case f.isActive(id):
		return standing{known: true, open: id + " is running"}
	case isTask(it) && it.Lane != LaneDone && it.Lane != LaneStopped:
		return standing{known: true, open: id + " is open (" + f.laneName(it.Lane) + ")"}
	case !isTask(it) && it.State != "done":
		return standing{known: true, open: id + " is open"}
	}
	at := it.LaneAt
	if at == "" {
		at = it.Updated
	}
	s := standing{known: true, stopped: it.Lane == LaneStopped}
	s.since, _ = time.Parse(time.RFC3339, at)
	how := map[string]string{EndMerged: "was merged", EndClosed: "was closed", EndNothingBuilt: "ended with nothing built", EndHandedBack: "was handed back", EndListed: "is listed", endOnGoal: "is on the branch of its goal", EndKept: "was kept, not for merging"}[it.Ended]
	if how == "" {
		if how = "ended without a merge"; s.stopped {
			how = "was stopped"
		}
	}
	s.words = id + " " + how + " " + daysAgo(s.since, now)
	return s
}

func daysAgo(at, now time.Time) string {
	if at.IsZero() {
		return "some time ago"
	}
	switch n := int(now.Sub(at).Hours() / 24); {
	case n <= 0:
		return "today"
	case n == 1:
		return "yesterday"
	default:
		return fmt.Sprintf("%d days ago", n)
	}
}

func day(t time.Time) string { return t.UTC().Format(dayLayout) }

// inFolder is the copy that is in a turn in dir, or nil: its Pi would lose
// the folder under its feet. Call with f.mu held.
func (f *Factory) inFolder(dir string) *Member {
	for _, m := range f.members {
		m.mu.Lock()
		there := m.busy && m.proc != nil && filepath.Clean(m.dir) == filepath.Clean(dir)
		m.mu.Unlock()
		if there {
			return m
		}
	}
	return nil
}

// folderHeld says why a task's folder stays although the task has ended, or
// "". Call with f.mu held.
func (f *Factory) folderHeld(id, dir string) string {
	if m := f.inFolder(dir); m != nil {
		return f.workerLabel(m) + " still works there"
	}
	for _, m := range f.members {
		if f.busy[m.Copy] == id || f.ending[m.Copy] == id {
			return f.workerLabel(m) + "'s stage is still ending"
		}
		if m.sess().Work == taskWork(id) {
			if !m.startMu.TryLock() {
				return f.workerLabel(m) + " is starting there"
			}
			m.startMu.Unlock()
		}
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return "it is not a folder"
	}
	if !exists(filepath.Join(dir, ".git")) {
		return "" // nothing of git's: what a crash or a late test hub left
	}
	if !f.git || !worktree.IsTask(f.Project, dir) {
		return "it holds a git repository that is not this project's"
	}
	if worktree.Merging(dir) {
		return "a merge is half done in it"
	}
	return ""
}

// --- the plan ---

type tidyPlan struct {
	remove []removal
	keep   []TidyEntry
	ask    []CardBranch // unmerged branches the owner is due to be asked about
}

func (p *tidyPlan) stay(group, what, task, why string, size int64) {
	p.keep = append(p.keep, TidyEntry{Group: group, What: filepath.ToSlash(what), Task: task, Why: why, Size: size})
}

func (p *tidyPlan) drop(group, what, task, why string, size int64, keep func() string, do func() error) {
	p.remove = append(p.remove, removal{TidyEntry{Group: group, What: filepath.ToSlash(what), Task: task, Why: why, Size: size}, keep, do})
}

// planTidy works out what a sweep removes and keeps now; only names one
// task whose work alone is looked at. It changes nothing. Called without
// f.mu held. After an error nothing may be removed.
func (f *Factory) planTidy(only string) (*tidyPlan, error) {
	p := &tidyPlan{}
	a, err := f.setAside()
	if err != nil {
		return nil, err
	}
	all, loose, err := f.owns(only)
	if err != nil {
		return nil, err
	}
	shared := false
	if f.git {
		if shared, err = worktree.OtherTeams(f.Project, f.dir); err != nil {
			return nil, err
		}
	}
	var ids []string
	for id := range all {
		if only == "" || id == only {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(cmp.Compare(idNum(a), idNum(b)), cmp.Compare(a, b))
	})
	keptSize, keptN := int64(0), 0
	archived := func(id string) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.archivedOnly(id, a)
	}
	for _, id := range ids {
		o := all[id]
		f.mu.Lock()
		if f.items[id] == nil && a.archived[id] && !a.damaged[id] && o.settled() {
			f.mu.Unlock()
			continue // its file is not read for nothing
		}
		s := f.stands(id, a)
		f.mu.Unlock()
		// Worktree before branch: git keeps a branch that is checked out.
		goes := f.planFolder(p, id, o, s, a)
		f.planBranches(p, id, o, s, a, shared, goes)
		f.planTurns(p, id, o, s)
		// The rows of an archived task, and of one that this sweep moves
		// there: its sessions go, the rest stays with its record.
		if s.known && only == "" && (f.planArchive(p, id, s.words, a) || archived(id)) {
			f.planSessions(p, id, o, s.words, func() string {
				if !f.archivedOnly(id, a) {
					return id + " is not in the archive"
				}
				return ""
			})
			continue
		}
		if s.known {
			for _, x := range o.Sessions {
				keptSize += sizeOf(filepath.Join(f.dir, x))
				keptN++
			}
			continue
		}
		f.planOrphan(p, id, o, s, a)
	}
	f.planGoCache(p) // also when one task ends: its folder's compiles are of no use to another
	if only != "" {
		return p, nil
	}
	if keptN > 0 {
		p.stay("sessions", fmt.Sprintf("%d session %s", keptN, plural2(keptN, "file", "files")), "", "each belongs to a task whose record is kept", keptSize)
	}
	planOtherBranches(p, loose)
	if err := f.planOtherFolders(p); err != nil {
		return nil, err
	}
	for _, step := range []func(*tidyPlan) error{f.planTmp, f.planMail, f.planRuns, f.planLogs, f.planBackups,
		func(p *tidyPlan) error { return f.planUploads(p, all) }} {
		if err := step(p); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// planFolder is I6, I7 and I9: the worktree of a task that has ended, git's
// record of one that is gone, and the test hub's files in it. It says whether
// the folder goes.
func (f *Factory) planFolder(p *tidyPlan, id string, o *Owned, s standing, a aside) bool {
	if o.GitRecord != "" && s.open == "" {
		rec := o.GitRecord
		p.drop("folders", "git's record of tasks/"+id, id, "its folder is gone", 0,
			func() string { return f.stands(id, a).open },
			func() error { return worktree.Forget(f.Project, []string{rec}) })
	}
	if o.Folder == "" {
		return false
	}
	dir := filepath.Join(f.dir, o.Folder)
	held := func() string {
		if why := f.stands(id, a).open; why != "" {
			return why
		}
		return f.folderHeld(id, dir)
	}
	f.mu.Lock()
	why := held()
	f.mu.Unlock()
	if why != "" {
		p.stay("folders", o.Folder, id, why, sizeOf(dir))
		return false
	}
	p.drop("folders", o.Folder, id, s.words, sizeOf(dir), held, func() error { return f.removeFolder(id) })
	return true
}

// planBranches is I8. A merged branch of a task in Done, or of no task, goes
// with `git branch -d`. Every other one stays; one still unmerged a while
// after its task ended is asked about on a card. With another team in the
// repository, a branch is this team's only when a task of its own names it.
func (f *Factory) planBranches(p *tidyPlan, id string, o *Owned, s standing, a aside, shared, goes bool) {
	now := tidyClock()
	for _, b := range o.Branches {
		f.mu.Lock()
		it := f.find(id)
		mine := it != nil && it.Branch == b.Name
		kept := it != nil && keptOnly(it) && (it.Ended == EndKept || !b.Merged)
		title, base := "", ""
		if it != nil {
			title = it.Title
			if it.Run != nil {
				base = it.Run.Base
			}
		}
		failed := f.tidyFailed[b.Name]
		until := time.Time{}
		if f.st.Tidy != nil {
			until, _ = time.Parse(time.RFC3339, f.st.Tidy.Kept[b.Name])
		}
		f.mu.Unlock()
		stay := func(why string) { p.stay("branches", b.Name, id, why, 0) }
		switch {
		case shared && !mine:
			stay("another team works in this repository too, and it may be that team's")
			continue
		case s.open != "":
			stay(s.open)
			continue
		case kept:
			stay("its task is not for merging, so it is kept")
			continue
		case it != nil && it.Ended == endOnGoal && !b.Merged:
			stay("its work is on the branch of its goal " + it.PartOf)
			continue
		case b.Out != "" && !(goes && worktree.Inside(filepath.Join(f.dir, "tasks", id), b.Out)):
			stay("it is checked out in " + b.Out)
			continue
		case b.Merged && !s.stopped && goes && f.unsaved(o.Folder):
			stay("what is not committed in its folder is committed on it first")
			continue
		case b.Merged && !s.stopped:
			name, tip := b.Name, b.Tip
			why := s.words
			if !strings.Contains(why, " was merged ") {
				why += ", and your checkout holds every commit on it"
			}
			p.drop("branches", name, id, why, 0,
				func() string {
					if why := f.stands(id, a).open; why != "" {
						return why
					}
					if goes && exists(filepath.Join(f.dir, "tasks", id)) {
						return "its folder is still there"
					}
					if now, err := worktree.Head(f.Project, "refs/heads/"+name); err != nil || now != tip {
						return "it has changed since"
					}
					return ""
				},
				func() error { return worktree.DeleteMerged(f.Project, name) })
			if failed == "" {
				continue // git refused before: the owner is asked in time
			}
		}
		// Not for a sweep to delete: the owner is asked once it is old.
		why := "it is not merged into your checkout"
		if s.stopped {
			why = "its task is stopped and may go on"
		}
		if b.Merged && !s.stopped {
			stay = func(string) {} // it is among those to remove, with what git said
		}
		from := s.since
		if from.IsZero() {
			from = b.At // no task, or one with no time: its last commit
		}
		due := from.Add(branchAge)
		if until.After(due) {
			due = until
		}
		if now.Before(due) {
			when := "you are asked about it on "
			if until.Equal(due) {
				when = "you chose to keep it; you are asked again on "
			}
			stay(why + "; " + when + day(due))
			continue
		}
		stay(why + "; it goes only by your Yes on the branches card")
		p.ask = append(p.ask, CardBranch{Name: b.Name, Tip: b.Tip, Task: id, Title: title, Base: base, At: b.At.UTC().Format(time.RFC3339), Ended: s.words,
			Commits: worktree.Commits(f.Project, b.Name, base)})
	}
}

// unsaved says whether a worktree holds changes that are on no commit.
func (f *Factory) unsaved(folder string) bool {
	dir := filepath.Join(f.dir, folder)
	if !exists(filepath.Join(dir, ".git")) {
		return false
	}
	files, err := worktree.Uncommitted(dir)
	return err != nil || len(files) > 0
}

// planTurns is I13: the Lead's turns that nothing will answer. The Lead's
// queue drops them itself when it moves; this is for one left waiting.
func (f *Factory) planTurns(p *tidyPlan, id string, o *Owned, s standing) {
	if s.open != "" {
		return
	}
	turn := func(tid string) *leadTurn {
		for _, t := range f.st.LeadQueue {
			if t.ID == tid && !t.Running && !t.Owner && f.leadWait[tid] == nil && f.orphan(t) {
				return t
			}
		}
		return nil
	}
	for _, tid := range o.Turns {
		f.mu.Lock()
		t := turn(tid)
		f.mu.Unlock()
		if t == nil {
			continue
		}
		p.drop("files", "the Lead's waiting turn "+tid, id, s.words, 0,
			func() string {
				if turn(tid) == nil {
					return "it is needed"
				}
				return ""
			},
			func() error { f.removeTurn(tid); f.leadChanged(id); f.kickLead(); return nil })
	}
}

// planOrphan is I5 and I10 to I12 for an id with no task at all: its
// hand-overs, Pi sessions and their entries in state.json. The file of a
// session goes before its entry. (A task that has ended keeps the hand-overs
// with its record, and the sessions until it is archived.)
func (f *Factory) planOrphan(p *tidyPlan, id string, o *Owned, s standing, a aside) {
	keep := func() string {
		if f.stands(id, a).known {
			return "there is a task " + id
		}
		return ""
	}
	if o.Conversation != "" {
		path := filepath.Join(f.dir, o.Conversation)
		p.drop("files", o.Conversation, id, s.words, sizeOf(path), keep, func() error { return os.RemoveAll(path) })
	}
	f.planSessions(p, id, o, s.words, keep)
}

// planSessions is I10 to I12: the Pi sessions of an id and their entries in
// state.json, unless keep says why not. What a session cost is written down
// before its file goes (usage/removed.go), so no figure changes.
func (f *Factory) planSessions(p *tidyPlan, id string, o *Owned, words string, keep func() string) {
	user := func(session string) string {
		for _, m := range f.members {
			if k := m.sessKey(); k == session || f.st.Sessions[k] != nil && f.st.Sessions[k].ID == session {
				return f.workerLabel(m) + " is on it"
			}
		}
		return ""
	}
	drop := func(what, session, why string, size int64, do func() error) {
		f.mu.Lock()
		on := user(session)
		f.mu.Unlock()
		if on != "" {
			p.stay("sessions", what, id, on, size)
			return
		}
		p.drop("sessions", what, id, why, size, func() string {
			if on := user(session); on != "" {
				return on
			}
			return keep()
		}, do)
	}
	for _, x := range o.Sessions {
		path := filepath.Join(f.dir, x)
		drop(x, sessionIn(filepath.Base(x)), words, sizeOf(path), func() error {
			if err := usage.Keep(path, filepath.Join(f.dir, usageArchive)); err != nil {
				return err
			}
			return remove(path)
		})
	}
	for _, key := range o.Entries {
		drop("state.json: the session "+key, key, words, 0, func() error { delete(f.st.Sessions, key); return nil })
	}
	for _, c := range o.Costs {
		drop("state.json: the cost of "+c[1], c[1], words+"; it is counted in the member's cost", 0, func() error {
			if ms := f.st.Members[c[0]]; ms != nil {
				delete(ms.SessionCost, c[1])
			}
			return nil
		})
	}
}

// planOtherBranches lists the branches under rig-roll/ that no task's id is
// in: saved-<time>, which holds changes rig-roll found left over, and any a
// person made. They are not for a sweep to judge.
func planOtherBranches(p *tidyPlan, loose []worktree.Branch) {
	for _, b := range loose {
		why := "it is not named after a task"
		if strings.HasPrefix(b.Name, "rig-roll/saved-") {
			why = "it holds changes that were left on no branch; delete it yourself once you have looked"
		}
		p.stay("branches", b.Name, "", why, 0)
	}
}

// planOtherFolders lists what in tasks/ is not named after a task.
func (f *Factory) planOtherFolders(p *tidyPlan) error {
	entries, err := f.readDir("tasks")
	for _, e := range entries {
		if (!e.IsDir() || !itemIDRE.MatchString(e.Name())) && e.Name() != ".DS_Store" {
			path := filepath.Join("tasks", e.Name())
			p.stay("folders", path, "", "it is not named after a task", sizeOf(filepath.Join(f.dir, path)))
		}
	}
	return err
}

// planTmp is I4: files of a write that a crash cut short.
func (f *Factory) planTmp(p *tidyPlan) error {
	return f.eachTmp(tmpAge, func(path string, size int64) {
		p.drop("files", f.rel(path), "", "a write that was cut short left it", size, nothing, func() error { return remove(path) })
	})
}

func nothing() string { return "" }

// goTmp is the temp folder, where a go command keeps its work folder
// (go-build*) while it runs.
var goTmp = os.TempDir

// goCache is the folder of Go's build cache when the project is a Go one, or
// "". A variable, so that no test sweeps the real one.
var goCache = func(project string) string {
	if !exists(filepath.Join(project, "go.mod")) {
		return ""
	}
	cmd := exec.Command("go", "env", "GOCACHE")
	cmd.Dir = project
	out, _ := cmd.Output()
	if dir := strings.TrimSpace(string(out)); filepath.IsAbs(dir) {
		return dir
	}
	return "" // no go, or the cache is off
}

// planGoCache: the files of Go's build cache that no build has used for
// goCacheAge. Go compiles a package once for each folder it lies in, so a
// team with a worktree per task fills tens of gigabytes a day, and Go itself
// removes a file only after five days. The cache is the whole machine's:
// another Go project's first build after a pause is a slow one. What cannot
// be read stays, and holds nothing else up.
//
// With it go the work folders in the temp folder that are as old: go removes
// its own when it ends, but cannot when it is killed, as Pi does to a
// member's command when its turn is stopped.
func (f *Factory) planGoCache(p *tidyPlan) {
	dir := goCache(f.Project)
	if dir == "" {
		return
	}
	if n, size, _ := goCacheOld(dir, false); n > 0 {
		why := fmt.Sprintf("%d %s of Go's build cache that no build has used for %d hours", n, plural2(n, "file", "files"), int(goCacheAge.Hours()))
		p.drop("files", dir, "", why, size, nothing, func() error {
			_, _, err := goCacheOld(dir, true)
			return err
		})
	}
	cutoff := tidyClock().Add(-goCacheAge)
	entries, _ := os.ReadDir(goTmp())
	for _, e := range entries {
		path := filepath.Join(goTmp(), e.Name())
		fi, err := e.Info()
		if err != nil || !e.IsDir() || !strings.HasPrefix(e.Name(), "go-build") || !fi.ModTime().Before(cutoff) || goTmpUsed(path) != "" {
			continue
		}
		p.drop("files", path, "", "a go command that was killed left its work folder", sizeOf(path), func() string { return goTmpUsed(path) }, func() error { return os.RemoveAll(path) })
	}
}

// goTmpUsed says why a work folder of go's stays: a program started from it
// still runs (a test, or what go run built), or that cannot be seen.
func goTmpUsed(path string) string {
	err := exec.Command("pgrep", "-f", path).Run()
	var exit *exec.ExitError
	if err == nil {
		return "a program started from it runs"
	}
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "" // pgrep found none
	}
	return "rig-roll cannot see whether a program started from it runs"
}

// goCacheOld counts the files in Go's build cache that are due to go, and
// removes them when rm is set. As Go's own trim does, it looks only at the
// entries (...-a and ...-d) in the cache's 256 folders. An entry that is a
// folder holds a program that may be running, so it is left to Go.
func goCacheOld(dir string, rm bool) (n int, size int64, err error) {
	cutoff := tidyClock().Add(-goCacheAge)
	subs, _ := os.ReadDir(dir)
	for _, sub := range subs {
		if !sub.IsDir() || len(sub.Name()) != 2 {
			continue
		}
		entries, _ := os.ReadDir(filepath.Join(dir, sub.Name()))
		for _, e := range entries {
			name := e.Name()
			if !e.Type().IsRegular() || !strings.HasSuffix(name, "-a") && !strings.HasSuffix(name, "-d") {
				continue
			}
			fi, ferr := e.Info()
			if ferr != nil || !fi.ModTime().Before(cutoff) {
				continue
			}
			if rm {
				if rerr := os.Remove(filepath.Join(dir, sub.Name(), name)); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
					err = rerr
					continue
				}
			}
			n++
			size += fi.Size()
		}
	}
	return n, size, err
}

// eachTmp calls fn for each temporary file of a save older than age. The
// worktrees and the Lead's scratch folder are not rig-roll's own files.
func (f *Factory) eachTmp(age time.Duration, fn func(path string, size int64)) error {
	now := tidyClock()
	skip := map[string]bool{}
	for _, n := range workFolders {
		skip[filepath.Join(f.dir, n)] = true
	}
	return filepath.WalkDir(f.dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // gone meanwhile
		}
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skip[path] || d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !tmpFileRE.MatchString(d.Name()) {
			return nil
		}
		if fi, err := d.Info(); err == nil && now.Sub(fi.ModTime()) >= age {
			fn(path, fi.Size())
		}
		return nil
	})
}

// planMail is I14: pictures of a turn of the Lead's that is gone.
func (f *Factory) planMail(p *tidyPlan) error {
	entries, err := f.readDir("lead-mail")
	for _, e := range entries {
		m := mailFileRE.FindStringSubmatch(e.Name())
		if m == nil || e.IsDir() {
			continue
		}
		needed := func() string {
			for _, t := range f.st.LeadQueue {
				if t.ID == m[1] {
					return "the Lead's turn " + m[1] + " waits"
				}
			}
			return ""
		}
		f.mu.Lock()
		why := needed()
		f.mu.Unlock()
		path := filepath.Join(f.dir, "lead-mail", e.Name())
		if why != "" {
			p.stay("files", f.rel(path), "", why, sizeOf(path))
			continue
		}
		p.drop("files", f.rel(path), "", "the Lead's turn "+m[1]+" is over", sizeOf(path), needed, func() error { return remove(path) })
	}
	return err
}

// planRuns is I20: the prompt file of a copy whose Pi does not run. It is
// written again at each start.
func (f *Factory) planRuns(p *tidyPlan) error {
	entries, err := f.readDir("run")
	for _, e := range entries {
		copy, ok := strings.CutSuffix(e.Name(), ".prompt.md")
		if !ok || e.IsDir() {
			continue
		}
		var held *Member // whose start is kept waiting while its file goes
		needed := func() string {
			ms := append([]*Member(nil), f.members...)
			for _, r := range f.roles {
				if r.parked != nil {
					ms = append(ms, r.parked)
				}
			}
			for _, m := range ms {
				if m.Copy != copy {
					continue
				}
				if !m.startMu.TryLock() {
					return f.workerLabel(m) + " is starting"
				}
				if m.running() != nil {
					m.startMu.Unlock()
					return f.workerLabel(m) + " runs"
				}
				held = m
			}
			return ""
		}
		letGo := func() {
			if held != nil {
				held.startMu.Unlock()
				held = nil
			}
		}
		f.mu.Lock()
		why := needed()
		letGo()
		f.mu.Unlock()
		if why != "" {
			continue // one per running copy: not worth a line
		}
		path := filepath.Join(f.dir, "run", e.Name())
		p.drop("files", f.rel(path), "", copy+" does not run; its next start writes it again", sizeOf(path), needed,
			func() error { defer letGo(); return remove(path) })
	}
	return err
}

// planLogs is I19: a copy's raw output and stderr, 7 days after the day of
// the file ended, or, for a month file from before, 7 days after its last
// write. The page's own events and the moves are kept.
func (f *Factory) planLogs(p *tidyPlan) error {
	err := f.planRawLogs(p, f.rel(agentLogs(f.dir)))
	seats, rerr := f.readDir("retired") // a removed seat's logs go like all others
	err = errors.Join(err, rerr)
	for _, s := range seats {
		if s.IsDir() {
			err = errors.Join(err, f.planRawLogs(p, filepath.Join("retired", s.Name(), "agents")))
		}
	}
	return err
}

// rawOutput says whether a file of a seat's logs is Pi's raw output or
// stderr, which is kept for rawLogDays: not the chat's events.
func rawOutput(name string) bool {
	return rawLogRE.MatchString(name) && !strings.Contains(name, ".events-")
}

// planRawLogs is planLogs for one folder, rel of .rig-roll.
func (f *Factory) planRawLogs(p *tidyPlan, rel string) error {
	entries, err := f.readDir(rel)
	now, n, size := tidyClock().UTC(), 0, int64(0)
	for _, e := range entries {
		if e.IsDir() || !rawOutput(e.Name()) {
			continue
		}
		m := rawLogRE.FindStringSubmatch(e.Name())
		var end time.Time // when the last of it was written
		if m[2] != "" {
			day, err := time.Parse(dayLayout, m[1]+m[2])
			if err != nil {
				continue
			}
			end = day.AddDate(0, 0, 1)
		} else {
			fi, err := e.Info()
			if err != nil {
				continue
			}
			end = fi.ModTime()
		}
		path := filepath.Join(f.dir, rel, e.Name())
		if now.Before(end.AddDate(0, 0, rawLogDays)) {
			n++
			size += sizeOf(path)
			continue
		}
		p.drop("files", f.rel(path), "", fmt.Sprintf("raw output older than %d days", rawLogDays), sizeOf(path), nothing, func() error { return remove(path) })
	}
	if n > 0 {
		p.stay("files", fmt.Sprintf("%d raw %s in %s", n, plural2(n, "log", "logs"), filepath.ToSlash(rel)), "", fmt.Sprintf("raw output is kept for %d days", rawLogDays), size)
	}
	return err
}

// planBackups removes the backups made before an upgrade, and the copies of
// the notes made before a retro's clean-up (cleanup.go), once they are old:
// never the newest of each kind, and none while an upgrade is not finished.
func (f *Factory) planBackups(p *tidyPlan) error {
	entries, err := f.readDir("backups")
	type backup struct {
		name, kind string
		at         time.Time
	}
	var all []backup
	for _, e := range entries {
		if m := backupRE.FindStringSubmatch(e.Name()); m != nil && e.IsDir() {
			if at, err := time.Parse("20060102T150405Z", m[2]); err == nil {
				kind, _, _ := strings.Cut(m[1], "-")
				all = append(all, backup{e.Name(), kind, at})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b backup) int { return b.at.Compare(a.at) })
	upgrading := func() string {
		if exists(upgradeMark(f.dir)) {
			return "an upgrade is not finished"
		}
		return ""
	}
	newest := map[string]string{"format": "it is the newest backup", "notes": "it is the newest copy of the notes", "prompts": "it is the newest copy of the prompts"}
	for _, b := range all {
		path := filepath.Join(f.dir, "backups", b.name)
		why := upgrading()
		if first := newest[b.kind]; first != "" {
			why = first
			delete(newest, b.kind)
		} else if why == "" && tidyClock().Sub(b.at) < backupAge {
			why = "it goes on " + day(b.at.Add(backupAge))
		}
		if why != "" {
			p.stay("files", f.rel(path), "", why, sizeOf(path))
			continue
		}
		p.drop("files", f.rel(path), "", "a backup from "+day(b.at)+", and there is a newer one", sizeOf(path), upgrading, func() error { return os.RemoveAll(path) })
	}
	return err
}

// planUploads is I17: a picture that nothing in .rig-roll names and that is
// older than a month.
func (f *Factory) planUploads(p *tidyPlan, all map[string]*Owned) error {
	entries, err := f.readDir("uploads")
	if err != nil {
		return err
	}
	old := map[string]bool{}
	n, size := 0, int64(0)
	for _, e := range entries {
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() || tmpFileRE.MatchString(e.Name()) {
			continue
		}
		n++
		size += fi.Size()
		if uploadRE.MatchString(e.Name()) && tidyClock().Sub(fi.ModTime()) >= uploadAge {
			old[e.Name()] = true
		}
	}
	for _, o := range all {
		for _, x := range o.Uploads {
			delete(old, filepath.Base(x))
		}
	}
	if err := f.dropNamed(old); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(old)) {
		path := filepath.Join(f.dir, "uploads", name)
		s := sizeOf(path)
		n, size = n-1, size-s
		p.drop("files", f.rel(path), "", "nothing names it, and it is older than "+daysWords(uploadAge), s, func() string { return f.namedNow(name) }, func() error { return remove(path) })
	}
	if n > 0 {
		p.stay("files", fmt.Sprintf("%d %s in uploads", n, plural2(n, "file", "files")), "", "a message names them, or they are newer than "+daysWords(uploadAge), size)
	}
	return nil
}

// dropNamed takes out of names each one that a file in .rig-roll names.
// Everything rig-roll writes is read, but for the folders that only hold
// copies of it or are not text of the team's.
func (f *Factory) dropNamed(names map[string]bool) error {
	if len(names) == 0 {
		return nil
	}
	skip := map[string]bool{}
	for _, n := range append([]string{"uploads", "sessions", "backups", "run"}, workFolders...) {
		skip[filepath.Join(f.dir, n)] = true
	}
	return filepath.WalkDir(f.dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skip[path] {
				return fs.SkipDir
			}
			return nil
		}
		if len(names) == 0 || f.isClosed() {
			return fs.SkipAll
		}
		if !d.Type().IsRegular() || rawLogRE.MatchString(d.Name()) && !strings.Contains(d.Name(), ".events-") && filepath.Dir(path) == agentLogs(f.dir) ||
			strings.HasPrefix(d.Name(), "tidy-") {
			return nil
		}
		b, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err // it may name one: nothing is removed
		}
		for name := range names {
			if bytes.Contains(b, []byte(name)) {
				delete(names, name)
			}
		}
		return nil
	})
}

// namedNow says why an upload stays after all: a task or a turn of the Lead's
// names it since the plan was made. Call with f.mu held.
func (f *Factory) namedNow(name string) string {
	has := func(v any) bool {
		b, err := json.Marshal(v)
		return err != nil || bytes.Contains(b, []byte(name))
	}
	if has(f.st.LeadQueue) {
		return "a turn of the Lead's names it"
	}
	for id, it := range f.items {
		if has(it) {
			return id + " names it"
		}
	}
	return ""
}

func (f *Factory) rel(path string) string {
	if r, err := filepath.Rel(f.dir, path); err == nil {
		return r
	}
	return path
}

// remove deletes one file; one that is gone already is fine.
func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// sizeOf is the bytes of a file, or of all files in a folder.
func sizeOf(path string) int64 {
	var n int64
	filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
			n += fi.Size()
		}
		return nil
	})
	return n
}

// --- the sweep ---

// TidyPlan is what the next sweep removes and keeps, for Settings.
func (f *Factory) TidyPlan() (TidyPlan, error) {
	out := TidyPlan{Remove: []TidyEntry{}, Keep: []TidyEntry{}}
	p, err := f.planTidy("")
	if err != nil {
		return out, tidyError(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range p.remove {
		e := r.TidyEntry
		e.Failed = f.tidyFailed[e.What]
		out.Remove = append(out.Remove, e)
		out.Size += e.Size
	}
	out.Keep = append(out.Keep, p.keep...)
	if f.st.Tidy != nil {
		out.Last = f.st.Tidy.Last
	}
	if it, d := f.openCard("branches"); d != nil {
		out.Card, out.CardItem = d.ID, it.ID
	}
	return out, nil
}

func tidyError(err error) error {
	return fmt.Errorf("The tidy-up could not read everything it needs, so nothing is removed: %w", err)
}

// TidyNow sweeps at once and returns the lines it wrote to the tidy log.
func (f *Factory) TidyNow() ([]TidyLine, error) {
	f.mu.Lock()
	if f.isClosed() {
		f.mu.Unlock()
		return nil, errors.New("This team is stopping, so nothing is tidied now.")
	}
	f.sweepBegins()
	f.mu.Unlock()
	return f.sweep("")
}

// sweepBegins notes the time of a whole sweep. Call with f.mu held.
func (f *Factory) sweepBegins() {
	if f.st.Tidy == nil {
		f.st.Tidy = &tidyState{}
	}
	f.st.Tidy.Last = tidyClock().UTC().Format(time.RFC3339)
}

// tidyDaily starts a whole sweep when the last one is a day old, or at once
// (the team has just opened). Call with f.mu held.
func (f *Factory) tidyDaily(atOnce bool) {
	if f.tidyQuiet {
		return
	}
	if !atOnce && f.st.Tidy != nil {
		if last, err := time.Parse(time.RFC3339, f.st.Tidy.Last); err == nil && tidyClock().Sub(last) < tidyEvery {
			return
		}
	}
	f.sweepBegins()
	f.job(func() { f.sweep("") })
}

// tidyTask starts the sweep of one task that has ended. Call with f.mu held.
func (f *Factory) tidyTask(id string) {
	it := f.items[id]
	if f.tidyQuiet || !isTask(it) || it.Lane != LaneDone && it.Lane != LaneStopped || f.isActive(id) {
		return
	}
	f.job(func() { f.sweep(id) })
}

// turnEnded sweeps the task whose folder a copy has just ended its turn in,
// when that task is over: the folder was kept for that turn. Called without
// f.mu held.
func (f *Factory) turnEnded(m *Member) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m.mu.Lock()
	dir := m.dir
	m.mu.Unlock()
	if filepath.Dir(dir) == filepath.Join(f.dir, "tasks") {
		f.tidyTask(filepath.Base(dir))
	}
}

// sweep makes one plan and carries it out, for the whole team or for the
// work of one task. One sweep runs at a time.
func (f *Factory) sweep(only string) ([]TidyLine, error) {
	f.tidyMu.Lock()
	defer f.tidyMu.Unlock()
	lines := []TidyLine{}
	p, err := f.planTidy(only)
	if err != nil {
		err = tidyError(err)
		f.mu.Lock()
		if !f.isClosed() {
			f.log.add(Event{Kind: "error", Text: err.Error()})
		}
		f.mu.Unlock()
		return lines, err
	}
	moved := false
	for _, r := range p.remove {
		f.mu.Lock()
		if f.isClosed() || tidyCut != nil && tidyCut() {
			f.mu.Unlock()
			return lines, nil // the next sweep goes on
		}
		if r.keep() == "" {
			lines = append(lines, f.tidied(r.TidyEntry, r.do()))
			moved = moved || r.Group == GroupArchive
		}
		f.mu.Unlock()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.isClosed() {
		return lines, nil
	}
	if moved {
		f.emit(Event{Kind: "item"}) // an open page reads its lists again
	}
	if only == "" {
		f.askBranches(p.ask)
	}
	if only == "" || len(lines) > 0 {
		f.saveState()
	}
	return lines, nil
}

// tidied notes what came of a removal: a line in the tidy log, and what a
// failed one said, for Settings. Call with f.mu held.
func (f *Factory) tidied(e TidyEntry, err error) TidyLine {
	l := TidyLine{At: now(), Group: e.Group, What: e.What, Task: e.Task, Why: e.Why, Size: e.Size, Result: "removed"}
	if err != nil {
		l.Result, l.Failed = "failed: "+oneLine(err.Error()), true
		f.tidyFailed[e.What] = oneLine(err.Error())
	} else {
		if e.Group == GroupArchive {
			l.Result = "moved"
		}
		delete(f.tidyFailed, e.What)
		if f.st.Tidy != nil {
			delete(f.st.Tidy.Kept, e.What)
		}
	}
	if f.shut || f.dir == "" {
		return l
	}
	if err := store.Append(filepath.Join(f.dir, "logs", "tidy-"+monthOf(l.At)+".jsonl"), l); err != nil {
		f.log.add(Event{Kind: "error", Text: "The tidy log could not be written: " + err.Error()})
	}
	return l
}

// tidyAtOpen does what is safe only before anything runs: every temporary
// file goes, however new, and the shared folder comes off a task's branch
// (I23), which git would otherwise never let go. Call before the factory
// runs, after the items are loaded.
func (f *Factory) tidyAtOpen() {
	f.eachTmp(-time.Hour, func(path string, size int64) {
		f.tidied(TidyEntry{Group: "files", What: filepath.ToSlash(f.rel(path)), Why: "a write that was cut short left it", Size: size}, remove(path))
	})
	if !f.git {
		return
	}
	branch, err := worktree.Current(f.work)
	if err != nil || !strings.HasPrefix(branch, "rig-roll/") {
		return
	}
	for _, it := range f.items {
		if isTask(it) && it.Branch == branch && it.Work == "" && it.State != "done" && it.Lane != LaneDone && it.Lane != LaneStopped {
			return // an open task from before tasks had their own folder works there
		}
	}
	head, err := worktree.Head(f.Project, "HEAD")
	if err == nil {
		err = worktree.Detach(f.work, head, "rig-roll: save changes left in the shared folder")
	}
	f.tidied(TidyEntry{Group: "folders", What: "the shared folder work/ on the branch " + branch, Why: "it holds no task's branch, so that the branch can go"}, err)
}

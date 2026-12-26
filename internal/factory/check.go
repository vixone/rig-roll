package factory

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// CheckTimeout is how long the factory's check command may run.
var CheckTimeout = 15 * time.Minute

// checkKeep is how much of the check's output is kept.
const checkKeep = 64 << 10

// CheckResult is one run of the factory's check command on a branch.
type CheckResult struct {
	Command string  `json:"command"`
	Commit  string  `json:"commit"`
	OK      bool    `json:"ok"`
	Code    int     `json:"code"`
	Seconds float64 `json:"seconds"`
	Output  string  `json:"output"` // the end of it
	At      string  `json:"at"`
	Error   string  `json:"error,omitempty"` // it could not be run at all
	// Together names the tasks of a shared check, in the order they merge
	// (together.go). The check then ran on Commit, the base with all of
	// their branches merged in; Head is the commit of this task's branch it
	// counts for, and BaseTree the tree the base must have when this task
	// merges for real.
	Together []string `json:"together,omitempty"`
	Head     string   `json:"head,omitempty"`
	BaseTree string   `json:"baseTree,omitempty"`
	// Note says that the first run failed and the second passed
	// (flaky.go); Own are the tests among the failed that the work itself
	// adds or changes, which make the check count as failed all the same.
	Note string   `json:"note,omitempty"`
	Own  []string `json:"own,omitempty"`
	// Stands is the later head such a failed result holds at too, one
	// rig-roll made by merging the base in (flaky.go).
	Stands string `json:"stands,omitempty"`
}

// FirstEnv marks a test run as a check's. firstEnv in
// internal/pirun/pitest/shards.go is the same name.
const FirstEnv = "RIGROLL_TEST_FIRST"

// convDir is the folder of a conversation's files: hand-overs, the diff and
// the check's output.
func (f *Factory) convDir(id string) string { return filepath.Join(f.dir, "conversations", id) }

// runCheck runs the check command on a commit, in rig-roll's own check
// worktree, and writes its output to the conversation's folder. It is
// called without f.mu held. When the factory closes meanwhile (a restart)
// the check is stopped, with whatever it started, and runCheck returns nil:
// the check did not end, so no result is kept and it runs again after the
// restart. merge says the check is for a merge card: it goes before the
// checks for reviews that wait for the check worktree too.
func (f *Factory) runCheck(conv, command, commit string, merge bool, c ...*reviewCheck) *CheckResult {
	return f.runCheckOn([]string{conv}, command, merge, func(dir string) (string, []string, error) {
		if err := worktree.CheckOut(f.Project, dir, commit); err != nil {
			return commit, nil, fmt.Errorf("rig-roll could not check out the branch for the check: %w", err)
		}
		return commit, []string{conv}, nil
	}, c...)
}

// runCheckOn takes the check worktree, lets prepare make it ready (it
// returns the commit made ready and the conversations whose folders get the
// output), and runs the check command there, a second time when it fails
// (flaky.go). ids are the tasks it is
// for, the first the one whose move by hand stops the check. c is the
// review's check, which can be dropped while it waits. Called without f.mu
// held; nil when a restart or a move stopped it, or it was dropped.
func (f *Factory) runCheckOn(ids []string, command string, merge bool, prepare func(dir string) (string, []string, error), c ...*reviewCheck) *CheckResult {
	r := &CheckResult{Command: command, At: now()}
	dir := filepath.Join(f.dir, "check")
	conv := ids[0]
	mark := f.markCheck(ids) // the page says so (atwork.go)
	defer f.dropCheck(mark, nil)
	if !f.lockCheck(conv, merge, c...) {
		return nil
	}
	defer f.checkMu.Unlock()
	defer f.checks.Add(-1)
	start := time.Now()
	f.startCheck(mark)
	commit, convs, err := prepare(dir)
	r.Commit = commit
	if err != nil {
		r.Error = err.Error()
		r.Code = -1
		return r
	}
	f.joinCheck(mark, convs) // pieces that came to wait meanwhile
	f.dropCheck(mark, convs) // a shared check may leave some out
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// A move by hand stops the task's check (lanes.go, rule e).
	var cut atomic.Bool
	f.mu.Lock()
	f.checkStop[conv] = func() { cut.Store(true); cancel() }
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		delete(f.checkStop, conv)
		f.mu.Unlock()
	}()
	go func() {
		select {
		case <-f.closed:
			cancel()
		case <-ctx.Done():
		}
	}()
	stopped := func() bool { return f.isClosed() || cut.Load() }
	run := runCommand(ctx, dir, command)
	var first *commandRun
	// The second run is of the same commit, with what the first one left
	// gone. When that cannot be done, the first result stands.
	if !stopped() && run.exited && worktree.CheckOut(f.Project, dir, commit) == nil {
		failed := run
		first, run = &failed, runCommand(ctx, dir, command)
	}
	if stopped() {
		return nil // stopped: it runs again
	}
	r.Seconds = time.Since(start).Round(100 * time.Millisecond).Seconds()
	r.OK, r.Code, r.Error, r.Output = run.ok, run.code, run.err, run.out
	if first != nil && run.ok {
		f.secondPassed(r, conv, convs, *first)
	}
	status := "passed"
	if !r.OK {
		status = fmt.Sprintf("FAILED (exit %d)", r.Code)
	}
	together := ""
	if len(convs) > 1 {
		together = "# checked together: " + strings.Join(convs, ", ") + "\n"
	}
	for _, c := range convs {
		path := filepath.Join(f.convDir(c), "check.txt")
		if err := store.WriteFile(path, []byte(fmt.Sprintf("$ %s\n# on %s, %s, %.1fs\n%s%s\n%s", command, commit, status, r.Seconds, together, cmp.Or(r.Error, r.Note), r.Output))); err != nil {
			f.mu.Lock()
			if it := f.items[c]; it != nil {
				f.notWritten(it, path, err)
				f.saveItem(it)
			}
			f.mu.Unlock()
		}
	}
	if len(r.Output) > 4000 {
		r.Output = "…" + strings.ToValidUTF8(r.Output[len(r.Output)-4000:], "")
	}
	return r
}

// ChecksRunning is how many checks run now.
func (f *Factory) ChecksRunning() int { return int(f.checks.Load()) }

// tailBuffer keeps the end of what is written to it.
type tailBuffer struct{ b bytes.Buffer }

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b.Write(p)
	if t.b.Len() > 2*checkKeep {
		rest := t.b.Bytes()[t.b.Len()-checkKeep:]
		t.b = *bytes.NewBuffer(append([]byte(nil), rest...))
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	s := t.b.String()
	if len(s) > checkKeep {
		s = s[len(s)-checkKeep:]
	}
	return strings.ToValidUTF8(s, "") // Write may have cut a letter too
}

// writeDiff keeps the branch's full diff in the conversation's folder and
// returns its path. The diff written for the same two commits is left as
// it is: git is not started again while neither branch has moved.
func (f *Factory) writeDiff(conv, base, branch string) string {
	p := filepath.Join(f.convDir(conv), "diff.patch")
	from, ok1 := worktree.CommitOf(f.Project, base)
	to, ok2 := worktree.CommitOf(f.Project, branch)
	known := ok1 && ok2
	if known {
		if was, _ := f.diffOf.Load(conv); was == from+" "+to {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
		base, branch = from, to // the diff of these very commits
	}
	f.diffOf.Delete(conv)
	d, err := worktree.Diff(f.Project, base, branch)
	if err != nil {
		return ""
	}
	os.MkdirAll(f.convDir(conv), 0o755)
	if store.WriteFile(p, []byte(d)) != nil {
		return ""
	}
	if known {
		f.diffOf.Store(conv, from+" "+to)
	}
	return p
}

// checkWords says, before a check that may take minutes (and wait for
// another task's check first), that the task runs it, so no older words
// stand meanwhile. Call with f.mu held.
func (f *Factory) checkWords(it *Item, before string) {
	if f.st.Config.Check == "" {
		return
	}
	if s := "Running rig-roll's check before the " + before + "."; it.Summary != s {
		it.Summary = s
		f.saveItem(it)
	}
}

// readyBranch commits what the team left and writes the diff. It returns
// the branch's head, "" when there is none to check, and an error when the
// commit failed: nothing goes on then. Called without f.mu.
func (f *Factory) readyBranch(id string) (head, command string, last *CheckResult, err error) {
	f.mu.Lock()
	it := f.items[id]
	if it == nil || it.Run == nil || !f.git || it.Branch == "" {
		f.mu.Unlock()
		return "", "", nil, nil
	}
	branch, base, title := it.Branch, it.Run.Base, it.Title
	command, last = f.st.Config.Check, it.Check
	work := f.workOf(it)
	f.mu.Unlock()
	if err := commitLoose(work, id, title); err != nil {
		return "", command, last, err
	}
	f.writeDiff(id, base, branch)
	if head, err = worktree.Head(f.Project, branch); err != nil {
		head = ""
	}
	return head, command, last, nil
}

// checkBranch brings a conversation's check up to date with its branch: it
// commits what the team left, writes the diff, and runs the check when one
// is set and the branch moved since the last run. The error is readyBranch's.
// Called without f.mu.
func (f *Factory) checkBranch(id string, merge bool) (*CheckResult, error) {
	f.checkJobs.Add(1)
	defer f.checkJobs.Add(-1)
	head, command, last, err := f.readyBranch(id)
	if command == "" || head == "" || err != nil {
		return nil, err
	}
	if last != nil && (last.Commit == head || last.Stands == head) && last.Command == command {
		return last, nil
	}
	r := f.runCheck(id, command, head, merge)
	if r == nil {
		return nil, nil // stopped by a restart: it runs again after it
	}
	f.mu.Lock()
	if it := f.items[id]; it != nil {
		it.Check = r
		f.saveItem(it)
	}
	f.mu.Unlock()
	return r, nil
}

// Recheck runs the check again on a conversation's branch and puts the
// result on its open merge card. back is true when no check runs, since the
// base clashes with the branch and the task went back to its Builder. It is
// the owner's or the Lead's asking; rig-roll's own goes through recheck.
func (f *Factory) Recheck(id string) (back bool, err error) {
	return f.recheck(id, "asked")
}

// recheck is Recheck; when says who asks, as syncBase takes it.
func (f *Factory) recheck(id, when string) (back bool, err error) {
	f.mu.Lock()
	it := f.items[id]
	if it == nil || it.Run == nil || it.Branch == "" {
		f.mu.Unlock()
		return false, fmt.Errorf("%s has no branch to check.", id)
	}
	if f.st.Config.Check == "" {
		f.mu.Unlock()
		return false, errors.New("This factory has no check command. Set one in Settings, How work runs.")
	}
	if it.Checking {
		f.mu.Unlock()
		return false, errors.New("The check is already running.")
	}
	if f.isClosed() {
		f.mu.Unlock()
		return false, errors.New("This team is stopping, so no check starts now.")
	}
	if ahead := f.clashAhead(it); ahead != "" && openMergeCard(it) == nil {
		words := f.mergeWaitWords(it, ahead)
		f.mu.Unlock()
		return false, errors.New(words)
	}
	if f.syncOpenCard(it, when) {
		f.mu.Unlock()
		f.changed()
		f.wakeEngine()
		return true, nil
	}
	it.Checking, it.Check, it.CheckStopped = true, nil, false
	it.Run.Together = nil // checked on its own from now on
	// The card loses its old result while the new check runs, so a check a
	// restart cuts short leaves no stale result behind.
	if d := it.pending(); d != nil && d.Kind == "merge" {
		d.Check = nil
	}
	f.saveItem(it)
	f.job(func() { f.finishRecheck(id, f.recheckBranch(id), false) })
	f.mu.Unlock()
	f.changed()
	return false, nil
}

// syncOpenCard brings the base in before a second check on a task at its
// merge: one with an open merge card (the page's button, team_task
// recheck, the restart) or one in Merging that the watchdog repairs. A
// clean merge moves the branch, so the check then runs on a commit that
// holds the base's newest one. A clash is handled as before a new card
// (syncBase, clash.go): the task goes back to its Builder with the
// conflict, its open merge card is withdrawn, and no check runs; it reports
// true then. when is "recheck" or "asked" (syncBase). Call with f.mu held.
func (f *Factory) syncOpenCard(it *Item, when string) bool {
	d := openMergeCard(it)
	if d == nil {
		// No card: only a task that stands still at its merge step.
		if it.Run.Step != "merge" || it.Lane != LaneMerging || f.isActive(it.ID) {
			return false
		}
		if last := lastKind(it, "merge"); last != nil && last.Answer != "" && !last.Used {
			return false // just answered: the run takes the answer up
		}
	}
	if !f.syncBase(it, when) {
		return false
	}
	if d != nil {
		d.Text, d.By = it.Run.Base+" moved on and clashes with this task, so the task went back to its Builder", "rig-roll"
		d.Used, d.Withdrawn = true, true
	}
	it.Checking, it.Check, it.CheckStopped = false, nil, false
	it.Run.Together, it.Run.Solo = nil, ""
	f.derive(it)
	f.pruneLeadQueue() // the Lead's turn on the card
	f.saveItem(it)
	f.saveState()
	return true
}

// againWords is what the card and the task's place say while a check a
// restart cut short waits for its second run and while it runs.
const againWords = "Running the check again after the restart."

// recheckAfterRestart starts the check again on every open merge card whose
// check a restart cut short (loadItems marks them CheckStopped), one task at
// a time in task order. Each card says so until its result is on it; then
// the card is handled as a new merge card with that result, so auto mode
// answers a pass. Called in Open with f.mu held, once the engine runs.
func (f *Factory) recheckAfterRestart() {
	if !f.git || f.st.Config.Check == "" {
		return
	}
	var ids []string
	for id, it := range f.items {
		if !it.CheckStopped || it.Checking || it.Run == nil || it.Branch == "" {
			continue
		}
		d := it.pending()
		if d == nil || d.Kind != "merge" || d.Check != nil {
			continue
		}
		it.Checking, it.Check = true, nil // CheckStopped stays: the page tells the second run apart
		it.Summary = againWords
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "A restart cut the check on this merge card short. " + againWords, At: now()})
		f.saveItem(it)
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return
	}
	sort.Slice(ids, func(i, j int) bool { return idNum(ids[i]) < idNum(ids[j]) })
	f.engine.Add(1)
	go func() {
		defer f.engine.Done()
		for _, id := range ids {
			// Only now, as a card before this one may have merged meanwhile.
			f.mu.Lock()
			it := f.items[id]
			back := it != nil && it.Run != nil && !f.isClosed() && f.syncOpenCard(it, "recheck")
			f.mu.Unlock()
			if back {
				f.changed()
				f.wakeEngine()
				continue // back to its Builder: no check now
			}
			f.finishRecheck(id, f.recheckBranch(id), true)
		}
	}()
}

// finishRecheck puts a recheck's result on the task's open merge card. A
// nil result is a check that did not end: it stays marked as stopped. After
// a restart (again) the card is handled as a new merge card: auto mode may
// answer it, and the run goes on when it does.
func (f *Factory) finishRecheck(id string, r *CheckResult, again bool) {
	f.mu.Lock()
	it := f.items[id]
	if it == nil {
		f.mu.Unlock()
		return
	}
	it.Checking = false
	if r == nil {
		if f.isClosed() || it.CheckStopped {
			it.CheckStopped = true // stopped by a restart
		}
	} else {
		it.CheckStopped = false
	}
	d := it.pending()
	if d != nil && d.Kind == "merge" {
		d.Check = r
	}
	if again && r != nil && d != nil && d.Kind == "merge" && !d.Withdrawn && d.Answer == "" &&
		(d.Gen == 0 || d.Gen == it.Gen) {
		// A card the Lead handed on is the owner's: auto mode leaves it.
		if !d.Passed && f.autoAnswer(it, d) {
			f.seatCard(it)
		} else if it.Summary == againWords {
			it.Summary = d.Question
		}
		f.saveState()
	} else if again && it.Summary == againWords && d != nil {
		it.Summary = d.Question
	}
	if d != nil && d.Kind == "merge" && d.To == "lead" && !d.Withdrawn && d.Answer == "" {
		// The Lead asked for it: the new result is a turn of its own,
		// so the card does not sit unsettled.
		f.queueCardTurn(it, d)
	}
	f.saveItem(it)
	f.mu.Unlock()
	f.changed()
	f.wakeEngine()
}

// ItemDiff lists a conversation's changed files with their diffs.
func (f *Factory) ItemDiff(id string) ([]FileDiff, error) {
	f.mu.Lock()
	it := f.find(id)
	var branch, base, merge string
	if it != nil && it.Run != nil {
		branch, base, merge = it.Branch, it.Run.Base, it.MergeCommit
	}
	f.mu.Unlock()
	if branch == "" || !f.git {
		return nil, fmt.Errorf("%s has no branch.", id)
	}
	if !worktree.BranchExists(f.Project, branch) {
		if merge == "" {
			return nil, fmt.Errorf("%s's branch %s was deleted, so its changes cannot be shown.", id, branch)
		}
		branch, base = merge+"^2", merge+"^1" // what the merge brought in
	}
	files, err := worktree.Numstat(f.Project, base, branch)
	if err != nil {
		return nil, err
	}
	patch, err := worktree.Diff(f.Project, base, branch)
	if err != nil {
		return nil, err
	}
	parts := splitPatch(patch)
	out := make([]FileDiff, 0, len(files))
	total := 0
	for _, c := range files {
		p := parts[c.Path]
		if total+len(p) > 400<<10 {
			p = "(Not shown: the diff is too large to show here. It is in " + filepath.Join(f.convDir(id), "diff.patch") + ".)"
		}
		total += len(p)
		out = append(out, FileDiff{FileChange: c, Patch: p})
	}
	return out, nil
}

// FileDiff is one changed file and its part of the patch.
type FileDiff struct {
	worktree.FileChange
	Patch string `json:"patch"`
}

// splitPatch cuts a git patch into its files, by the b/ path of each.
func splitPatch(patch string) map[string]string {
	out := map[string]string{}
	var name string
	var cur bytes.Buffer
	flush := func() {
		if name != "" {
			out[name] = cur.String()
		}
		cur.Reset()
	}
	for _, line := range bytes.SplitAfter([]byte(patch), []byte("\n")) {
		if bytes.HasPrefix(line, []byte("diff --git ")) {
			flush()
			s := string(bytes.TrimSpace(line))
			if i := bytes.LastIndex([]byte(s), []byte(" b/")); i >= 0 {
				name = s[i+3:]
			}
		}
		cur.Write(line)
	}
	flush()
	return out
}

// ErrCheckFailed refuses a merge whose check failed until the owner
// confirms it a second time.
var ErrCheckFailed = errors.New("The check failed. Confirm to merge anyway.")

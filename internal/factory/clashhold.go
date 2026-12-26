package factory

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/worktree"
)

// A task that clashed with work merged meanwhile gets the next merge: until
// it is merged, the tasks that would clash with it, by a trial merge of the
// two branches, wait at their merge, so no other merge makes it clash again.
// Where git cannot make the trial, those that change at least one of the
// same files wait. A task that was ready to merge before that clash is not
// passed by it: the clashed task waits for that one instead. The wait ends
// when the task waited for is merged, stopped, closed, blocked, put in the
// Backlog or waits on the owner; one for a clashed task also clashHold after
// its clash, and one for a ready task when that leaves its merge step. A
// review within clashHold that says changes needed also ends the clashed
// task's hold; one that arrives later changes nothing. A later clash keeps
// the first one's time, except after such a review: then it is a new one,
// with its own time. Of several clashed tasks the one that clashed first goes
// first. The order is the saved Run.ClashedAt, Run.HoldOver and Run.ReadyAt,
// so a restart keeps it.

// clashHold is how long a clashed task holds others back; clashNow is the
// clock of that.
var (
	clashHold = 60 * time.Minute
	clashNow  = time.Now
)

// clashed notes that the task went back to its Builder for a clash. A later
// clash keeps its place and does not start the time again, unless a review
// ended the hold meanwhile.
func (r *Run) clashed() {
	if r.ClashedAt == "" || r.HoldOver {
		r.ClashedAt, r.HoldOver = clashNow().UTC().Format(time.RFC3339Nano), false
	}
}

// releaseHold ends the hold of a clashed task that a review sends back, and
// takes the wait off the lines of the tasks that waited for it. ClashedAt
// stays: the task still passes none that was ready before it (goesFirst).
// Call with f.mu held; the caller saves it.
func (f *Factory) releaseHold(it *Item) {
	at, ok := parseAt(it.Run.ClashedAt)
	if !ok || it.Run.HoldOver || clashNow().Sub(at) >= clashHold {
		return
	}
	it.Run.HoldOver = true
	for _, x := range f.line() {
		if x == it || !waitsForMerge(x.Summary) {
			continue
		}
		if f.staleWait(x) {
			f.goOnWords(x)
		} else {
			x.Summary = f.mergeWaitWords(x, f.mergeAhead(x))
			f.saveItem(x)
		}
	}
	f.wakeEngine()
}

// ready notes that the run reached its merge step; each time it gets there
// counts anew.
func (r *Run) ready() { r.ReadyAt = clashNow().UTC().Format(time.RFC3339Nano) }

// canHold says whether the task can hold others back at all: it is open and
// waits neither on the owner nor for anything parked. Call with f.mu held.
func (f *Factory) canHold(it *Item) bool {
	if it.Run == nil || f.goalOf(it) != nil || !openTask(it) || parked(it.Lane) || it.Lane == LaneOwner || it.ownerPending() != nil {
		return false
	}
	_, who := askWait(it)
	return who != "you"
}

// holdsOthers says whether the task holds others back now as a clashed one.
// Call with f.mu held.
func (f *Factory) holdsOthers(it *Item) bool {
	if !f.canHold(it) || it.Run.HoldOver {
		return false
	}
	at, ok := parseAt(it.Run.ClashedAt)
	return ok && clashNow().Sub(at) < clashHold
}

// goesFirst says whether x's merge goes before that of it, when the two
// would clash, and the time x holds it with; mine says that it holds others
// as a clashed task. Every such wait is for an earlier time, so no two wait
// for each other. Call with f.mu held.
func (f *Factory) goesFirst(x, it *Item, mine bool) (time.Time, bool) {
	ready, isReady := parseAt(it.Run.ReadyAt)
	clashed, hasClashed := parseAt(it.Run.ClashedAt)
	if f.holdsOthers(x) {
		at, _ := parseAt(x.Run.ClashedAt)
		if mine {
			return at, clashedBefore(x, it)
		}
		return at, !isReady || at.Before(ready) // no time: saved before ReadyAt
	}
	at, ok := parseAt(x.Run.ReadyAt)
	ok = ok && hasClashed && at.Before(clashed)
	return at, ok && x.Run.Step == "merge" && !handedIn(x) && f.canHold(x)
}

// clashedBefore says whether a clashed before b.
func clashedBefore(a, b *Item) bool {
	x, _ := parseAt(a.Run.ClashedAt)
	y, _ := parseAt(b.Run.ClashedAt)
	if !x.Equal(y) {
		return x.Before(y)
	}
	return idNum(a.ID) < idNum(b.ID)
}

// clashAhead names the task this one waits for at its merge because the two
// would clash, or "". The owner's answer on its own merge card is acted on
// at once, and so is any answer but a Yes. Call with f.mu held.
func (f *Factory) clashAhead(it *Item) string {
	id, _, _ := f.clashOf(it)
	return id
}

// clashOf is clashAhead with the files the task waits for: those a trial
// merge clashes in, or, where git cannot make one (trial false), those both
// change. Call with f.mu held.
func (f *Factory) clashOf(it *Item) (id string, files []string, trial bool) {
	if !f.git || it == nil || it.Run == nil || it.Run.Step != "merge" {
		return "", nil, false
	}
	if d := lastKind(it, "merge"); answered(d) && (d.Answer != "yes" || d.By != "lead" && d.By != "auto") {
		return "", nil, false
	}
	mine := f.holdsOthers(it)
	var first []*Item
	since := map[*Item]time.Time{}
	for _, x := range f.items {
		if x == it || x.Run == nil || x.Run.Base != it.Run.Base {
			continue
		}
		if at, ok := f.goesFirst(x, it, mine); ok {
			first, since[x] = append(first, x), at
		}
	}
	sort.Slice(first, func(i, j int) bool {
		if a, b := since[first[i]], since[first[j]]; !a.Equal(b) {
			return a.Before(b)
		}
		return idNum(first[i].ID) < idNum(first[j].ID)
	})
	for _, x := range first {
		mine, theirs := f.filesOf(it), f.filesOf(x)
		shared := overlap(mine.files, theirs.files)
		if len(shared) == 0 {
			continue
		}
		clashes, known := worktree.TrialMerge(f.Project, theirs.tip, mine.tip, mine.base)
		if !known {
			return x.ID, shared, false
		}
		if both := overlap(clashes, shared); len(both) > 0 {
			return x.ID, both, true
		}
	}
	return "", nil, false
}

// answered says whether a card has an answer the run has not acted on.
func answered(d *Decision) bool { return d != nil && d.Answer != "" && !d.Used }

// taskFiles is what filesOf keeps of a task: the files it changes; the
// commits of its branch and base they were read at; and tip, the commit a
// trial merge takes for its work.
type taskFiles struct {
	branch, base, tip string
	files             []string
}

// filesOf is what a task changes, kept until its next step (advance) or a
// new commit on its branch or base, so that a look at the line does not run
// git each time. Work left uncommitted counts too, but not the files of a
// merge being fixed: its last commit counts. Call with f.mu held.
func (f *Factory) filesOf(it *Item) taskFiles {
	at := taskFiles{}
	if it.Branch != "" {
		at.branch, _ = worktree.Head(f.Project, it.Branch)
		at.base, _ = worktree.Head(f.Project, it.Run.Base)
	}
	if kept, ok := f.clashFiles[it.ID]; ok && kept.branch == at.branch && kept.base == at.base {
		return kept
	}
	at.tip, at.files = at.branch, f.branchFiles(it)
	if it.Work != "" && it.Run.Conflict == nil {
		if loose, err := worktree.Uncommitted(f.workOf(it)); err == nil && len(loose) > 0 {
			at.files = append(at.files, loose...)
			at.tip, _ = worktree.WorkCommit(f.workOf(it)) // "": no trial
		}
	}
	if f.clashFiles == nil {
		f.clashFiles = map[string]taskFiles{}
	}
	f.clashFiles[it.ID] = at
	return at
}

// holdBack keeps a task that waits for one it would clash with from being merged on
// what was judged before that one's merge: it drops the task's shared check
// and takes back a Yes not used yet, so it gets a fresh sync, check and card
// when its turn comes. Call with f.mu held.
func (f *Factory) holdBack(it *Item) {
	if f.clashAhead(it) == "" {
		return
	}
	changed := false
	// Auto mode's Yes or the Lead's: with the owner's, clashAhead says "".
	// A failed card's too, whose retry would merge with no new check.
	if d := lastKind(it, "merge"); answered(d) {
		d.Used, d.Withdrawn, changed = true, true, true
	}
	if openMergeCard(it) == nil && len(it.Run.Together) > 0 {
		it.Run.Together, changed = nil, true
		if it.Check != nil && len(it.Check.Together) > 0 {
			it.Check = nil
		}
	}
	if changed {
		f.saveItem(it)
	}
}

// clashWait starts the end of the words of a task that waits for a clashed
// one, and readyWait of one that waits for a task ready before its clash.
const (
	clashWait = " merges first: it clashed"
	readyWait = " merges first: it was ready before this task clashed"
)

// waitsForMerge says whether a task's line says it waits for another's
// merge.
func waitsForMerge(summary string) bool {
	return strings.HasPrefix(summary, "Waiting for the merge of") || strings.Contains(summary, clashWait) || strings.Contains(summary, readyWait)
}

// allFiles is the files of every clash of this fix, the last one and those
// before it.
func (c *ConflictFix) allFiles() []string {
	return mergeFiles(c.Files, newFiles(c.Earlier, c.Files))
}

// newerBase brings in what the target got while the Builder fixed a clash,
// so a finished fix is not sent back for that alone. It reports true when
// the newer commits conflict too: the task then goes back to the Builder,
// which is no failed try. Call with f.mu held; the caller saves.
func (f *Factory) newerBase(it *Item, impl *ofs.Stage) bool {
	c := it.Run.Conflict
	work := f.workOf(it)
	if m, err := worktree.LastMerge(work); err == nil && m != "" && !inList(c.Commits, m) {
		c.Commits = append(c.Commits, m)
	}
	tip, err := worktree.Head(f.Project, c.Target)
	if err != nil || worktree.Contains(work, "HEAD", tip) {
		return false
	}
	note := func(text string, a ...any) {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf(text, a...), At: now()})
	}
	before, err := worktree.Head(work, "HEAD")
	if err != nil {
		return false
	}
	files, err := worktree.BeginMerge(work, c.Target)
	if err != nil {
		note("%s moved on while the clash was fixed. rig-roll could not merge the newer %s into the task's branch: %s", c.Target, c.Target, err.Error())
		return false
	}
	if len(files) == 0 {
		note("%s moved on while the clash was fixed. rig-roll merged the newer %s into the task's branch, with no conflict.", c.Target, c.Target)
		return false
	}
	c.Earlier, c.Files = c.allFiles(), files
	c.Before, c.Head, c.Phase, c.Problem = before, tip, "build", ""
	c.Solved = false // or the merge step would meet this clash again (syncBase)
	it.Run.clashed()
	note("%s moved on while the clash was fixed, and merging the newer %s into the task's branch conflicts in %s. Sending it back to %s. This does not count as a try.", c.Target, c.Target, fileList(files), f.heldName(it, impl))
	f.advance(it, "work", impl.Name)
	it.Summary = "Fixing a clash with " + c.Target + " in " + fileList(files) + "."
	return true
}

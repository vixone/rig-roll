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
// same files wait. The wait ends when it
// is merged, stopped, closed, blocked, put in the Backlog or waits on the
// owner, and at the latest clashHold after it first went back. Of several
// clashed tasks the one that clashed first goes first. The order is the
// saved Run.ClashedAt, so a restart keeps it.

// clashHold is how long a clashed task holds others back; clashNow is the
// clock of that.
var (
	clashHold = 60 * time.Minute
	clashNow  = time.Now
)

// clashed notes that the task went back to its Builder for a clash. A later
// clash keeps its place and does not start the time again.
func (r *Run) clashed() {
	if r.ClashedAt == "" {
		r.ClashedAt = clashNow().UTC().Format(time.RFC3339Nano)
	}
}

// holdsOthers says whether the task holds others back now. Call with f.mu held.
func (f *Factory) holdsOthers(it *Item) bool {
	if it.Run == nil || f.goalOf(it) != nil || it.Run.ClashedAt == "" || !openTask(it) || parked(it.Lane) || it.Lane == LaneOwner || it.ownerPending() != nil {
		return false
	}
	if _, who := askWait(it); who == "you" {
		return false
	}
	at, ok := parseAt(it.Run.ClashedAt)
	return ok && clashNow().Sub(at) < clashHold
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

// clashAhead names the clashed task this one waits for at its merge, or "".
// A task that holds others itself waits only for one that clashed before
// it, so no two wait for each other. The owner's answer on its own merge
// card is acted on at once, and so is any answer but a Yes. Call with f.mu
// held.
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
	for _, x := range f.items {
		if x != it && f.holdsOthers(x) && x.Run.Base == it.Run.Base && (!mine || clashedBefore(x, it)) {
			first = append(first, x)
		}
	}
	sort.Slice(first, func(i, j int) bool { return clashedBefore(first[i], first[j]) })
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

// holdBack keeps a task that waits for a clashed one from being merged on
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
// one.
const clashWait = " merges first: it clashed"

// waitsForMerge says whether a task's line says it waits for another's
// merge.
func waitsForMerge(summary string) bool {
	return strings.HasPrefix(summary, "Waiting for the merge of") || strings.Contains(summary, clashWait)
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
	note("%s moved on while the clash was fixed, and merging the newer %s into the task's branch conflicts in %s. Sending it back to %s. This does not count as a try.", c.Target, c.Target, fileList(files), f.heldName(it, impl))
	f.advance(it, "work", impl.Name)
	it.Summary = "Fixing a clash with " + c.Target + " in " + fileList(files) + "."
	return true
}

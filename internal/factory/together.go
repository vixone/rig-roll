package factory

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"rigroll/internal/worktree"
)

// Waiting merges are checked together (T-126). Merges go one at a time
// (mergeAhead), and each used to run the whole check on its own branch
// first, so N finished tasks cost N checks. Now, when a task's turn to
// merge comes and other tasks wait behind it at the merge step, rig-roll
// builds one candidate in the check worktree, the base with each waiting
// branch merged in, in the line's order, and runs the check once on it:
//
//   - Green: every task in the candidate keeps the result as its check
//     (CheckResult.Together, with the commit of its branch and the tree the
//     base must have when it merges) and raises its merge card with it;
//     auto mode answers them as before. They merge in the line's order
//     without another check. A task whose base or branch is not what the
//     candidate held when it merges is checked on its own first.
//   - A branch that conflicts in the candidate is left out and goes on its
//     own after the others (Run.Solo): once they merged, syncBase finds the
//     clash with the base and sends it back to its Builder, as before.
//   - Red: every task goes on its own, one at a time as before, so the
//     failing one is found and the others still merge.
//
// Nothing is saved before the result: a restart in the middle runs the
// shared check again.

// checkLock keeps one check at a time in the check worktree. A merge's
// check goes before a review's when both wait: a merge frees the tasks
// waiting behind it. The zero value is ready to use.
type checkLock struct {
	mu      sync.Mutex
	cond    *sync.Cond
	busy    bool
	merges  int // merge checks waiting
	waiting int // checks waiting, for tests
}

func (l *checkLock) c() *sync.Cond {
	if l.cond == nil {
		l.cond = sync.NewCond(&l.mu)
	}
	return l.cond
}

// Lock waits for the check worktree; merge says the check is for a merge.
func (l *checkLock) Lock(merge bool) { l.lockOr(merge, nil) }

// lockOr is Lock for a check that can be dropped: once drop is closed, and
// wake called, it leaves the line and reports false with nothing taken.
func (l *checkLock) lockOr(merge bool, drop <-chan struct{}) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if merge {
		l.merges++
		defer func() { l.merges-- }()
	}
	l.waiting++
	for !shut(drop) && (l.busy || (!merge && l.merges > 0)) {
		l.c().Wait()
	}
	l.waiting--
	if shut(drop) {
		return false
	}
	l.busy = true
	return true
}

// wake lets a waiting check see that it was dropped.
func (l *checkLock) wake() {
	l.mu.Lock()
	l.c().Broadcast()
	l.mu.Unlock()
}

// Unlock lets the next check have the worktree.
func (l *checkLock) Unlock() {
	l.mu.Lock()
	l.busy = false
	l.c().Broadcast()
	l.mu.Unlock()
}

// queued is how many checks wait for the worktree now.
func (l *checkLock) queued() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.waiting
}

// togetherPrefix starts the words of a task in a shared check.
const togetherPrefix = "Checked together with "

// togetherWords is what a task in a shared check says: the others in it.
func togetherWords(it *Item) string {
	var others []string
	for _, id := range it.Run.Together {
		if id != it.ID {
			others = append(others, id)
		}
	}
	return togetherPrefix + strings.Join(others, ", ") + "."
}

// mergeWaitWords is the line of a task waiting at the merge step for
// ahead: that the two would clash (clashhold.go), its shared check when
// ahead is in it, or else the wait for ahead's merge.
func (f *Factory) mergeWaitWords(it *Item, ahead string) string {
	if id, files, trial := f.clashOf(it); id == ahead {
		why := readyWait
		if f.holdsOthers(f.items[id]) {
			why = clashWait
		}
		if trial {
			return ahead + why + ", and merging both would clash in " + fileList(files) + "."
		}
		return ahead + why + " and both change " + fileList(files) + "."
	}
	if it.Run != nil && len(it.Run.Together) > 1 && inList(it.Run.Together, ahead) {
		return togetherWords(it)
	}
	return mergeWait(ahead)
}

func sameList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// hasShared says whether a task holds the result of the shared check of
// its group, by the saved fields only (no git). The caller holds f.mu.
func hasShared(it *Item) bool {
	return it.Run != nil && len(it.Run.Together) > 0 && it.Check != nil && sameList(it.Check.Together, it.Run.Together)
}

// passesInGroup says whether a task behind head in the merge line may go
// on while head holds the turn: both are in one shared check and the task
// holds its result. The caller holds f.mu.
func passesInGroup(it, head *Item) bool {
	return head != nil && head.Run != nil && len(it.Run.Together) > 1 &&
		sameList(head.Run.Together, it.Run.Together) && hasShared(it)
}

// groupAhead is, for a task of head's group that may go on, the task of the
// group still in line before it when it has its Yes and waits to merge, or
// "" when it may raise its card or merge now. The caller holds f.mu.
func groupAhead(it *Item, line []string) string {
	d := lastKind(it, "merge")
	if d == nil || d.Answer != "yes" || d.Used {
		return ""
	}
	for _, id := range line {
		if id == it.ID {
			break
		}
		if inList(it.Run.Together, id) {
			return id
		}
	}
	return ""
}

// sharedResult is the task's shared check result when it still counts for
// its branch as it is now, else nil. The caller holds f.mu.
func (f *Factory) sharedResult(it *Item) *CheckResult {
	if !hasShared(it) || !inList(it.Run.Together, it.ID) || it.Check.Command != f.st.Config.Check {
		return nil
	}
	if head, err := worktree.Head(f.Project, it.Branch); err != nil || head != it.Check.Head {
		return nil
	}
	return it.Check
}

// sharedGone says why a task's shared check no longer counts for its merge
// now: the base is not what the candidate held before this branch, or the
// branch moved. "" when it counts, or when the task's check is its own.
// The caller holds f.mu.
func (f *Factory) sharedGone(it *Item) string {
	if !hasShared(it) || len(it.Run.Together) < 2 {
		return ""
	}
	tree, err := worktree.Tree(f.Project, it.Run.Base)
	head, err2 := worktree.Head(f.Project, it.Branch)
	if err == nil && err2 == nil && tree == it.Check.BaseTree && head == it.Check.Head {
		return ""
	}
	return fmt.Sprintf("%s or this branch changed since the shared check with %s, so that check no longer counts for this merge. rig-roll checks this task on its own before its merge card.", it.Run.Base, strings.Join(others(it.Run.Together, it.ID), ", "))
}

func others(ids []string, me string) []string {
	var out []string
	for _, id := range ids {
		if id != me {
			out = append(out, id)
		}
	}
	return out
}

// goSolo takes a task out of its shared check: it is checked on its own
// for its branch as it is now. The caller holds f.mu.
func (f *Factory) goSolo(it *Item) {
	it.Run.Together = nil
	if it.Check != nil && len(it.Check.Together) > 0 {
		it.Check = nil
	}
	it.Run.Solo, _ = worktree.Head(f.Project, it.Branch)
}

// solo says whether a task goes on its own for its branch as it is now.
// The caller holds f.mu.
func (f *Factory) solo(it *Item) bool {
	if it.Run.Solo == "" {
		return false
	}
	head, err := worktree.Head(f.Project, it.Branch)
	return err == nil && head == it.Run.Solo
}

// mergeGroup is the tasks behind it in the merge line that its shared
// check takes: at the merge step with no card yet, not being driven, into
// the same base, not fixing a conflict and not going on their own. The
// caller holds f.mu.
func (f *Factory) mergeGroup(it *Item) []*Item {
	var out []*Item
	seen := false
	for _, x := range f.mergeLine() {
		if x == it {
			seen = true
			continue
		}
		if !seen || !f.inLine(x) ||
			x.Branch == "" || x.Goal != nil || x.Run.Base != it.Run.Base || x.Run.Conflict != nil || x.Merging || f.shared(x) || f.clashAhead(x) != "" {
			continue
		}
		if d := lastKind(x, "merge"); d != nil && !d.Used && !d.Withdrawn {
			continue
		}
		if f.solo(x) {
			continue
		}
		out = append(out, x)
	}
	return out
}

// checkTogether runs the shared check for it, the task whose turn to
// merge it is, and the tasks waiting behind it. It reports ran false when
// there is nothing to check together (the task goes on alone as before).
// When it ran, goOn says whether the step goes on: false when a restart or
// a move stopped it. Called and returns with f.mu held; it lets go of it
// while the check runs.
func (f *Factory) checkTogether(it *Item) (ran, goOn bool) {
	command := f.st.Config.Check
	if !f.git || command == "" || it.Goal != nil || f.solo(it) {
		return false, false
	}
	group := f.mergeGroup(it)
	if len(group) == 0 {
		return false, false
	}
	// Work merged meanwhile that clashes with a waiting task's goes back to
	// its Builder now, as at its own turn (clash.go).
	var kept []*Item
	for _, x := range group {
		if f.syncBase(x, "card") {
			f.saveItem(x)
			continue
		}
		if f.prepareWork(x) != nil {
			continue
		}
		kept = append(kept, x)
	}
	// A clash just found may hold back tasks of the group, or it itself.
	if f.clashAhead(it) != "" {
		f.wakeEngine()
		return true, true
	}
	kept = slices.DeleteFunc(kept, func(x *Item) bool { return f.clashAhead(x) != "" })
	if len(kept) == 0 {
		f.wakeEngine()
		return false, false
	}
	all := append([]*Item{it}, kept...)
	ids := make([]string, len(all))
	gens := map[string]int{}
	type side struct{ id, work, branch, title string }
	var sides []side
	for i, x := range all {
		ids[i] = x.ID
		gens[x.ID] = x.Gen
		sides = append(sides, side{x.ID, f.workOf(x), x.Branch, x.Title})
	}
	for _, x := range all {
		x.Run.Together = ids
		if x.Check != nil && len(x.Check.Together) > 0 {
			x.Check = nil // an older shared result
		}
		x.Summary = togetherWords(x)
		f.saveItem(x)
	}
	f.mergeFirst(ids)
	base := it.Run.Base
	f.mu.Unlock()
	f.changed()
	// The members still waiting for this result: a move by hand meanwhile
	// took a task out.
	still := func(x *Item) bool {
		return x.Gen == gens[x.ID] && openTask(x) && x.Run.Step == "merge" && sameList(x.Run.Together, ids)
	}
	byBranch := map[string]string{}
	var branches []string
	lost := map[string]error{}
	for _, s := range sides {
		if err := commitLoose(s.work, s.id, s.title); err != nil {
			lost[s.id] = err
			continue
		}
		f.writeDiff(s.id, base, s.branch)
		byBranch[s.branch] = s.id
		branches = append(branches, s.branch)
	}
	if len(lost) > 0 {
		f.mu.Lock()
		return true, f.lostTogether(it, all, lost, still)
	}
	var c *worktree.Candidate
	f.checkJobs.Add(1) // a rebuild waits for the shared check too
	defer f.checkJobs.Add(-1)
	r := f.runCheckOn(ids, command, true, func(dir string) (string, []string, error) {
		var err error
		if c, err = worktree.BuildCandidate(f.Project, dir, base, branches); err != nil {
			return "", nil, fmt.Errorf("rig-roll could not build the candidate for the shared check: %w", err)
		}
		var in []string
		for _, s := range c.Steps {
			in = append(in, byBranch[s.Branch])
		}
		return c.Commit, in, nil
	})
	owned := f.ownersOf(r, c, base, byBranch)
	f.mu.Lock()
	if stoppedByHand(it) || f.isClosed() || f.moved(it, gens[it.ID], "shared check before the merge card") {
		if !f.isClosed() {
			for _, x := range kept {
				if still(x) {
					x.Run.Together = nil
					f.saveItem(x)
				}
			}
			f.wakeEngine()
		}
		// A restart: nothing was kept, so the shared check runs again.
		return true, false
	}
	defer f.wakeEngine()
	if r == nil || c == nil || r.Error != "" {
		why := "it could not run"
		if r != nil && r.Error != "" {
			why = r.Error
		}
		for _, x := range all {
			if still(x) {
				f.goSolo(x)
				x.Blocks = append(x.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("The shared check of %s did not give a result (%s). Each is checked on its own now.", strings.Join(ids, ", "), strings.TrimSuffix(why, ".")), At: now()})
				f.saveItem(x)
			}
		}
		return true, true
	}
	var in []string
	for _, s := range c.Steps {
		in = append(in, byBranch[s.Branch])
	}
	for _, b := range c.Clashed {
		x := f.items[byBranch[b]]
		if x == nil || !still(x) {
			continue
		}
		f.goSolo(x)
		x.Rank = f.nextRank() // at the end of the merge line
		x.Summary = mergeWait(it.ID)
		then := "the clash then goes back to its Builder"
		if f.alone() {
			then = "a clash then comes to you as a card"
		}
		x.Blocks = append(x.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("This branch conflicts with %s in the shared check before the merge, so it was left out of it. It goes on its own once they merged: %s.", strings.Join(in, ", "), then), At: now()})
		f.saveItem(x)
	}
	if !r.OK {
		for _, id := range in {
			if x := f.items[id]; x != nil && still(x) {
				f.goSolo(x)
				words := fmt.Sprintf("The shared check of %s failed (exit %d). Each is checked on its own now, one at a time, so the failing one is found and the others still merge.", strings.Join(in, ", "), r.Code)
				if mine := owned[id]; mine != nil { // not checked again
					x.Check, words = mine, mine.Note
				}
				x.Blocks = append(x.Blocks, Block{Who: "rig-roll", To: "you", Text: words, At: now()})
				if x != it {
					x.Summary = mergeWait(it.ID)
				}
				f.saveItem(x)
			}
		}
		return true, true
	}
	for _, s := range c.Steps {
		x := f.items[byBranch[s.Branch]]
		if x == nil || !still(x) {
			continue
		}
		mine := *r
		mine.Together, mine.Head, mine.BaseTree = in, s.Head, s.TreeBefore
		x.Check = &mine
		x.Run.Together = in
		x.Summary = togetherWords(x)
		if len(in) == 1 {
			x.Summary = "Checked."
		}
		f.saveItem(x)
	}
	return true, true
}

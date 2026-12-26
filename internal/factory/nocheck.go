package factory

import (
	"slices"
	"strings"

	"rigroll/internal/worktree"
)

// The Lead marks a piece that changes nothing the check could test, such as
// notes or a report. It goes onto the goal's branch without a check of its
// own and does not wait in line behind another's; the goal's end checks
// everything. A mark is not trusted blindly: a piece that changed a file
// outside its own takes the check like any other.

// goneWithoutCheck takes a marked piece's merge step at once, and says
// whether that ended its wait. Called with f.mu held, which it gives up
// meanwhile.
func (f *Factory) goneWithoutCheck(w *waitingPiece) bool {
	command := f.st.Config.Check
	f.mu.Unlock()
	defer f.mu.Lock()
	return len(f.readyPieces(command, []*waitingPiece{w})) == 0
}

// outsideOwn says why the files a branch changed do not spare its piece the
// check, or "" when all lie within the ones it owns.
func (f *Factory) outsideOwn(owned []string, onto, tip string) string {
	const mark = "This piece is marked as changing nothing the check could test, but "
	const so = " So it takes the check like any other piece."
	changed, err := worktree.Changed(f.Project, onto, tip)
	if err != nil {
		return mark + "rig-roll could not read which files it changed (" + strings.TrimSuffix(err.Error(), ".") + ")." + so
	}
	out := slices.DeleteFunc(changed, func(file string) bool {
		return slices.ContainsFunc(owned, func(own string) bool { return within(own, file) })
	})
	if len(out) == 0 {
		return ""
	}
	return mark + "it changed files outside the ones it owns: " + ClipRunes(strings.Join(out, ", "), 500) + "." + so
}

// landUnchecked puts a marked piece onto its goal's branch without the check
// and says so on its page. Call with f.mu held.
func (f *Factory) landUnchecked(it, goal *Item) (bool, error) {
	it.Check = nil // an earlier round's result is not about this work
	goOn, err := f.landPiece(it, goal, false)
	if it.Ended == EndOnGoal { // a clash sends it back instead
		it.Summary = "On the branch of its goal " + goal.ID + ", not checked by itself: the goal's end checks everything."
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "It was not checked by itself, since it changes nothing the check could test. The goal's end checks everything.", At: now()})
		f.saveItem(it)
	}
	return goOn, err
}

// moveOn moves a goal's branch on to a checked candidate. A marked piece may
// have landed during the check; the result still counts, so it is merged.
// Call with f.mu held.
func (f *Factory) moveOn(goal *Item, c *worktree.Candidate, in []*waitingPiece) error {
	dir := f.workOf(goal)
	worktree.AbortMerge(dir)
	err := worktree.FastForward(dir, c.Commit)
	if head, herr := worktree.Head(f.Project, goal.Branch); err == nil || herr != nil || head == c.Base {
		return err
	}
	var ids []string
	for _, w := range in {
		ids = append(ids, w.it.ID)
	}
	return worktree.MergeCommit(dir, c.Commit, "the checked pieces "+strings.Join(ids, ", "))
}

package factory

import (
	"slices"
	"strings"

	"rigroll/internal/worktree"
)

// A goal handed over by a linked team (design 8.3) ends like any handed
// task: its branch is what the other team takes, and it has no merge card.

// asksOwner says whether a goal, or a piece of it, waits on the owner: the
// team that handed it over cannot see these cards. Call with f.mu held.
func (f *Factory) asksOwner(it *Item) bool {
	if !f.isGoal(it) || it.Lane == LaneDone || it.Lane == LaneStopped {
		return false
	}
	v := f.goalView(it)
	return it.ownerPending() != nil || v != nil && v.Ask
}

// asksUp says whether a card on a task, or on a piece of it, waits on the
// parent's Lead. Call with f.mu held.
func (f *Factory) asksUp(it *Item) bool {
	return slices.ContainsFunc(f.openCards(), func(c openCard) bool { return c.d.To == "parent" && f.rootOf(c.item) == it })
}

// goalHandedReport is what goes back with a goal: the Lead's report, which
// may not be the Lead's last words, or why there is none. Call with f.mu
// held.
func (f *Factory) goalHandedReport(it *Item) string {
	if it.Report != "" {
		return it.Report
	}
	return strings.Join(f.goalEvidence(it), "\n")
}

// goalAfter is what follows a goal's end, in the words of its cards and the
// Lead's turn about it. Call with f.mu held.
func (f *Factory) goalAfter(it *Item) (goOn, yes, then string) {
	if handedIn(it) {
		to := it.Origin.FactoryName
		does := "checks and merges"
		if f.reviewStage() != nil {
			does = "reviews, checks and merges"
		}
		return "Hand it back as it is?", "It goes back to " + cardName(to) + " as it is.",
			"rig-roll then hands the goal's branch back to " + to + ", which " + does + " it; nothing is merged here."
	}
	if keptOnly(it) {
		return "Keep it as it is?", "It stays on its branch as it is; nothing is merged.",
			"The goal is not for merging: its work stays on the branch " + it.Branch + ", there is no merge card and nothing is merged."
	}
	return "Go on to merge it as it is?", "You are asked to merge it as it is.",
		"rig-roll then asks the owner whether to merge the goal; the merge is theirs."
}

// dropPieceBranches deletes the branches of a handed goal's pieces that are
// on the goal's: the other team takes that one, so no merge here will ever
// free them. Call with f.mu held.
func (f *Factory) dropPieceBranches(it *Item) {
	if it.Goal == nil || it.Branch == "" {
		return
	}
	for _, p := range it.Goal.Pieces {
		x := f.find(p.Task)
		if x == nil || x.Ended != endOnGoal || x.Branch == "" {
			continue
		}
		if tip, err := worktree.Head(f.Project, "refs/heads/"+x.Branch); err == nil && worktree.Contains(f.Project, it.Branch, tip) {
			worktree.DeleteUnmerged(f.Project, x.Branch, tip)
		}
	}
}

package factory

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"rigroll/internal/worktree"
)

// Not for merging (T-385): a study, an audit or a trial is something to read.
// A marked task runs like any other up to its last review. Then there is no
// merge card: the Lead writes the report and the task ends as EndKept, its
// commits on its branch.

// EndKept ends a marked task with commits.
const EndKept = "not-for-merging"

// keptOnly says whether a task's work stays on its branch. One handed to this
// team goes back as any other: the team that handed it keeps it.
func keptOnly(it *Item) bool { return it.NoMerge && !handedIn(it) }

// canMark says why the mark cannot be set (on) or removed, or nil. it is nil
// for a task not made yet. Call with f.mu held.
func (f *Factory) canMark(it *Item, on bool) error {
	switch {
	case it != nil && it.NoMerge == on:
		return nil // no change
	case it != nil && it.ended() && !stoppedByHand(it): // a stopped one may go on
		return fmt.Errorf("%s has ended, so whether it is merged can no longer change.", it.ID)
	case !on:
		return nil
	case !f.git:
		return errors.New("This project has no git, so nothing here is ever merged.")
	case f.def.Report:
		return errors.New("This team only writes reports, so nothing here is ever merged.")
	case it == nil:
		return nil
	}
	if g := f.find(it.PartOf); it.PartOf != "" && g != nil && g.Goal != nil {
		return fmt.Errorf("%s is a piece of the goal %s: mark the goal instead.", it.ID, g.ID)
	}
	switch {
	case handedIn(it):
		return fmt.Errorf("%s came from another team and goes back to it, so nothing of it is merged here.", it.ID)
	case it.Merging:
		return fmt.Errorf("%s is being merged right now.", it.ID)
	}
	return nil
}

// CanMark says whether Mark would take it. An empty id asks for a task not
// made yet.
func (f *Factory) CanMark(id string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id == "" {
		return f.canMark(nil, on)
	}
	it := f.items[taskID(id)]
	if !isTask(it) {
		return f.noItem("task", id)
	}
	return f.canMark(it, on)
}

// Mark sets or removes the mark "not for merging". who is "you" or the
// Lead's name.
func (f *Factory) Mark(who, id string, on bool) (string, error) {
	id = taskID(id)
	f.mu.Lock()
	defer f.changed()
	defer f.mu.Unlock()
	it := f.items[id]
	if !isTask(it) {
		return "", f.noItem("task", id)
	}
	if err := f.canMark(it, on); err != nil {
		return "", err
	}
	if it.NoMerge == on {
		return "Nothing changed: " + id + " is marked that way already.", nil
	}
	it.NoMerge, it.Run.KeptReported = on, false
	said := "Marked not for merging by " + who + ": its work stays on its branch."
	if !on {
		said = "The mark \"not for merging\" was taken off by " + who + ": it is merged as usual."
	}
	it.tell(said)
	if on {
		f.unsplit(it)
		f.withdrawMerge(it)
		said += otherParts(it)
	}
	f.saveItem(it)
	f.saveState()
	f.wakeEngine()
	return said, nil
}

// unsplit builds a marked task as one: its parts would be tasks of their own,
// without the mark. Call with f.mu held; the caller saves.
func (f *Factory) unsplit(it *Item) {
	s := it.Split
	if !it.NoMerge || s == nil || s.Filed || s.One {
		return
	}
	c := *s // snapshots share the old one
	c.One = true
	it.Split = &c
	if d := lastGate(it, partsGate); d != nil && !d.Used {
		d.Used, d.Withdrawn, d.By, d.Text = true, true, "rig-roll", "The task was marked not for merging"
		f.pruneLeadQueue()
		f.seatCard(it)
	}
	it.tell("Not for merging, so the plan is built as one task.")
}

// otherParts names the parts already split from a task: each is a task with
// a mark of its own.
func otherParts(it *Item) string {
	s := it.Split
	if s == nil || !s.Filed {
		return ""
	}
	var ids []string
	for _, p := range s.Parts {
		if p.Task != it.ID {
			ids = append(ids, p.Task)
		}
	}
	return " The parts split from it keep their own mark: " + strings.Join(ids, ", ") + "."
}

// withdrawMerge closes what a marked task had on its way to a merge: its
// merge card, also an answered or failed one, and checks it shares with
// others. Call with f.mu held; the caller saves it.
func (f *Factory) withdrawMerge(it *Item) {
	closed := false
	for _, d := range it.Decisions {
		if d.Kind == "merge" && !d.Used && !d.Withdrawn {
			d.Text, d.By = "The task was marked not for merging", "rig-roll"
			d.Used, d.Withdrawn, closed = true, true, true
		}
	}
	for _, x := range f.items {
		if x.Run == nil || !slices.Contains(x.Run.Together, it.ID) || x != it && openMergeCard(x) != nil {
			continue // a card's shared check is seen to at its Yes
		}
		x.Run.Together = nil
		if x.Check != nil && len(x.Check.Together) > 0 {
			x.Check = nil
		}
		f.saveItem(x)
	}
	if closed {
		it.Summary = "Not for merging: its merge card is closed."
		f.pruneLeadQueue()
		f.seatCard(it)
	}
}

// editMarked is an edit that sets or removes the mark, alone or with others.
func (f *Factory) editMarked(who, id string, e TaskEdit) (string, error) {
	on := *e.NoMerge
	e.NoMerge = nil
	if err := f.CanMark(id, on); err != nil {
		return "", err
	}
	said := ""
	if e.Title != "" || e.Text != "" || e.Add != "" || e.Needs != nil {
		out, err := f.editTask(who, id, e)
		if err != nil {
			return "", err
		}
		said = out + " "
	}
	out, err := f.Mark(who, id, on)
	return said + out, err
}

// keepBranch ends a marked task where another would ask to merge: the Lead
// writes the report first, and the branch stays. Call with f.mu held; it
// unlocks.
func (f *Factory) keepBranch(it *Item) (bool, error) {
	defer f.mu.Unlock()
	r := it.Run
	if _, err := worktree.CommitAll(f.workOf(it), it.ID+": what was left uncommitted"); err != nil {
		return false, err
	}
	n, _, err := worktree.Ahead(f.Project, it.Branch, r.Base)
	if err != nil {
		return false, err
	}
	switch {
	case n == 0:
		if !f.junkEnd(it) {
			it.tell(noCommits)
			f.finish(it, EndNothingBuilt)
			f.dropWork(it)
		}
	case !r.KeptReported:
		f.advance(it, "report", r.Stage)
		f.saveItem(it)
		return true, nil
	default:
		said := "Not merged: its work is on the branch " + it.Branch + "."
		it.tell(said)
		it.Summary = said
		r.Conflict, r.Lacked = nil, nil
		f.dropPieceBranches(it)
		f.finish(it, EndKept)
		f.dropWork(it)
	}
	f.saveItem(it)
	return false, nil
}

// keptNeeds is rig-roll's words on the needed tasks that were not merged
// (their files are only on their branches), or "". A piece has its goal's
// needs too. Call with f.mu held.
func (f *Factory) keptNeeds(it *Item) string {
	needs := it.Needs
	if g := f.find(it.PartOf); it.PartOf != "" && g != nil {
		needs = append(slices.Clone(needs), g.Needs...)
	}
	var out []string
	for _, id := range needs {
		x := f.find(id)
		if x != nil && x.Ended == endOnGoal {
			x = f.find(x.PartOf)
		}
		if x == nil || x.Ended != EndKept {
			continue
		}
		line := fmt.Sprintf("%s is not for merging: its work is on the branch %s. Those files are not in the project's branch; read them on that branch (git show %s:<path>).", x.ID, x.Branch, x.Branch)
		if !slices.Contains(out, line) {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "\n\n" + strings.Join(out, "\n")
}

package factory

import (
	"errors"
	"fmt"
	"strings"

	"rigroll/internal/worktree"
)

// A goal has a branch of its own, rig-roll/goal-T-n, in its task's worktree.
// Its pieces start from it, and a finished piece goes onto it after a passed
// check: no gates, review, report or merge card of its own (goalend.go ends
// the goal).

// EndOnGoal is how a piece ends that is on its goal's branch. It meets the
// needs within its goal at once, and those outside it once the goal is merged.
const EndOnGoal = "on-goal"

// goalOf is the goal whose branch a piece is built on, or nil. Call with
// f.mu held.
func (f *Factory) goalOf(it *Item) *Item {
	if it == nil || it.PartOf == "" {
		return nil
	}
	if g := f.items[it.PartOf]; g != nil && g.Goal != nil && g.Branch != "" {
		return g
	}
	return nil
}

// onGoalRoad says whether a task is a goal with a branch or one of its
// pieces: neither goes the road of other tasks. Call with f.mu held.
func (f *Factory) onGoalRoad(it *Item) bool {
	return it.Goal != nil && it.Branch != "" || f.goalOf(it) != nil
}

func pieceOf(goal *Item, task string) Piece {
	for _, p := range goal.Goal.Pieces {
		if p.Task == task {
			return p
		}
	}
	return Piece{}
}

// openGoalBranch makes a goal's branch and worktree, at the owner's Yes on
// its plan. Call with f.mu held.
func (f *Factory) openGoalBranch(it *Item) error {
	if !f.git || it.Branch != "" {
		return nil
	}
	r := it.Run
	base, err := f.startBase(it)
	if err != nil {
		return err
	}
	r.Base = base
	r.BaseCommit, _ = worktree.Head(f.Project, base)
	name := "rig-roll/goal-" + it.ID
	for n := 2; worktree.BranchExists(f.Project, name); n++ {
		name = fmt.Sprintf("rig-roll/goal-%s-%d", it.ID, n)
	}
	it.Branch, it.Work = name, taskWork(it.ID)
	if err := f.prepareWork(it); err != nil {
		it.Branch, it.Work = "", ""
		return err
	}
	return nil
}

// takeBase starts taking the owner's branch into the worktree of a fix
// piece whose goal clashed with it, for its Builder to resolve. Call with
// f.mu held.
func (f *Factory) takeBase(it, goal *Item) error {
	work, base := f.workOf(it), goal.Run.Base
	worktree.AbortMerge(work) // cut off before this was saved
	before, err := worktree.Head(work, "HEAD")
	if err != nil {
		return err
	}
	head, err := worktree.Head(f.Project, base)
	if err != nil {
		return err
	}
	files, err := worktree.BeginMerge(work, base)
	if err != nil || len(files) == 0 {
		return err // taken in cleanly: it is built as any piece
	}
	it.Run.Conflict = &ConflictFix{Target: base, Head: head, Files: files, Before: before, Phase: "build", When: "goalfix"}
	return nil
}

// mergePiece is the merge step of a piece: onto its goal's branch after a
// check that passed, one shared with the other pieces that wait for it
// (goalbatch.go). A clash sends it back to take in that branch; a failed
// check sends it back once, and then it stops. Called with f.mu held; it
// releases it.
func (f *Factory) mergePiece(it, goal *Item) (bool, error) {
	it.Run.Conflict = nil
	it.Summary = waitsOnto(goal.Branch)
	f.saveItem(it)
	w := &waitingPiece{it: it, goal: goal, gen: it.Gen, branch: it.Branch, done: make(chan struct{})}
	if pieceOf(goal, it.ID).NoCheck && f.goneWithoutCheck(w) {
		f.mu.Unlock()
		return w.goOn, w.err
	}
	if f.isClosed() || !f.piecesOn && !f.job(f.runPieces) {
		f.mu.Unlock()
		return false, nil // it runs again after the restart
	}
	f.piecesOn = true
	f.pieces = append(f.pieces, w)
	f.mu.Unlock()
	<-w.done
	return w.goOn, w.err
}

// landPiece puts a piece that runs no check of its own onto its goal's
// branch, unless it is there already. Call with f.mu held.
func (f *Factory) landPiece(it, goal *Item, there bool) (bool, error) {
	if !there {
		if err := f.prepareWork(goal); err != nil {
			return false, err
		}
		dir := f.workOf(goal)
		worktree.AbortMerge(dir)
		err := worktree.Merge(dir, it.Branch)
		var ce *worktree.ConflictError
		if errors.As(err, &ce) {
			return f.pieceClash(it, goal.Branch, ce.Files), nil
		}
		if err != nil {
			return false, err
		}
	}
	f.pieceOn(it, goal)
	return false, nil
}

// pieceOn ends a piece whose work is on its goal's branch. Call with f.mu
// held.
func (f *Factory) pieceOn(it, goal *Item) {
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("Put %s onto %s, the branch of %s.", it.Branch, goal.Branch, goal.ID), At: now()})
	it.Summary = "On the branch of its goal " + goal.ID + "."
	f.finish(it, EndOnGoal)
	f.dropWork(it)
	f.saveItem(it)
}

// pieceClash sends a piece back to take in its goal's branch. Call with
// f.mu held.
func (f *Factory) pieceClash(it *Item, onto string, files []string) bool {
	if f.sendBack(it, &worktree.ConflictError{Branch: it.Branch, Target: onto, Files: files}) {
		it.Run.Conflict.When = "goal"
		f.saveItem(it)
		return true
	}
	if f.pieceTrouble(it, "it still clashes with "+onto+" and rig-roll cannot send it back again") {
		return false
	}
	f.park(it, LaneStopped, "")
	it.Summary = "Stopped: it still clashes with " + onto + " and rig-roll cannot send it back again."
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: it.Summary, At: now()})
	f.saveItem(it)
	return false
}

// pieceFailed sends a piece whose check failed back to its worker once; the
// second time it stops and goes to the Lead (trouble.go). Call with f.mu held.
func (f *Factory) pieceFailed(it *Item, check *CheckResult) bool {
	r := it.Run
	impl := f.implementStage()
	r.Notes = append(r.Notes, fmt.Sprintf("rig-roll's check failed with your work merged into the goal's branch. Fix it.\n\n$ %s\n%s\n%s", check.Command, check.Error, strings.TrimSpace(check.Output)))
	r.PieceFails++
	f.advance(it, "work", impl.Name)
	it.Summary = "The check failed, so it goes back to its worker."
	again := r.PieceFails < 2
	if !again {
		r.PieceFails = 0 // Continue gives it one more round
		if f.pieceTrouble(it, fmt.Sprintf("rig-roll's check failed twice.\n$ %s\n%s\n%s", check.Command, check.Error, strings.TrimSpace(check.Output))) {
			return false
		}
		f.park(it, LaneStopped, "")
		it.Summary = "Stopped: rig-roll's check failed twice. Press Continue to have it tried again."
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: it.Summary, At: now()})
	f.saveItem(it)
	return again
}

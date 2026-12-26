package factory

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"rigroll/internal/worktree"
)

// The pieces of a goal that wait to go onto its branch share one check: when
// the check is free, all of them go into one trial copy (goalbranch.go has
// what happens to one piece). f.pieces is the queue, one runner takes it.

// waitingPiece is a piece at its merge step, until the runner answers it.
type waitingPiece struct {
	it, goal *Item
	gen      int
	branch   string
	done     chan struct{}
	goOn     bool
	err      error
	told     bool // its page says why its mark did not spare it the check
}

// changed says whether a waiting piece was stopped or moved. Call with f.mu
// held.
func (w *waitingPiece) changed() bool { return stoppedByHand(w.it) || w.it.Gen != w.gen }

// release ends a piece's wait with what its step returns.
func (w *waitingPiece) release(goOn bool, err error) {
	w.goOn, w.err = goOn, err
	close(w.done)
}

// goneWhileWaiting says whether a waiting piece was stopped or moved, or
// rig-roll is closing. Call with f.mu held.
func (f *Factory) goneWhileWaiting(w *waitingPiece) bool {
	return stoppedByHand(w.it) || f.isClosed() || f.moved(w.it, w.gen, "merge onto the goal's branch")
}

// runPieces serves the queue, goal by goal, the oldest waiting piece first.
func (f *Factory) runPieces() {
	for {
		f.mu.Lock()
		if len(f.pieces) == 0 || f.isClosed() {
			for _, w := range f.pieces {
				w.release(false, nil)
			}
			f.pieces, f.piecesOn = nil, false
			f.mu.Unlock()
			return
		}
		goal, command := f.pieces[0].goal, f.st.Config.Check
		var ids []string
		for _, w := range f.pieces {
			if w.goal == goal {
				ids = append(ids, w.it.ID)
			}
		}
		f.mu.Unlock()
		take := func() []*waitingPiece { return f.takePieces(goal) }
		f.checkJobs.Add(1) // a rebuild waits for the check too
		if command == "" {
			f.readyPieces(command, take())
		} else {
			f.tryPieces(goal, command, ids, take)
		}
		f.checkJobs.Add(-1)
	}
}

// takePieces takes every waiting piece of a goal off the queue, in the
// order of their ids. Called without f.mu.
func (f *Factory) takePieces(goal *Item) []*waitingPiece {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out, rest []*waitingPiece
	for _, w := range f.pieces {
		if w.goal == goal {
			out = append(out, w)
		} else {
			rest = append(rest, w)
		}
	}
	f.pieces = rest
	slices.SortFunc(out, func(a, b *waitingPiece) int { return cmp.Compare(idNum(a.it.ID), idNum(b.it.ID)) })
	return out
}

// requeue puts taken pieces back, first in line. Call with f.mu held.
func (f *Factory) requeue(group []*waitingPiece) {
	f.pieces = append(slices.Clone(group), f.pieces...)
}

// readyPieces commits what each piece left and ends those that need no
// check: stopped, nothing built, already on the branch, a fix piece or a
// marked one that changed only its own files (the goal's end checks them).
// With no check command that is every piece. It returns the others. Called
// without f.mu.
func (f *Factory) readyPieces(command string, group []*waitingPiece) (need []*waitingPiece) {
	for _, w := range group {
		it := w.it
		f.mu.Lock()
		if f.goneWhileWaiting(w) {
			w.release(false, nil)
			f.mu.Unlock()
			continue
		}
		work, branch, onto := f.workOf(it), w.branch, w.goal.Branch
		id, title := it.ID, it.Title
		p, baseCommit := pieceOf(w.goal, it.ID), it.Run.BaseCommit
		f.mu.Unlock()

		var tip string
		err := commitLoose(work, id, title)
		if err == nil {
			tip, err = worktree.Head(f.Project, branch)
		}
		nothing := err == nil && tip == baseCommit && !p.Fix
		in := err == nil && worktree.Contains(f.Project, onto, tip) // merged before a restart
		why := ""                                                   // why a marked piece takes the check after all
		if p.NoCheck && err == nil {
			why = f.outsideOwn(p.Files, onto, tip)
		}

		f.mu.Lock()
		switch {
		case f.goneWhileWaiting(w):
			w.release(false, nil)
		case err != nil:
			w.release(false, err)
		case nothing:
			if !f.junkPiece(it, w.goal) {
				it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: noCommits, At: now()})
				f.finish(it, EndNothingBuilt)
				f.dropWork(it)
				f.saveItem(it)
			}
			w.release(false, nil)
		case in || p.Fix || command == "":
			w.release(f.landPiece(it, w.goal, in))
		case p.NoCheck && why == "":
			w.release(f.landUnchecked(it, w.goal))
		default:
			if why != "" && !w.told {
				w.told = true
				it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: why, At: now()})
				f.saveItem(it)
			}
			need = append(need, w)
		}
		f.mu.Unlock()
	}
	return need
}

// tryPieces takes pieces once the check is free, merges them into a trial
// copy of their goal's branch and runs the check there once. A pass puts all
// of them on the branch. After a failure each is tried alone, and those left
// out by a clash are tried after the others. Called without f.mu.
func (f *Factory) tryPieces(goal *Item, command string, ids []string, take func() []*waitingPiece) {
	f.mu.Lock()
	onto := goal.Branch
	f.mu.Unlock()
	var need, in, out []*waitingPiece // out clashed in the trial copy
	var c *worktree.Candidate
	taken := false
	r := f.runCheckOn(ids, command, true, func(dir string) (string, []string, error) {
		taken = true
		need = f.readyPieces(command, take())
		if len(need) == 0 {
			return "", nil, errors.New("no piece needs the check")
		}
		var branches []string
		for _, w := range need {
			branches = append(branches, w.branch)
		}
		var err error
		if c, err = worktree.BuildCandidate(f.Project, dir, onto, branches); err != nil {
			return "", nil, fmt.Errorf("rig-roll could not build the trial copy for the check: %w", err)
		}
		var convs []string
		for _, w := range need {
			if slices.Contains(c.Clashed, w.branch) {
				out = append(out, w)
			} else {
				in = append(in, w)
				convs = append(convs, w.it.ID)
			}
		}
		if len(in) == 0 {
			return c.Commit, nil, errors.New("clash")
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, w := range need {
			words := waitsOnto(onto)
			if len(convs) > 1 && slices.Contains(in, w) {
				words += " " + togetherPrefix + strings.Join(others(convs, w.it.ID), ", ") + "."
			}
			if w.it.Summary != words && !w.changed() {
				w.it.Summary = words
				f.saveItem(w.it)
			}
		}
		return c.Commit, convs, nil
	})
	if !taken {
		need = take() // rig-roll closed before the check was free
	}

	byBranch := map[string]string{}
	for _, w := range in {
		byBranch[w.branch] = w.it.ID
	}
	alone, later := f.piecesChecked(goal, r, c, f.ownersOf(r, c, onto, byBranch), need, in, out)
	for _, w := range alone {
		f.tryPieces(goal, command, []string{w.it.ID}, func() []*waitingPiece { return []*waitingPiece{w} })
	}
	if len(later) > 0 {
		var ids []string
		for _, w := range later {
			ids = append(ids, w.it.ID)
		}
		f.tryPieces(goal, command, ids, func() []*waitingPiece { return later })
	}
}

// piecesChecked deals with what one check of pieces said. It returns those
// to try alone now, and those to try after them. owned are the results of
// the pieces whose own tests failed it (flaky.go). Called without f.mu.
func (f *Factory) piecesChecked(goal *Item, r *CheckResult, c *worktree.Candidate, owned map[string]*CheckResult, need, in, out []*waitingPiece) (alone, later []*waitingPiece) {
	if r != nil && r.OK && !f.waitResume() {
		r = nil // the team closes: the pieces are checked again after it
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(need) == 0 {
		return nil, nil
	}
	if r == nil { // a restart, or a move by hand that stopped the check
		if f.isClosed() {
			for _, w := range need {
				w.release(false, nil)
			}
		} else {
			f.requeue(need)
		}
		return nil, nil
	}
	if c != nil && len(in) == 0 { // each clashes with the goal's branch itself
		for _, w := range out {
			if f.goneWhileWaiting(w) {
				w.release(false, nil)
			} else {
				w.release(f.pieceClash(w.it, goal.Branch, nil), nil)
			}
		}
		return nil, nil
	}
	if c == nil {
		in = need // no trial copy: the check could not run for any of them
	}
	if r.OK {
		// What passed holds every piece of in: with one gone it counts no
		// longer.
		if slices.ContainsFunc(in, (*waitingPiece).changed) {
			f.requeue(need)
			return nil, nil
		}
		err := f.prepareWork(goal)
		if err == nil {
			err = f.moveOn(goal, c, in)
		}
		// A marked piece landed during the check and clashes with what
		// passed: the next trial copy finds which.
		var ce *worktree.ConflictError
		if errors.As(err, &ce) {
			f.requeue(need)
			return nil, nil
		}
		for _, w := range in {
			switch {
			case f.goneWhileWaiting(w): // only a restart now
				w.release(false, nil)
			case err != nil:
				w.release(false, err)
			default:
				w.it.Check = r
				f.pieceOn(w.it, goal)
				w.release(false, nil)
			}
		}
		return nil, out
	}
	if len(in) == 1 {
		w := in[0]
		if f.goneWhileWaiting(w) {
			w.release(false, nil)
		} else {
			w.it.Check = r
			w.release(f.pieceFailed(w.it, r), nil)
		}
		return nil, out
	}
	var ids []string
	for _, w := range in {
		ids = append(ids, w.it.ID)
	}
	why := fmt.Sprintf("failed (exit %d)", r.Code)
	if r.Error != "" {
		why = "did not give a result (" + strings.TrimSuffix(r.Error, ".") + ")"
	}
	for _, w := range in {
		if w.changed() {
			alone = append(alone, w) // released at its turn
			continue
		}
		if mine := owned[w.it.ID]; mine != nil { // back to its worker, not checked again
			w.it.Check = mine
			w.it.Blocks = append(w.it.Blocks, Block{Who: "rig-roll", To: "you", Text: mine.Note, At: now()})
			w.release(f.pieceFailed(w.it, mine), nil)
			continue
		}
		alone = append(alone, w)
		w.it.Blocks = append(w.it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("The shared check of %s %s. Each is checked on its own now, one at a time, so a failing one is found and the others still go onto %s.", strings.Join(ids, ", "), why, goal.Branch), At: now()})
		w.it.Summary = waitsOnto(goal.Branch)
		f.saveItem(w.it)
	}
	return alone, out
}

// waitsOnto is the line of a piece that waits to go onto its goal's branch.
func waitsOnto(branch string) string { return "Waits to go onto " + branch + "." }

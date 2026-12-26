package factory

// What a goal page says when fewer Workers are at work than the goal may
// have (T-326): the line under "n of m done", and what a piece whose Worker
// is done waits for.

// GoalHold is the line: At of Of Workers at work, and the piece that holds up
// the most others, when one does.
type GoalHold struct {
	At      int    `json:"at"`
	Of      int    `json:"of"`
	Waiting int    `json:"waiting,omitempty"` // the pieces that wait for ID
	ID      string `json:"id,omitempty"`
	Title   string `json:"title,omitempty"`
	Stands  string `json:"state,omitempty"` // ID's, or "asking"
}

// checkState is the state of a piece no copy is at work on: its check runs or
// waits, it waits to be merged, or it only waits. Call with f.mu held.
func (f *Factory) checkState(x *Item) string {
	if r := f.underCheck[x.ID]; r != nil && r.gens[x.ID] == x.Gen {
		if r.since == "" {
			return pieceCheckWait
		}
		return pieceChecking
	}
	switch {
	case x.Lane != LaneMerging:
		return pieceWaiting
	case f.st.Config.Check == "":
		return pieceMerging
	}
	return pieceCheckWait
}

// openPiece says whether a piece still has to be built.
func openPiece(p PieceView) bool { return p.Stands != pieceDone && p.Stands != pieceDropped }

// piecesBehind counts, for each open piece of a goal, the open pieces that
// wait for it, through others too, each once. v is the goal's view.
func piecesBehind(g *Goal, v *GoalView) []int {
	needed := map[string][]string{} // by key: the open pieces that need it
	for i, p := range g.Pieces {
		if openPiece(v.Pieces[i]) {
			for _, n := range p.Needs {
				needed[n] = append(needed[n], p.Key)
			}
		}
	}
	out := make([]int, len(g.Pieces))
	for i, p := range g.Pieces {
		if !openPiece(v.Pieces[i]) {
			continue
		}
		seen, todo := map[string]bool{p.Key: true}, []string{p.Key}
		for j := 0; j < len(todo); j++ {
			for _, k := range needed[todo[j]] {
				if !seen[k] {
					seen[k], todo = true, append(todo, k)
				}
			}
		}
		out[i] = len(todo) - 1
	}
	return out
}

// goalHold is the goal's line, or nil when there is nothing to say. v holds
// the goal's pieces, in the goal's order, and why it stands. Call with f.mu
// held.
func (f *Factory) goalHold(it *Item, v *GoalView) *GoalHold {
	st := f.implementStage()
	if st == nil || f.role(st.Worker) == nil || it.Run == nil || it.Run.Step != "goal" ||
		it.State == "done" || it.Lane == LaneDone || v.Stopped || v.Why != "" {
		return nil
	}
	h := &GoalHold{Of: min(it.Goal.Workers, f.mostOf(f.role(st.Worker)))}
	waits := false
	for i, p := range it.Goal.Pieces {
		if !openPiece(v.Pieces[i]) {
			continue
		}
		waits = waits || v.Pieces[i].Stands == pieceWaiting
		if x := f.find(p.Task); x != nil {
			if a := f.memberAtWork(x); a != nil && a.role == st.Worker {
				h.At++
			}
		}
	}
	if !waits || h.At >= h.Of {
		return nil
	}
	for i, n := range piecesBehind(it.Goal, v) {
		if n > h.Waiting {
			pv := v.Pieces[i]
			h.Waiting, h.ID, h.Title, h.Stands = n, pv.ID, pv.Title, pv.Stands
		}
	}
	// A piece whose copy asked does not wait for a worker.
	if x := f.find(h.ID); x != nil && h.Stands == pieceWaiting && f.holder(x.ID) != nil {
		if words, _ := askWait(x); words != "" {
			h.Stands = "asking"
		}
	}
	return h
}

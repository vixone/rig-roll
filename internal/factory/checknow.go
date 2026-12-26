package factory

// A team whose seats are all idle may still be at work: rig-roll runs a check
// or a merge. Its word and line say which (T-337).

import (
	"cmp"
	"fmt"
	"slices"
)

// Busy is what rig-roll itself is at while no member works.
type Busy struct {
	Kind  string `json:"kind"` // checking | merging | waiting
	Since string `json:"since"`
}

// setMerging marks a merge under way or over. Call with f.mu held.
func (f *Factory) setMerging(it *Item, on bool) {
	it.Merging = on
	if on {
		it.MergingSince = now()
	}
	f.changed()
}

// checkNow puts the check or merge rig-roll is at into the team's status,
// word and line, when no member works and no card waits on the owner. A
// running check goes first, then a merge, then a check that waits for its
// turn. Call with f.mu held.
func (f *Factory) checkNow(s *Summary) {
	if len(s.Waiting) > 0 || slices.ContainsFunc(s.Members, func(m MemberInfo) bool { return m.Status == "working" }) {
		return
	}
	var runs, merges, waits []*Item
	for _, it := range f.items {
		r := f.underCheck[it.ID]
		switch {
		case r != nil && r.gens[it.ID] == it.Gen && r.since != "":
			runs = append(runs, it)
		case r != nil && r.gens[it.ID] == it.Gen:
			waits = append(waits, it)
		case it.Merging:
			merges = append(merges, it)
		}
	}
	named, b := runs, Busy{Kind: "checking"}
	if len(named) == 0 {
		named, b.Kind = merges, "merging"
	}
	if len(named) == 0 && f.st.Pause == nil { // a paused team's check waits for Resume
		named, b.Kind = waits, "waiting"
	}
	if len(named) == 0 {
		return
	}
	slices.SortFunc(named, func(a, b *Item) int { return cmp.Compare(idNum(a.ID), idNum(b.ID)) })
	first := named[0]
	what := first.ID
	if len(named) > 1 {
		what += fmt.Sprintf(" and %d more", len(named)-1)
	}
	var word, line string
	switch b.Kind {
	case "checking":
		b.Since = f.underCheck[first.ID].since
		word, line = "Checking "+what, "rig-roll is checking "+what+"."
	case "merging":
		b.Since = first.MergingSince
		word, line = "Merging "+what, "rig-roll is merging "+what+"."
	default:
		b.Since = f.underCheck[first.ID].marked
		word, line = "Check waits: "+what, "The check of "+what+" waits for its turn."
	}
	s.Status, s.Pill, s.Activity = "working", word, line+" "+f.waitingFor(named)
	s.PillMember, s.PillItem, s.Busy = first.Member, first.ID, &b
}

// waitingFor says how many open tasks or pieces wait for those named: each
// that needs one of them, also through others, has a check that waits or is
// in line for the shared one, or merges after one of them. Call with f.mu
// held.
func (f *Factory) waitingFor(named []*Item) string {
	var ids []string
	for _, it := range named {
		ids = append(ids, it.ID)
	}
	open := func(x *Item) bool {
		return x.Kind == "conversation" && x.State != "done" && x.Lane != LaneBacklog && x.Lane != LaneStopped && !slices.Contains(ids, x.ID)
	}
	held := map[string]bool{}
	// Those that need a named one, then those that need one of these.
	behind := slices.Clone(ids)
	for i := 0; i < len(behind); i++ {
		for _, x := range f.items {
			if !held[x.ID] && open(x) && f.waitsOn(x, behind[i]) {
				held[x.ID], behind = true, append(behind, x.ID)
			}
		}
	}
	for _, x := range f.items {
		r := f.underCheck[x.ID]
		if open(x) && (r != nil && r.gens[x.ID] == x.Gen && r.since == "" || slices.Contains(ids, f.mergeAhead(x))) {
			held[x.ID] = true
		}
	}
	for _, w := range f.pieces {
		if open(w.it) {
			held[w.it.ID] = true
		}
	}
	if len(held) == 0 {
		return "No task waits for it."
	}
	one, many := "piece", "pieces"
	for id := range held {
		if !f.inGoal(f.items[id]) {
			one, many = "task", "tasks"
		}
	}
	verb := "wait"
	if len(held) == 1 {
		verb = "waits"
	}
	return fmt.Sprintf("%d %s %s for it.", len(held), plural2(len(held), one, many), verb)
}

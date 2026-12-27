package factory

import (
	"sort"
	"time"
)

// The line is a view, never a store: the tasks whose lane has rig-roll take
// them on, in the order of Item.Rank. So a task is in line because of the
// lane it is in, and no list can say otherwise. A task gets a rank at the
// end of the line when it enters an open lane without one, keeps it while it
// waits on the owner, and loses it when it is stopped, blocked, put in the
// Backlog or done (shift, lanes.go). Moving a task in line changes its own
// rank only.
//
// Two shorter lines read the same tasks: mergeLine, those at the merge, and
// roleLine, those whose stage waits for a free copy of a role.

// inLine says whether the engine may take a task on: it is in Waiting, a
// work lane, the Lead's lane or Merging, no card holds its run, and nothing
// drives it now. The caller holds f.mu.
func (f *Factory) inLine(it *Item) bool {
	if !isTask(it) || it.Run.Paused != "" || it.Run.Step == "done" || f.isActive(it.ID) {
		return false
	}
	switch it.Lane {
	case LaneWaiting, LaneLead, LaneMerging:
		return true
	}
	return workLane(it.Lane)
}

// byRank says whether a comes before b in line.
func byRank(a, b *Item) bool {
	if a.Rank != b.Rank {
		return a.Rank < b.Rank
	}
	return idNum(a.ID) < idNum(b.ID)
}

// line is the tasks in line, in their order. The caller holds f.mu.
func (f *Factory) line() []*Item {
	var out []*Item
	for _, it := range f.items {
		if f.inLine(it) {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return byRank(out[i], out[j]) })
	return out
}

// newLine is the part of the line the owner orders: the tasks that have not
// started. The caller holds f.mu.
func (f *Factory) newLine() []*Item {
	var out []*Item
	for _, it := range f.line() {
		if !started(it) {
			out = append(out, it)
		}
	}
	return out
}

func idsOf(items []*Item) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

// nextRank is the rank at the end of the line. The caller holds f.mu.
func (f *Factory) nextRank() float64 {
	last := 0.0
	for _, it := range f.items {
		last = max(last, it.Rank)
	}
	return last + 1
}

// placeAt gives a task the rank of place at in others, a part of the line
// without it. When there is no number left between two neighbours every
// rank is written anew first. The caller holds f.mu and saves the task.
func (f *Factory) placeAt(it *Item, others []*Item, at int) {
	if at >= len(others) {
		it.Rank = f.nextRank()
		return
	}
	for {
		low, high := 0.0, others[at].Rank
		if at > 0 {
			low = others[at-1].Rank
		}
		for _, x := range f.items { // a started task may stand between them
			if x != it && low < x.Rank && x.Rank < high {
				high = x.Rank
			}
		}
		if mid := low + (high-low)/2; low < mid && mid < high {
			it.Rank = mid
			return
		}
		var all []*Item
		for _, x := range f.items {
			if x.Rank > 0 && x != it {
				all = append(all, x)
			}
		}
		sort.Slice(all, func(i, j int) bool { return byRank(all[i], all[j]) })
		for i, x := range all {
			x.Rank = float64(i + 1)
			f.saveItem(x)
		}
	}
}

// mergeLine is the tasks at the merge step, in the order they merge: one
// whose merge card is open, or answered and not yet acted on, keeps its
// turn, and with it the tasks of its shared check; then by rank. The caller holds f.mu.
func (f *Factory) mergeLine() []*Item {
	var out []*Item
	for _, it := range f.items {
		if isTask(it) && it.Run.Step == "merge" && it.State != "done" && !handedIn(it) && !keptOnly(it) && f.goalOf(it) == nil && (it.Run.Paused == "" || it.Run.Paused == "decision") {
			out = append(out, it)
		}
	}
	open := map[string]bool{}
	for _, it := range out {
		if openMergeCard(it) == nil && !answered(lastKind(it, "merge")) {
			continue
		}
		open[it.ID] = true
		for _, x := range out {
			if len(it.Run.Together) > 1 && sameList(x.Run.Together, it.Run.Together) {
				open[x.ID] = true
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if open[a.ID] != open[b.ID] {
			return open[a.ID]
		}
		return byRank(a, b)
	})
	return out
}

// mergeFirst puts tasks at the front of the merge line, in their order, so
// the tasks of a shared check merge one after another. The merge line's own
// ranks are dealt out again, so no other line changes. The caller holds
// f.mu.
func (f *Factory) mergeFirst(ids []string) {
	line := f.mergeLine()
	var ranks []float64
	for _, it := range line {
		if it.Rank == 0 {
			it.Rank = f.nextRank()
		}
		ranks = append(ranks, it.Rank)
	}
	sort.Float64s(ranks)
	want := make([]*Item, 0, len(line))
	for _, id := range ids {
		for _, it := range line {
			if it.ID == id {
				want = append(want, it)
			}
		}
	}
	for _, it := range line {
		if !contains(ids, it.ID) {
			want = append(want, it)
		}
	}
	for i, it := range want {
		if it.Rank != ranks[i] {
			it.Rank = ranks[i]
			f.saveItem(it)
		}
	}
}

// lineKey names a task's wait for a copy of a role in f.lineAt.
func lineKey(role, id string) string { return role + "/" + id }

// waitsForRole says whether a task's stage waits for a copy of the role.
// The caller holds f.mu.
func (f *Factory) waitsForRole(role, id string) bool {
	it := f.items[id]
	return it != nil && !f.lineAt[lineKey(role, id)].IsZero() && workLane(it.Lane)
}

// roleLine is the tasks whose stage waits for a free copy of a role, first
// come first served: by when each came into its lane, then by when it asked
// for a copy. The caller holds f.mu.
func (f *Factory) roleLine(role string) []string {
	var out []string
	at := map[string]time.Time{}
	for id := range f.items {
		if f.waitsForRole(role, id) {
			out = append(out, id)
			at[id] = f.lineAt[lineKey(role, id)]
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := f.items[out[i]], f.items[out[j]]
		if a.LaneAt != b.LaneAt {
			return a.LaneAt < b.LaneAt
		}
		if !at[a.ID].Equal(at[b.ID]) {
			return at[a.ID].Before(at[b.ID])
		}
		return idNum(a.ID) < idNum(b.ID)
	})
	return out
}

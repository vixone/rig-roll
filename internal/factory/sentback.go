package factory

import (
	"slices"
	"strings"
	"time"
)

// Sent back (T-246): the moves log read for two things a figure says apart,
// how often a review's verdict and how often a clash with merged work sent a
// task back to an implement stage. A task the Lead or the owner sent back on
// their own counts as neither.

// sendBack is one move back that a figure counts.
type sendBack struct {
	task, at string
	clash    bool
}

// The words a move's reason starts with.
var (
	clashWhys = []string{"Fixing a clash with ", "Fixing a merge conflict in "}
	// A decision of the Lead's or the owner's: his judgment of the criteria,
	// the way he chose, a card he answered.
	decisionWhys = []string{"Sent back to ", "The Lead is choosing", "The Lead answered: ", "You answered: ", "Auto mode answered: "}
)

// One of routeAsks is in the reason of a move that put a route card; the first
// is in logs from before cards said what Yes does. The moves after it need not
// say who answered, so it counts anywhere on the way from the review.
var routeAsks = []string{"Where should the run go after ", routeNext, routeEnd}

func asksRoute(why string) bool {
	return slices.ContainsFunc(routeAsks, func(a string) bool { return strings.Contains(why, a) })
}

func startsWithOne(s string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(s, p) })
}

// sendBacks are the moves back of every task, each classed by the moves that
// led to it.
func sendBacks(lanes []teamLane, moves []MoveLine) []sendBack {
	review, implement := map[string]bool{}, map[string]bool{}
	for _, l := range lanes {
		switch l.Role {
		case "review", "verify":
			review[l.ID] = true
		case "implement":
			implement[l.ID] = true
		}
	}
	perTask := map[string][]MoveLine{}
	for _, l := range moves {
		if l.From != l.To { // else a note on the lane, not a move
			perTask[l.Task] = append(perTask[l.Task], l)
		}
	}
	var out []sendBack
	for task, ls := range perTask {
		slices.SortStableFunc(ls, func(a, b MoveLine) int { return strings.Compare(a.At, b.At) })
		for i, l := range ls {
			if !implement[l.To] {
				continue
			}
			clash := startsWithOne(l.Why, clashWhys)
			if clash || (l.Who == "rig-roll" || l.Who == "") && !startsWithOne(l.Why, decisionWhys) && fromReview(ls[:i+1], review) {
				out = append(out, sendBack{task: task, at: l.At, clash: clash})
			}
		}
	}
	return out
}

// fromReview says whether the last of a task's moves takes it out of a review:
// straight, after waiting on the Lead or the owner, or through the merge's lane
// and on at once (a clash fix the review did not approve; a merge that takes
// longer than that failed for a reason of its own).
func fromReview(ls []MoveLine, review map[string]bool) bool {
	i := len(ls) - 1
	if ls[i].From == LaneMerging {
		return i > 0 && review[ls[i-1].From] && ls[i-1].To == LaneMerging && atTime(ls[i].At).Sub(atTime(ls[i-1].At)) <= 5*time.Second
	}
	for ; !asksRoute(ls[i].Why); i-- {
		if i == 0 || ls[i].From != LaneLead && ls[i].From != LaneOwner && ls[i].From != LaneStopped {
			return review[ls[i].From]
		}
	}
	return false
}

// sentBackRows are the two figures over the send-backs made in the period; none
// in a team with no implement stage.
func sentBackRows(lanes []teamLane, moves []MoveLine, in func(string) bool) []FlowBack {
	if !slices.ContainsFunc(lanes, func(l teamLane) bool { return l.Role == "implement" }) {
		return []FlowBack{}
	}
	rows := []FlowBack{
		{Kind: "verdict", Name: "Sent back by the review's verdict"},
		{Kind: "clash", Name: "Sent back for a clash with merged work"},
	}
	count := []map[string]int{{}, {}}
	for _, b := range sendBacks(lanes, moves) {
		if !in(b.at) {
			continue
		}
		k := 0
		if b.clash {
			k = 1
		}
		rows[k].Count++
		count[k][b.task]++
	}
	for k := range rows {
		for id, n := range count[k] {
			if n > rows[k].Times || n == rows[k].Times && idNum(id) < idNum(rows[k].Worst) {
				rows[k].Worst, rows[k].Times = id, n
			}
		}
	}
	return rows
}

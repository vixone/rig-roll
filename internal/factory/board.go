package factory

import (
	"cmp"
	"slices"
	"time"
)

// The owner's board (lanes spec §8, build L5): one read of every task in
// its lane, and the lanes a move by hand may take each one to. The page
// keeps no copy of the lanes or of the table of moves: it draws what this
// says, and sends a move through MoveLaneByOwner.

// BoardLane is one column of the board, in the board's order.
type BoardLane struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is what the lane is for (teamlanes.go), Role the member who works
	// a work lane, Fold whether the board shows it folded at first.
	Kind string `json:"kind"`
	Role string `json:"role,omitempty"`
	Fold bool   `json:"fold,omitempty"`
	// Acts is who moves a task on from this lane, in a few words.
	Acts string `json:"acts,omitempty"`
	// Late is the age in minutes past which a card's age turns amber
	// (laneLimit, stale.go); 0 for none.
	Late int `json:"late,omitempty"`
}

// BoardCard is one task on the board.
type BoardCard struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// LaneID is the task's lane (only lanes.go sets Item.Lane).
	LaneID string `json:"lane"`
	Why    string `json:"why,omitempty"`
	// Owner is who acts next, as the owner reads it (Builder-2, the Lead's
	// name, You, rig-roll; Merged or Closed in Done). OwnerRole is the
	// member whose colour the page uses: a role's name, "you" or "".
	Owner     string `json:"owner"`
	OwnerRole string `json:"ownerRole,omitempty"`
	// Check says the task's check "waits" or "runs" beside its owner's work,
	// since CheckSince (atwork.go).
	Check      string `json:"check,omitempty"`
	CheckSince string `json:"checkSince,omitempty"`
	// Since is when the task came into its lane (RFC 3339).
	Since string `json:"since,omitempty"`
	// MayGo are the lanes a move by hand may take it to, by the table of moves.
	MayGo []string `json:"mayGo"`
	// ForYou: a card of the task waits on the owner.
	ForYou bool `json:"forYou,omitempty"`
	// Needs are the tasks it needs, each with where it is; none in Done.
	Needs []Need `json:"needs,omitempty"`
	// Held is the task whose merge goes before this one's (needs.go).
	Held *Held `json:"held,omitempty"`
	// Schedule is the schedule that opened the task.
	Schedule string `json:"schedule,omitempty"`
	// In the Backlog: when its request was written, and how many tasks were
	// merged since (stale.go).
	Written string `json:"written,omitempty"`
	Merges  int    `json:"merges,omitempty"`
	// Goal is what a goal shows of its pieces, which have no card (goalview.go).
	Goal *GoalView `json:"goal,omitempty"`
}

// Board is the whole board.
type Board struct {
	Lanes []BoardLane  `json:"lanes"`
	Tasks []*BoardCard `json:"tasks"`
}

// boardNames are the board's own words for a lane where the owner reads
// them differently from the Lead: the board is the owner's page.
var boardNames = map[string]string{LaneOwner: "Waiting on you", LaneBlocked: "Blocked"}

// boardName is a lane's name on the board. Call with f.mu held.
func (f *Factory) boardName(l string) string {
	if n := boardNames[l]; n != "" {
		return n
	}
	return f.laneName(l)
}

// Board is every task with a lane, newest move first, and the lanes in
// their order.
func (f *Factory) Board() Board {
	f.mu.Lock()
	defer f.mu.Unlock()
	b := Board{Tasks: []*BoardCard{}}
	for _, l := range f.lanes() {
		if l.ID == LaneHanded && !f.anyHanded() {
			continue
		}
		bl := BoardLane{ID: l.ID, Name: f.boardName(l.ID), Kind: l.Kind, Role: l.Worker, Fold: l.Kind == kindEnd || l.ID == LaneBacklog, Acts: f.laneActs(l)}
		bl.Late = int(laneLimit(l) / time.Minute)
		b.Lanes = append(b.Lanes, bl)
	}
	for _, it := range f.items {
		if it.Kind != "conversation" || it.Lane == "" || f.inGoal(it) {
			continue
		}
		c := &BoardCard{ID: it.ID, Schedule: it.Schedule, Title: it.Title, LaneID: it.Lane, Why: it.LaneWhy, Since: it.LaneAt, MayGo: []string{}}
		if it.Kept != nil {
			c.Why = keptPrefix + it.Kept.Why // also while a card on it is open
		}
		if it.Lane == LaneHanded && it.Away != nil {
			c.Why = awayWords(it.Away) // how far it is there
		}
		c.Owner, c.OwnerRole = f.boardOwner(it)
		if a := f.atWorkOf(it); a != nil && a.Check != "" {
			c.Check, c.CheckSince = a.Check, a.Since
		}
		for _, l := range f.movesFrom(it.Lane) {
			if l == LaneBacklog && it.Lane == LaneWaiting && (!unstarted(it) || f.isActive(it.ID)) {
				continue // handMove refuses a task that has started
			}
			if l == LaneHanded || it.Lane == LaneHanded && !outOfHanded(l) {
				continue // only a hand-over puts a task there
			}
			c.MayGo = append(c.MayGo, l)
		}
		if line, _ := f.waitsOnCommand(it.ID); line != "" {
			c.Why = line
		}
		c.Goal = f.goalView(it)
		c.ForYou = it.Lane != LaneDone && it.Lane != LaneStopped && (it.ownerPending() != nil || c.Goal != nil && c.Goal.Ask)
		if it.Lane == LaneBacklog && it.Run != nil {
			c.Written, c.Merges = writtenAt(it), len(f.mergedSince(it))
		}
		if it.Lane != LaneDone {
			c.Needs = f.needsOf(it)
		}
		c.Held = f.heldOf(it)
		b.Tasks = append(b.Tasks, c)
	}
	slices.SortFunc(b.Tasks, func(x, y *BoardCard) int {
		return cmp.Or(cmp.Compare(y.Since, x.Since), cmp.Compare(idNum(y.ID), idNum(x.ID)))
	})
	return b
}

// boardOwner is who acts next on a task, in words, and whose colour it
// is. Call with f.mu held.
func (f *Factory) boardOwner(it *Item) (string, string) {
	if it.Lane == LaneBacklog {
		return laneActs[LaneBacklog], ""
	}
	if a := f.atWorkOf(it); a != nil { // the same name as the task's tag
		if a.role == "" {
			return "rig-roll", ""
		}
		return a.Name, a.role
	}
	o := f.ownerOf(it, it.Lane)
	switch o {
	case "":
		if it.Lane == LaneDone {
			if it.Ended == EndMerged {
				return "Merged", ""
			}
			if it.Ended == EndKept {
				return "Not merged", ""
			}
			if it.Ended == endOnGoal {
				return "On the goal's branch", ""
			}
			return "Closed", ""
		}
		return "rig-roll", ""
	case "you":
		return "You", "you"
	case "rig-roll":
		return "rig-roll", ""
	}
	if m := f.copyNamed(o); m != nil && m.Name != o {
		return f.workerLabel(m), m.Name
	}
	if m := f.member(o); m != nil {
		return m.displayName(), m.Name
	}
	return o, ""
}

var laneActs = map[string]string{
	LaneBacklog: "You or the Lead",
	LaneWaiting: "rig-roll starts it", LaneBlocked: "rig-roll, after a merge", LaneOwner: "You", LaneHanded: "The other team",
	LaneMerging: "rig-roll, then you", LaneDone: "Merged or closed", LaneStopped: "By you or the Lead",
}

// laneActs is who moves a task on from a lane: in a work lane the role of
// its stage. Call with f.mu held.
func (f *Factory) laneActs(l teamLane) string {
	who := l.Worker
	switch {
	case l.ID == LaneLead:
		who = f.def.Foreman
	case l.ID == LaneMerging && f.st.Config.Auto:
		// In auto mode a merge that stops moving is the Lead's (T-127).
		return f.named("rig-roll, then the Lead")
	case l.Kind != kindWork:
		return f.named(laneActs[l.ID])
	}
	if who == f.def.Foreman && f.leadWorks() {
		return f.memberName(who) // one agent, called by its name: "Solo"
	}
	return "The " + f.memberName(who)
}

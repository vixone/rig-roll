package factory

import (
	"cmp"
	"fmt"
	"strings"
)

// The goal view: a goal is one card and one row on the page, and its pieces
// stand inside it. This is all the page is told of it, on the goal's line
// (ItemSummary.Goal) and on its Board card.

// GoalView is how far a goal is, what it cost and where each piece stands.
type GoalView struct {
	Done  int     `json:"done"`
	Total int     `json:"total"` // without the dropped pieces
	Spent float64 `json:"spent"` // all that was spent on the goal
	Cap   float64 `json:"cap"`
	// Why says why the goal stands, waits or goes slowly, or is empty.
	Why string `json:"why,omitempty"`
	// Ask: a card of the goal or of a piece waits on the owner.
	Ask     bool `json:"ask,omitempty"`
	Stopped bool `json:"stopped,omitempty"`
	// GoalLane is the goal's, for a piece's way to its card.
	GoalLane string      `json:"lane"`
	Pieces   []PieceView `json:"pieces"`
	// Hold says why fewer Workers are at work than it may have (goalhold.go).
	Hold *GoalHold `json:"hold,omitempty"`
}

// The states of a piece in the goal view.
const (
	pieceWaiting = "waiting"
	pieceWorking = "working"
	pieceDone    = "done"
	pieceTrouble = "trouble"
	pieceDropped = "dropped"
	// No copy is at work on these: rig-roll checks or merges the piece.
	pieceCheckWait = "checkwait"
	pieceChecking  = "checking"
	pieceMerging   = "merging"
)

// PieceView is one piece. ID is its task, empty before the owner's Yes.
// Needs are the pieces it needs, by task, or by key before they are tasks.
type PieceView struct {
	Key    string   `json:"key"`
	ID     string   `json:"id,omitempty"`
	Title  string   `json:"title"`
	Stands string   `json:"state"`
	Worker string   `json:"worker,omitempty"`
	Needs  []string `json:"needs,omitempty"`
	Cost   float64  `json:"cost,omitempty"` // over every try
}

// goalView is a goal with its pieces, or nil for any other item. Call with
// f.mu held.
func (f *Factory) goalView(it *Item) *GoalView {
	g := it.Goal
	if g == nil || len(g.Pieces) == 0 {
		return nil
	}
	v := &GoalView{Spent: cents(it.GoalSpent), Cap: g.Cap, GoalLane: it.Lane, Stopped: it.Lane == LaneStopped, Pieces: []PieceView{}}
	ids := map[string]string{}
	for _, p := range g.Pieces {
		ids[p.Key] = cmp.Or(p.Task, p.Key)
	}
	asked := ""
	for _, p := range g.Pieces {
		pv := PieceView{Key: p.Key, ID: p.Task, Title: p.Title}
		for _, n := range p.Needs {
			pv.Needs = append(pv.Needs, cmp.Or(ids[n], n))
		}
		var x *Item
		if p.Task != "" {
			x = f.find(p.Task)
		}
		if x != nil {
			pv.Cost, pv.Worker = cents(x.PieceSpent), f.pieceWorker(x)
			// A task's title is clipped: the piece's own is whole, unless it
			// was renamed.
			if renamed(x.Title, p.Title) {
				pv.Title = x.Title
			}
			if d := x.ownerPending(); d != nil && asked == "" && x.Lane != LaneDone && x.Lane != LaneStopped {
				asked = fmt.Sprintf("%s waits on you: %s", x.ID, ClipRunes(firstLine(d.Question), 300))
			}
		}
		pv.Stands = f.pieceState(it, p, x)
		if pv.Stands == pieceCheckWait || pv.Stands == pieceChecking || pv.Stands == pieceMerging {
			pv.Worker = ""
		}
		if pv.Stands != pieceDropped {
			v.Total++
		}
		if pv.Stands == pieceDone {
			v.Done++
		}
		v.Pieces = append(v.Pieces, pv)
	}
	// What the owner can act on comes first. A cap card asks in other words
	// than the line that says why nothing starts, so that line is taken.
	own := it.ownerPending()
	v.Ask = own != nil || asked != ""
	limit := f.limitWords(it)
	switch {
	case own != nil && (own.Kind != "cap" || limit == ""):
		v.Why = strings.TrimSpace(own.Question)
	case asked != "":
		v.Why = asked
	default:
		v.Why = limit
	}
	v.Hold = f.goalHold(it, v)
	return v
}

// pieceState is the state a piece is shown in; x is its task, or nil.
func (f *Factory) pieceState(goal *Item, p Piece, x *Item) string {
	switch {
	case p.Dropped:
		return pieceDropped
	case x == nil:
		return pieceWaiting
	case x.Ended == EndOnGoal || f.needMet(x):
		return pieceDone
	// A piece stopped with its goal only waits for Continue.
	case f.openTrouble(goal.Goal, p) || x.Lane == LaneStopped && goal.Lane != LaneStopped || x.Lane == LaneDone || f.stuckOf(x):
		return pieceTrouble
	case f.memberAtWork(x) != nil:
		return pieceWorking
	}
	return f.checkState(x)
}

// pieceWorker names who builds a piece, or built it last. Call with f.mu
// held.
func (f *Factory) pieceWorker(x *Item) string {
	if m := f.holder(x.ID); m != nil {
		return f.workerLabel(m)
	}
	st := f.implementStage()
	if st == nil || x.Run == nil {
		return ""
	}
	name := x.Run.Members[st.Worker]
	for i := len(x.Run.Log) - 1; name == "" && i >= 0; i-- {
		if l := x.Run.Log[i]; l.Member == st.Worker {
			name = cmp.Or(l.Copy, l.Member)
		}
	}
	if m := f.copyNamed(name); m != nil {
		return f.workerLabel(m)
	}
	// A copy that has stopped since is named as it was: Builder-8.
	if r := f.role(st.Worker); name != "" && r != nil && len(r.copies) > 0 {
		return r.copies[0].displayName() + strings.TrimPrefix(name, st.Worker)
	}
	return name
}

// inGoal says whether a task is a piece that stands inside its goal, so it
// has no card, row or count of its own. Call with f.mu held.
func (f *Factory) inGoal(it *Item) bool { return it.PartOf != "" && f.find(it.PartOf) != nil }

// tellGoal sends the page a goal's line again after one of its pieces
// changed. Call with f.mu held.
func (f *Factory) tellGoal(it *Item) {
	if g := f.items[it.PartOf]; it.PartOf != "" && g != nil {
		f.tellItem(g)
	}
}

// archivedPieces counts the pieces of goals in the archive, which no count
// of the tasks holds. Only a team with goals reads its archive for this.
func (f *Factory) archivedPieces() (n int) {
	if !f.def.Goals {
		return 0
	}
	for _, id := range f.archivedIDs() {
		if it := f.readArchived(id); it != nil && it.PartOf != "" {
			n++
		}
	}
	return n
}

// Older is the page's list of archived tasks: Archived without the pieces of
// goals, except the one whose id is typed.
func (f *Factory) Older(words string, limit int) ([]*ItemSummary, int) {
	id := strings.TrimSpace(words)
	return f.archivedList(words, limit, func(it *Item) bool { return it.PartOf == "" || strings.EqualFold(id, it.ID) })
}

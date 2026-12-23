package factory

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// Lanes (docs/superpowers/specs/2026-12-22-lanes-design.md). Every task sits
// in exactly one lane with one owner, saved in Item.Lane: the one store of
// where a task is. This file is the only code that sets it, and the only
// code that sets what hangs on it: the run's Step, Run.Paused, a task's
// State and Item.Rank, its place in line. A move writes the lane first; the
// others follow from it.
//
// The engine moves a task with advance (a step of its run), seatCard (a
// card of the run was raised, answered or changed hands), park (stopped,
// blocked, done) and resume; the owner or the Lead with moveByHand. All of
// them check the pair against one table, raise Item.Gen, and write one line
// to the moves log, .rig-roll/logs/moves-<month>.jsonl. The lists (the line,
// the merge line, task_list, the page, Team size) are views over the lanes:
// line, mergeLine, places.

// The lanes, in the board's order.
const (
	LaneBacklog   = "backlog"
	LaneWaiting   = "waiting"
	LaneBlocked   = "blocked"
	LanePlanning  = "planning"
	LaneBuilding  = "building"
	LaneReviewing = "reviewing"
	LaneLead      = "lead"
	LaneOwner     = "owner"
	LaneMerging   = "merging"
	LaneDone      = "done"
	LaneStopped   = "stopped"
)

// Lanes are every lane, in the board's order.
var Lanes = []string{LaneBacklog, LaneWaiting, LaneBlocked, LanePlanning, LaneBuilding, LaneReviewing, LaneLead, LaneOwner, LaneMerging, LaneDone, LaneStopped}

var laneNames = map[string]string{
	LaneBacklog: "Backlog", LaneWaiting: "Waiting to start", LaneBlocked: "Blocked by another task", LanePlanning: "Planning",
	LaneBuilding: "Building", LaneReviewing: "Reviewing", LaneLead: "Waiting on the Lead",
	LaneOwner: "Waiting on the owner", LaneMerging: "Merging and check", LaneDone: "Done", LaneStopped: "Stopped",
}

// LaneName is a lane in words.
func LaneName(l string) string {
	if n := laneNames[l]; n != "" {
		return n
	}
	return l
}

var workLanes = []string{LanePlanning, LaneBuilding, LaneReviewing}

// laneMoves is the table of allowed moves (§3, with the additions of §9 n).
// Done has none: a finished task stays finished, and more work on it is a
// new task (T-100). Stopped may still go back to Waiting. Backlog (T-147,
// flow design §6) is only entered and left by hand: from Waiting while
// nothing has started (handMove), and from Stopped.
var laneMoves = map[string][]string{
	LaneBacklog:   {LaneWaiting, LaneDone},
	LaneWaiting:   {LaneBacklog, LaneBlocked, LanePlanning, LaneBuilding, LaneReviewing, LaneLead, LaneOwner, LaneStopped},
	LaneBlocked:   {LaneWaiting, LaneOwner, LaneStopped},
	LanePlanning:  {LaneBuilding, LaneReviewing, LaneLead, LaneOwner, LaneMerging, LaneStopped},
	LaneBuilding:  {LanePlanning, LaneReviewing, LaneLead, LaneOwner, LaneMerging, LaneStopped},
	LaneReviewing: {LanePlanning, LaneBuilding, LaneLead, LaneOwner, LaneMerging, LaneStopped},
	LaneLead:      {LanePlanning, LaneBuilding, LaneReviewing, LaneOwner, LaneMerging, LaneDone, LaneStopped},
	LaneOwner:     {LanePlanning, LaneBuilding, LaneReviewing, LaneLead, LaneMerging, LaneWaiting, LaneStopped},
	LaneMerging:   {LanePlanning, LaneBuilding, LaneReviewing, LaneLead, LaneOwner, LaneDone, LaneStopped},
	LaneStopped:   {LaneBacklog, LaneWaiting, LaneBlocked, LanePlanning, LaneBuilding, LaneReviewing, LaneLead, LaneOwner, LaneMerging, LaneDone},
	LaneDone:      {},
}

// laneAllowed says whether the table allows a move. A lane to itself is no
// move.
func laneAllowed(from, to string) bool {
	if from == to {
		return false
	}
	return inList(laneMoves[from], to)
}

func workLane(l string) bool { return inList(workLanes, l) }

func isLane(l string) bool { return laneNames[l] != "" }

// runKinds are the cards that pause a run and hold its place: the card is
// the task's lane (owner, lead or merging). A member's question (ask), a
// link card and the talk card are beside the run.
var runKinds = map[string]bool{"gate": true, "limit": true, "route": true, "merge": true, "spend": true, "hand": true, "lane": true}

// runCard is the open card that holds the run, or nil.
func runCard(it *Item) *Decision {
	for i := len(it.Decisions) - 1; i >= 0; i-- {
		if d := it.Decisions[i]; runKinds[d.Kind] && d.Answer == "" && !d.Withdrawn {
			return d
		}
	}
	return nil
}

// laneOfStage is the work lane of a stage: by its role, Planning for spec
// and triage, Reviewing for review and verify, Waiting on the Lead for the
// Lead's own stage, Building for the rest. Call with f.mu held.
func (f *Factory) laneOfStage(name string) string {
	s := f.stageOf(name)
	if s == nil {
		return LaneBuilding
	}
	if s.Worker == f.def.Foreman {
		return LaneLead
	}
	kind := ""
	if m := f.member(s.Worker); m != nil {
		kind = m.Kind
	}
	switch kind {
	case "spec", "triage":
		return LanePlanning
	case "review", "verify":
		return LaneReviewing
	}
	return LaneBuilding
}

// routeAsks says whether the route step after stage asks the Lead (or a card). Call
// with f.mu held.
func (f *Factory) routeAsks(it *Item, stage string) bool {
	r := it.Run
	if r.Declined || r.Route == "small" && stage != "" {
		return false
	}
	edges := f.def.Blueprint.Root.Start
	if stage != "" {
		s := f.stageOf(stage)
		if s == nil {
			return false
		}
		edges = s.To
	}
	if d := lastKind(it, "route"); d != nil && d.Answer != "" && !d.Used {
		return false
	}
	return conditional(edges)
}

// cardLane is the lane an open card of the run puts its task in.
func cardLane(c *Decision) string {
	switch {
	case c.Failed:
		return LaneMerging // git refused the merge: it stays in Merging, whoever holds the card (mergefail.go)
	case c.To == "lead":
		return LaneLead // held for the Lead in auto mode (cardturn.go)
	case c.Kind == "merge":
		return LaneMerging
	}
	return LaneOwner
}

// laneOfStep is the lane a step of the run is worked in. Steps that pass on
// at once (restart, a route with one way) keep the lane the task is in. Call
// with f.mu held.
func (f *Factory) laneOfStep(it *Item, step, stage string) string {
	r := it.Run
	keep := func(def string) string {
		switch it.Lane {
		case LaneWaiting, LanePlanning, LaneBuilding, LaneReviewing, LaneLead, LaneMerging:
			return it.Lane
		}
		return def
	}
	switch step {
	case "start":
		return LaneWaiting
	case "restart":
		return keep(LaneWaiting)
	case "size", "report":
		return LaneLead
	case "gates":
		if r.Conflict != nil {
			return keep(LaneMerging)
		}
		if s := f.stageOf(stage); s != nil && r.Gate < len(s.Gates) && !f.st.Config.Auto {
			return LaneLead
		}
		return keep(LaneLead)
	case "route":
		if f.routeAsks(it, stage) {
			return LaneLead
		}
		return keep(LaneLead)
	case "conflict", "merge":
		return LaneMerging
	case "work":
		return f.laneOfStage(stage)
	case "done":
		return LaneDone
	}
	return keep(LaneOwner)
}

// laneMeant is the lane a task that is not parked belongs in: the one of
// its run's open card, else the one of its step. Call with f.mu held.
func (f *Factory) laneMeant(it *Item) string {
	if c := runCard(it); c != nil {
		return cardLane(c)
	}
	return f.laneOfStep(it, it.Run.Step, it.Run.Stage)
}

// parked says whether a lane holds a task whose run stands still until
// someone, or a merge, moves it out.
func parked(lane string) bool {
	switch lane {
	case LaneBacklog, LaneBlocked, LaneStopped, LaneDone:
		return true
	}
	return false
}

// isTask says whether an item is a task with a run: the items that have a
// lane.
func isTask(it *Item) bool {
	return it != nil && it.Kind == "conversation" && it.Run != nil
}

// goLane makes one move of rig-roll's own, when the lane differs. The line
// in the moves log is written with the task (saveItem), with the task's
// words by then as its reason. Call with f.mu held; the caller saves.
func (f *Factory) goLane(it *Item, to string) {
	from := it.Lane
	switch {
	case !isTask(it) || to == from:
	case from == "" || laneAllowed(from, to):
		f.shift(it, to, "rig-roll", "")
	case to == LaneDone && laneAllowed(from, LaneStopped):
		// A close from a lane that cannot end at once goes through Stopped.
		f.shift(it, LaneStopped, "rig-roll", "Stopped on the way to being closed.")
		f.shift(it, LaneDone, "rig-roll", "")
	default:
		f.logMove(MoveLine{Task: it.ID, From: from, To: to, Who: "rig-roll", Why: "Refused: the table has no move from " + from + " to " + to + ". " + firstLine(it.Summary), Gen: it.Gen, Refused: true})
	}
}

// advance takes a run to a step (and stage): the task's lane first, then
// the run's bookmark in it. A task that comes to the merge goes to the end
// of the line, so merges go in the order the tasks got there. Call with
// f.mu held; the caller saves.
func (f *Factory) advance(it *Item, step, stage string) {
	r := it.Run
	r.Gate = 0
	f.goLane(it, f.laneOfStep(it, step, stage))
	if step == "merge" && r.Step != "merge" {
		it.Rank = f.nextRank()
	}
	r.Step, r.Stage = step, stage
	if step != "gates" {
		r.WorkItem = ""
	}
	f.derive(it)
}

// finish ends a run: how is one of the End* words, or "" where there is
// nothing to merge. Call with f.mu held; the caller saves.
func (f *Factory) finish(it *Item, how string) {
	it.Ended = how
	f.goLane(it, LaneDone)
	it.Run.Step = "done"
	f.derive(it)
}

// seatCard moves a task after a card of its run was raised, answered, held
// for the Lead or handed on: to the card's lane, or back to its step's. Call
// with f.mu held; the caller saves.
func (f *Factory) seatCard(it *Item) {
	if isTask(it) && it.Lane != "" && !parked(it.Lane) {
		f.goLane(it, f.laneMeant(it))
	}
	f.derive(it)
}

// park puts a task where its run stands still: stopped, blocked or done.
// ended is how it ended, or "" for a stop its Continue mends. Call with
// f.mu held; the caller saves.
func (f *Factory) park(it *Item, lane, ended string) {
	it.Ended = ended
	f.goLane(it, lane)
	f.derive(it)
}

// resume takes a task out of Stopped, to the lane its run goes on in. One
// that was stopped while blocked is blocked again while a task it needs is
// not merged; resume says so with false. Call with f.mu held; the caller
// saves.
func (f *Factory) resume(it *Item) bool {
	it.Ended = ""
	f.st.Config.StoppedOn = "" // at the spend limit that asks again
	to := f.laneMeant(it)
	if it.Lane == LaneStopped && it.LanePrev == LaneBlocked && len(it.Needs) > 0 && !f.needsMet(it) {
		to = LaneBlocked
	}
	f.goLane(it, to)
	f.derive(it)
	return to != LaneBlocked
}

// derive sets the fields older readers and the page know a task's place by,
// Run.Paused and State, from its lane, how it ended and its open cards.
// Nothing else sets them. Call with f.mu held.
func (f *Factory) derive(it *Item) {
	if !isTask(it) || it.Lane == "" {
		return
	}
	paused, state := "", "open"
	switch it.Lane {
	case LaneBacklog, LaneBlocked:
		paused = it.Lane
	case LaneStopped:
		paused = "stopped"
		if it.Ended == EndClosed {
			paused = "closed"
		}
		if it.Ended != "" {
			state = "done" // stopped by hand or closed, not by a fault
		}
	case LaneDone:
		state = "done"
		if it.Ended == EndClosed {
			paused = "closed"
		}
	case LaneOwner:
		paused = "decision"
	default:
		if runCard(it) != nil {
			paused = "decision"
		}
	}
	if state != "done" && it.Lane != LaneBacklog && it.pending() != nil {
		state = "waiting"
	}
	it.Run.Paused, it.State = paused, state
}

// setState sets the state of a team or work item, which has no lane. A
// task's state follows its lane.
func (f *Factory) setState(it *Item, state string) {
	if isTask(it) {
		f.derive(it)
		return
	}
	if state != "done" && it.pending() != nil {
		state = "waiting"
	}
	it.State = state
}

// holder is the copy that works a stage of the task now, or nil. Call with
// f.mu held.
func (f *Factory) holder(id string) *Member {
	var names []string
	for c, t := range f.busy {
		if t == id {
			names = append(names, c)
		}
	}
	sort.Strings(names)
	for _, c := range names {
		if m := f.copyNamed(c); m != nil && m.Name != f.def.Foreman {
			return m
		}
	}
	return nil
}

// ownerOf is who acts next in a lane. Call with f.mu held.
func (f *Factory) ownerOf(it *Item, lane string) string {
	switch lane {
	case LanePlanning, LaneBuilding, LaneReviewing:
		switch _, who := askWait(it); who {
		case "lead":
			return f.def.Foreman
		case "you":
			return "you"
		}
		if m := f.holder(it.ID); m != nil {
			return m.Copy
		}
		if it.Run == nil {
			return ""
		}
		if s := f.stageOf(it.Run.Stage); s != nil {
			return s.Worker
		}
		return ""
	case LaneLead:
		return f.def.Foreman
	case LaneOwner, LaneStopped:
		return "you"
	case LaneDone, LaneBacklog:
		return ""
	}
	return "rig-roll"
}

// MoveLine is one line of the moves log (logs.go).
type MoveLine struct {
	At      string `json:"at"`
	Task    string `json:"task"`
	From    string `json:"from"`
	To      string `json:"to"`
	Who     string `json:"who"`
	Why     string `json:"why"`
	Gen     int    `json:"gen"`
	Refused bool   `json:"refused,omitempty"`
}

// logMove appends one line to the moves log of its month. Call with f.mu held.
func (f *Factory) logMove(l MoveLine) {
	if it := f.items[l.Task]; it != nil && len(it.moves) > 0 {
		f.writeMoves(it) // its earlier moves come first
	}
	f.appendMove(l)
}

func (f *Factory) appendMove(l MoveLine) {
	if l.At == "" {
		l.At = now()
	}
	if l.Refused && l.Who == "rig-roll" {
		f.laneRefused = append(f.laneRefused, l)
	}
	if f.shut || f.dir == "" {
		return
	}
	if err := store.Append(f.movesPath(l.At), l); err != nil {
		f.log.add(Event{Kind: "error", Text: "The moves log could not be written: " + err.Error()})
	}
}

// writeMoves writes the lines of a task's moves since it was last saved.
// Call with f.mu held.
func (f *Factory) writeMoves(it *Item) {
	lines := it.moves
	it.moves = nil
	why := firstLine(it.Summary)
	if why == "" && it.Run != nil {
		why = "The run went on to " + it.Run.Step + "."
	}
	for _, l := range lines {
		if l.Why == "" {
			l.Why = clip(why, 300)
		}
		f.appendMove(l)
	}
}

// shift puts a task in a lane: the one place that sets Lane. The caller
// has checked the table, holds f.mu and saves the item, which writes the
// line of the move; why "" takes the task's words then.
func (f *Factory) shift(it *Item, to, who, why string) {
	from := it.Lane
	if from == LaneBacklog {
		it.Parked += ageOf(it.LaneAt, time.Now())
		it.Kept = nil
	}
	it.Lane, it.LaneWhy, it.LaneAt = to, clip(why, 300), now()
	switch to {
	case LaneBacklog, LaneBlocked, LaneStopped, LaneDone:
		it.Rank = 0 // out of the line
	default: // in the owner's lane it keeps its place for the answer
		if it.Rank == 0 {
			it.Rank = f.nextRank()
		}
	}
	it.LaneOwner = f.ownerOf(it, to)
	it.Gen++
	it.Repairs = 0
	it.MergeIdle, it.MergeRepaired, it.MergeTried = "", "", ""
	if to == LaneStopped && from != "" && from != LaneStopped {
		it.LanePrev = from
	}
	stampCard(it)
	if from == "" {
		from = "old"
	}
	it.moves = append(it.moves, MoveLine{At: it.LaneAt, Task: it.ID, From: from, To: to, Who: who, Why: it.LaneWhy, Gen: it.Gen})
	f.derive(it)
	f.wakeEngine() // a move may free a place for a new task
	f.wakeScale()  // and the line may be held at a highest now
	if f.needed(it.ID) {
		id := it.ID
		f.job(func() { f.needsMoved(id) })
	}
	if to == LaneDone {
		// Notes that waited for this task end with it.
		id := it.ID
		f.job(func() { f.notesEnded(id) })
	}
}

// stampCard notes on the run's open card the count it belongs to, so an
// answer from before a later move is known (rule b).
func stampCard(it *Item) {
	if c := runCard(it); c != nil && c.Gen == 0 {
		c.Gen = it.Gen
	}
}

// refresh brings what a task says about its place up to date before it is
// saved: the derived fields, who acts next and why it is there. Call with
// f.mu held.
func (f *Factory) refresh(it *Item) {
	if !isTask(it) {
		return
	}
	if it.Lane == "" {
		if it.Ended == "" {
			it.Ended = endedOf(it)
		}
		lane, _ := f.laneOf(it)
		f.goLane(it, lane)
	}
	f.derive(it)
	it.LaneOwner = f.ownerOf(it, it.Lane)
	if s := clip(firstLine(it.Summary), 300); s != "" {
		it.LaneWhy = s
	} else if it.LaneWhy == "" {
		it.LaneWhy = "The run went on to " + it.Run.Step + "."
	}
	stampCard(it)
}

// move makes one move the table allows, by rig-roll or by hand, and saves
// the task. Call with f.mu held.
func (f *Factory) move(it *Item, to, who, why string) error {
	if !laneAllowed(it.Lane, to) {
		err := fmt.Errorf("%s cannot go from %s to %s.", it.ID, LaneName(it.Lane), LaneName(to))
		f.logMove(MoveLine{Task: it.ID, From: it.Lane, To: to, Who: who, Why: "Refused: " + err.Error(), Gen: it.Gen, Refused: true})
		return err
	}
	f.shift(it, to, who, why)
	f.saveItem(it)
	return nil
}

// moved says whether the task moved since the engine noted its count g
// before a wait. Then what came back (what) belongs to an older count: it
// is dropped and logged, and the run does nothing with it (rule b). Call
// with f.mu held.
func (f *Factory) moved(it *Item, g int, what string) bool {
	if it.Gen == g {
		return false
	}
	f.logMove(MoveLine{Task: it.ID, From: it.Lane, To: it.Lane, Who: "rig-roll", Gen: it.Gen,
		Why: fmt.Sprintf("Dropped a late %s: it belongs to count %d, and %s has moved since (now %d).", what, g, it.ID, it.Gen)})
	return true
}

// --- moving the live team over (§7) ---

// laneOf is the lane of a task saved before lanes, read once from what its
// run said then. A rank says it was in line (format.go, toFormat3).
func (f *Factory) laneOf(it *Item) (string, string) {
	r := it.Run
	switch {
	case r.Step != "done" && (r.Paused == "stopped" || r.Paused == "declined" || r.Paused == "closed"):
		return LaneStopped, "it was stopped"
	case it.State == "done":
		if it.Ended == EndClosed {
			return LaneStopped, "it was closed"
		}
		return LaneDone, "it was done"
	case r.Step == "done":
		return LaneDone, "its run was finished"
	}
	if r.Paused == "decision" {
		if c := runCard(it); c != nil {
			who := "waits on you"
			if c.To == "lead" {
				who = "waits on the Lead"
			}
			return cardLane(c), "its card " + c.ID + " " + who
		}
	}
	switch r.Step {
	case "merge", "conflict":
		return LaneMerging, "it was at the merge"
	case "size", "route", "gates", "report":
		return LaneLead, "it was at the Lead's " + r.Step + " step"
	case "work":
		return f.laneOfStage(r.Stage), "it was at the stage " + r.Stage
	case "start", "restart":
		if it.Rank > 0 || r.Step == "start" {
			return LaneWaiting, "it was in line"
		}
	}
	if it.Rank > 0 && r.Stage != "" {
		return f.laneOfStage(r.Stage), "it was running at " + r.Stage
	}
	return LaneOwner, "Moved to lanes; its place was unclear."
}

// seatLanes makes the tasks agree with their lanes when the team opens: a
// task with no lane gets one, once, from its old place; one in a line lane
// with no rank goes to the end of the line, by its number; and the derived
// fields are set again. Call with f.mu held, after loadItems.
func (f *Factory) seatLanes() {
	var ids []string
	for id, it := range f.items {
		if isTask(it) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return idNum(ids[i]) < idNum(ids[j]) })
	for _, id := range ids {
		it := f.items[id]
		if it.Lane == "" {
			lane, why := f.laneOf(it)
			if !strings.HasSuffix(why, ".") {
				why = "Seated from its old place: " + why + "."
			}
			f.shift(it, lane, "rig-roll", why)
			f.saveItem(it)
		} else if it.Rank == 0 && !parked(it.Lane) {
			it.Rank = f.nextRank()
			f.saveItem(it)
		}
		f.derive(it)
	}
}

// --- moves by hand (§9) ---

// HandMove is what a move by hand says besides the lane.
type HandMove struct {
	Seen  string // the lane the mover saw the task in (required)
	Stage string // into a work lane: the stage (default: the lane's first)
	Need  string // into blocked: the task it waits for
	Sure  bool   // go on although a copy's stage stops
	quiet bool   // no line in the Lead's chat: the caller writes one
}

// ErrMoveStops is a hand move that would stop a copy's stage: the mover is
// told first and asked to say sure. Ask is the same as a question for the
// owner's board.
type ErrMoveStops struct{ Text, Ask string }

func (e *ErrMoveStops) Error() string { return e.Text }

// MoveLane is the Lead's task_move with a lane.
func (f *Factory) MoveLane(member, id, lane string, o HandMove) (string, error) {
	if member != f.def.Foreman {
		return "", errors.New("Only the Lead can move tasks.")
	}
	return f.moveByHand("lead", id, lane, o)
}

// MoveLaneByOwner is the owner's move by hand (the board, L5).
func (f *Factory) MoveLaneByOwner(id, lane string, o HandMove) (string, error) {
	return f.moveByHand("owner", id, lane, o)
}

func whoWords(who string) string {
	switch who {
	case "owner":
		return "you"
	case "lead":
		return "the Lead"
	}
	return who
}

func (f *Factory) moveByHand(who, id, to string, o HandMove) (string, error) {
	id, to = taskID(id), strings.ToLower(strings.TrimSpace(to))
	f.mu.Lock()
	out, stop, err := f.handMove(who, id, to, o)
	if err != nil {
		// A task in Done is final: asking to move it changes nothing, not
		// even the moves log.
		if it := f.items[id]; it != nil && it.Kind == "conversation" && !isDoneErr(err) {
			f.logMove(MoveLine{Task: id, From: it.Lane, To: to, Who: who, Why: "Refused: " + err.Error(), Gen: it.Gen, Refused: true})
		}
		f.mu.Unlock()
		return "", err
	}
	f.saveState()
	f.mu.Unlock()
	for _, m := range stop {
		if who == "lead" {
			go m.stop() // the Lead's tool call answers first
		} else {
			m.stop()
		}
	}
	f.kickLead()
	f.wakeEngine()
	f.wakeScale()
	f.changed()
	return out, nil
}

// doneErr is the answer to anything that would start a task in Done
// again: Done is final, and more work is a new task.
type doneErr struct{ id string }

func (e doneErr) Error() string { return e.id + " is done. File a new task for more work." }

func errDone(id string) error { return doneErr{id} }

func isDoneErr(err error) bool {
	var d doneErr
	return errors.As(err, &d)
}

// handMove checks a move by hand and makes it. Nothing changes when it
// refuses. Call with f.mu held.
func (f *Factory) handMove(who, id, to string, o HandMove) (string, []*Member, error) {
	it := f.items[id]
	if it == nil {
		return "", nil, fmt.Errorf("There is no task %s.", id)
	}
	if it.Kind != "conversation" {
		return "", nil, fmt.Errorf("%s is a piece of work, not a task. Move the task it belongs to.", id)
	}
	if it.Run == nil {
		return "", nil, fmt.Errorf("%s has no run to move.", id)
	}
	if !isLane(to) {
		return "", nil, fmt.Errorf("There is no lane %q. The lanes are: %s.", to, strings.Join(Lanes, ", "))
	}
	from := it.Lane
	if from == LaneDone {
		return "", nil, errDone(id)
	}
	seen := strings.ToLower(strings.TrimSpace(o.Seen))
	if seen == "" {
		return "", nil, fmt.Errorf("Say which lane you saw %s in (seen), so a task that moved meanwhile is not moved twice.", id)
	}
	if seen != from {
		return "", nil, fmt.Errorf("%s is now in %s.", id, LaneName(from))
	}
	if to == from {
		return "", nil, fmt.Errorf("%s is in %s already.", id, LaneName(from))
	}
	if it.Merging {
		return "", nil, fmt.Errorf("%s is being merged now. Wait for it to end.", id)
	}
	if !laneAllowed(from, to) {
		var can []string
		for _, l := range laneMoves[from] {
			can = append(can, l)
		}
		return "", nil, fmt.Errorf("%s cannot go from %s to %s. From %s it can go to: %s.", id, LaneName(from), LaneName(to), LaneName(from), strings.Join(can, ", "))
	}
	if who == "lead" {
		if err := f.ownersInBacklog(it); err != nil {
			return "", nil, err
		}
	}
	if to == LaneBacklog {
		switch {
		case from == LaneWaiting && !unstarted(it) || f.isActive(id) && from != LaneStopped:
			return "", nil, fmt.Errorf("%s has started, so it cannot go to the Backlog. Stop it first: a stopped task can go there, and its branch is kept.", id)
		case f.isActive(id) || f.stopping(id):
			return "", nil, fmt.Errorf("%s is still stopping. Move it to the Backlog when that has ended.", id)
		}
	}
	stage := ""
	if workLane(to) {
		var err error
		if stage, err = f.laneStage(it, to, o.Stage); err != nil {
			return "", nil, err
		}
	}
	runs := workLane(to) || to == LaneLead || to == LaneMerging
	if runs && f.shared(it) && !f.isActive(id) && len(f.active) > 0 {
		return "", nil, fmt.Errorf("%s works in the shared folder of older tasks and runs alone; another task runs now. Move it when that one is done.", id)
	}
	if to == LaneMerging && f.git && it.Branch == "" {
		return "", nil, fmt.Errorf("%s has no branch yet, so there is nothing to merge.", id)
	}
	need := taskID(o.Need)
	if to == LaneBlocked {
		n := f.items[need]
		switch {
		case need == "":
			return "", nil, fmt.Errorf("Name the task %s waits for (need).", id)
		case need == id:
			return "", nil, fmt.Errorf("%s cannot wait for itself.", id)
		case n == nil || n.Kind != "conversation":
			return "", nil, fmt.Errorf("There is no task %s.", need)
		case f.needMet(n):
			return "", nil, fmt.Errorf("%s is merged already, so %s does not wait for it.", need, id)
		}
		if err := f.needCircle(id, need); err != nil {
			return "", nil, err
		}
	}
	h := f.holder(id)
	if h != nil && !o.Sure {
		stageName := it.Run.Stage
		stops := fmt.Sprintf("Moving %s stops %s's stage %s. Its work so far stays on the branch.", id, f.workerLabel(h), stageName)
		return "", nil, &ErrMoveStops{Text: stops + " Move it again with sure to go on.", Ask: stops + " Move it to " + BoardName(to) + " anyway?"}
	}
	if runs && !started(it) {
		if err := f.begin(it); err != nil {
			return "", nil, fmt.Errorf("rig-roll could not make %s's branch: %v", id, err)
		}
	}
	// Checked: the move is made.
	stop := f.leaveLane(it, from, to, who, stage)
	why := fmt.Sprintf("Moved by %s from %s to %s.", whoWords(who), LaneName(from), LaneName(to))
	if from == LaneBlocked && to == LaneWaiting {
		why = fmt.Sprintf("Started anyway by %s: moved out of Blocked although it needs %s.", whoWords(who), strings.Join(it.Needs, ", "))
	}
	f.shift(it, to, who, why)
	f.seatRun(it, from, who, stage, need)
	said := why
	if from == LaneBacklog && to == LaneWaiting && !f.needsMet(it) {
		f.block(it, "rig-roll")
		said += " " + it.Summary
	}
	if h != nil {
		said += fmt.Sprintf(" %s's stage %s was stopped; its work so far stays on the branch.", f.workerLabel(h), it.Run.Stage)
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: said, At: now()})
	f.saveItem(it)
	if !o.quiet {
		f.emit(Event{Kind: "note", Member: f.def.Foreman, Text: said + " (" + id + ")"})
	}
	return said, stop, nil
}

// laneStage is the stage a move into a work lane starts: the one named, or
// the task's own stage when it is of that lane, or the lane's first in the
// blueprint. Call with f.mu held.
func (f *Factory) laneStage(it *Item, lane, name string) (string, error) {
	if name = strings.TrimSpace(name); name != "" {
		if f.stageOf(name) == nil {
			return "", fmt.Errorf("The blueprint has no stage %q.", name)
		}
		if l := f.laneOfStage(name); l != lane {
			return "", fmt.Errorf("%s is a stage of %s, not of %s.", name, LaneName(l), LaneName(lane))
		}
		return name, nil
	}
	if s := it.Run.Stage; s != "" && f.stageOf(s) != nil && f.laneOfStage(s) == lane {
		return s, nil
	}
	for _, s := range f.def.Blueprint.Root.Stages {
		if f.laneOfStage(s.Name) == lane {
			return s.Name, nil
		}
	}
	return "", fmt.Errorf("The blueprint has no stage in %s.", LaneName(lane))
}

// begin gives a task that has not started its branch and worktree, as the
// start step does. Nothing is changed when it fails. Call with f.mu held.
func (f *Factory) begin(it *Item) error {
	if !f.git {
		return nil
	}
	r := it.Run
	keep := struct{ base, commit, branch, work string }{r.Base, r.BaseCommit, it.Branch, it.Work}
	base, err := worktree.Current(f.Project)
	if err == nil {
		r.Base = base
		r.BaseCommit, _ = worktree.Head(f.Project, base)
		if it.Branch == "" {
			it.Branch = f.newBranch(it)
		}
		it.Work = taskWork(it.ID)
		err = f.prepareWork(it)
	}
	if err != nil {
		r.Base, r.BaseCommit, it.Branch, it.Work = keep.base, keep.commit, keep.branch, keep.work
		return err
	}
	if r.Visits == nil {
		r.Visits = map[string]int{}
	}
	return nil
}

// newBranch is a branch name for a task's run that is not taken yet: a task
// reopened after its merge starts on a new one (rule g). Call with f.mu
// held.
func (f *Factory) newBranch(it *Item) string {
	slug := worktree.Slug(it.Title)
	name := "rig-roll/" + it.ID + "-" + slug
	for n := 2; f.git && worktree.BranchExists(f.Project, name); n++ {
		name = fmt.Sprintf("rig-roll/%s-%d-%s", it.ID, n, slug)
	}
	return name
}

// leaveLane ends what holds the task in its lane before a hand move: the
// copy's stage (rule a), the run's card (c), the Lead's turns (b, c), the
// check (e) and a half-made clash merge. It returns the copies whose turn
// must end, once f.mu is let go. Call with f.mu held.
func (f *Factory) leaveLane(it *Item, from, to, who, stage string) []*Member {
	var stop []*Member
	r := it.Run
	if m := f.holder(it.ID); m != nil {
		stop = append(stop, m)
		f.ending[m.Copy] = it.ID
	}
	f.releaseTask(it.ID)
	if wi := f.items[r.WorkItem]; wi != nil && wi.State != "done" && (len(stop) > 0 || r.Fresh || r.Asking) {
		wi.Summary = "Stopped: moved by hand."
		f.saveItem(wi)
	}
	r.Fresh = false
	r.noAsk()
	if to != LaneStopped {
		r.WorkItem = ""
	}
	if from == LaneOwner || from == LaneLead || from == LaneMerging || to == LaneStopped || to == LaneDone || to == LaneBacklog {
		for _, d := range it.Decisions {
			if d.Answer != "" || d.Withdrawn {
				continue
			}
			if runKinds[d.Kind] || (to == LaneStopped || to == LaneDone || to == LaneBacklog) && d.Kind != "link" {
				d.Answer, d.Text, d.By, d.AnsweredAt = "other", "Moved by hand", who, now()
				d.Used, d.Withdrawn = true, true
			}
		}
	}
	f.dropDrivenTurns(it.ID)
	f.stopCheck(it)
	impl := f.implementStage()
	if c := r.Conflict; c != nil && to != LaneStopped && !(impl != nil && stage == impl.Name) {
		if f.git {
			worktree.AbortMerge(f.workOf(it))
		}
		r.Conflict = nil
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "The half-made merge of " + c.Target + " in the task's worktree was undone, since the task was moved by hand.", At: now()})
	}
	f.free.Broadcast()
	return stop
}

// dropDrivenTurns takes a task's turns of the run's own kinds out of the
// Lead's queue. The run waiting on a running one is let go; the Lead's
// answer then reaches no run and is logged as late. Call with f.mu held.
func (f *Factory) dropDrivenTurns(task string) {
	kept := f.st.LeadQueue[:0]
	var gone []string
	for _, t := range f.st.LeadQueue {
		if t.Task != task || !driven(t.Kind) {
			kept = append(kept, t)
			continue
		}
		if ch := f.leadWait[t.ID]; ch != nil {
			ch <- leadResult{err: errLeadDropped}
			delete(f.leadWait, t.ID)
		}
		if t.Running {
			kept = append(kept, t) // the Lead is on it: it ends by itself
			continue
		}
		gone = append(gone, t.ID)
	}
	f.st.LeadQueue = kept
	for _, id := range gone {
		f.forgetImages(id)
	}
	f.leadChanged(task)
	f.kickLead()
}

// seatRun writes the run's step for the lane a hand move put it in, so the
// engine goes on from there (rule j). Call with f.mu held, after shift.
func (f *Factory) seatRun(it *Item, from, who, stage, need string) {
	r, to := it.Run, it.Lane
	by := whoWords(who)
	defer f.derive(it)
	it.Ended = ""
	if from == LaneStopped && !parked(to) {
		f.st.Config.StoppedOn = ""
	}
	note := fmt.Sprintf("You were moved here by %s.", map[string]string{"owner": "the owner", "lead": "the Lead"}[who])
	switch to {
	case LaneBacklog:
		it.Summary, it.Filed = backlogText, who
		if it.Branch != "" {
			it.Summary += " Its work so far stays on the branch " + it.Branch + "."
		}
		f.dropWork(it)
	case LaneWaiting:
		switch {
		case !started(it):
			r.Step = "start"
		default:
			r.Step, r.Stage, r.Gate, r.WorkItem = "restart", "", 0, ""
			r.Visits = map[string]int{}
			r.Notes = append(r.Notes, "This task was moved back to the start by "+by+". Go on from what is on the branch.")
		}
		it.Summary = "Moved to the start by " + by + "."
		if (from == LaneBacklog || from == LaneBlocked) && !started(it) {
			// A new task like any other: the line says when it starts.
			if it.Summary = f.queuedText(it); it.Summary == "" {
				it.Summary = "Starting."
			}
		}
	case LaneBlocked:
		if !inList(it.Needs, need) {
			it.Needs = append(it.Needs, need)
		}
		it.Summary = f.blockedText(it)
	case LanePlanning, LaneBuilding, LaneReviewing:
		r.Step, r.Stage, r.Gate, r.WorkItem = "work", stage, 0, ""
		r.Skipped = dropName(r.Skipped, stage)
		r.Notes = append(r.Notes, note)
		it.Summary = fmt.Sprintf("Moved to %s (%s) by %s.", LaneName(to), stage, by)
	case LaneLead:
		switch r.Step {
		case "size", "gates", "route", "report":
		case "start":
			if f.sizeAsked() || f.briefAsked() {
				r.Step = "size"
			} else {
				r.Step, r.Stage = "route", ""
			}
		default:
			r.Step, r.Gate, r.WorkItem = "route", 0, ""
			if r.Stage != "" && f.stageOf(r.Stage) == nil {
				r.Stage = ""
			}
		}
		it.Summary = "Moved to the Lead by " + by + "."
	case LaneMerging:
		if workLane(from) || from == LaneLead {
			r.Skipped = f.skippedFrom(it, from)
		}
		if r.Step != "merge" {
			it.Rank = f.nextRank() // behind the tasks that wait to merge
		}
		r.Step = "merge"
		it.Summary = "Moved to the merge by " + by + "."
	case LaneOwner:
		f.handCard(it, "hand", fmt.Sprintf("%s moved %s to you. Go on at %s?", capital(by), it.ID, where(r)),
			[]string{"Yes goes on at " + where(r) + ".", "No stops it; its branch is kept.", "Other: your words go to the team with the run."}, "")
	case LaneStopped:
		it.Ended = EndStopped
		it.Summary = "Stopped by " + by + "."
		if !f.isActive(it.ID) {
			f.dropWork(it)
		}
	case LaneDone:
		it.Ended = EndClosed
		it.Summary = "Closed by " + by + ". Nothing was merged."
		if !f.isActive(it.ID) {
			f.dropWork(it)
		}
	}
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func dropName(list []string, s string) []string {
	out := list[:0]
	for _, x := range list {
		if x != s {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// handCard pauses the run on a card for the owner: a hand move to owner
// (kind hand), or rig-roll's own (kind lane). resume "start" makes Yes
// start the task again on a new branch. Call with f.mu held; the caller
// moves and saves.
func (f *Factory) handCard(it *Item, kind, question string, ev []string, resume string) *Decision {
	d := &Decision{ID: f.nextID("D"), Kind: kind, Question: question, Evidence: ev, Resume: resume}
	it.Decisions = append(it.Decisions, d)
	it.Summary = question
	f.derive(it)
	return d
}

// toOwner moves a task to the owner with a card of rig-roll's own: the
// watchdog's last resort, or a task whose lane cannot run. Call with f.mu
// held.
func (f *Factory) toOwner(it *Item, question string, ev []string, resume, why string) {
	f.dropDrivenTurns(it.ID)
	if it.Lane == LaneOwner {
		if c := runCard(it); c != nil {
			c.Answer, c.Text, c.By, c.AnsweredAt, c.Used, c.Withdrawn = "other", "Replaced by rig-roll", "rig-roll", now(), true, true
		}
	}
	if it.Lane != LaneOwner && laneAllowed(it.Lane, LaneOwner) {
		f.shift(it, LaneOwner, "rig-roll", why)
	}
	f.handCard(it, "lane", question, ev, resume)
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: question, At: now()})
	f.saveItem(it)
	f.saveState()
}

// skippedFrom is the stages the blueprint would still run from where the
// task is, that a hand move to the merge skips (rule f). Call with f.mu
// held.
func (f *Factory) skippedFrom(it *Item, from string) []string {
	r := it.Run
	var out []string
	seen := map[string]bool{}
	var queue []string
	if r.Stage == "" {
		for _, e := range f.def.Blueprint.Root.Start {
			queue = append(queue, e.Stage)
		}
	} else {
		if workLane(from) && f.stageOf(r.Stage) != nil {
			queue = append(queue, r.Stage) // cut before its hand-over
		} else if s := f.stageOf(r.Stage); s != nil {
			for _, e := range s.To {
				queue = append(queue, e.Stage)
			}
		}
	}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		s := f.stageOf(n)
		if n == "end" || s == nil || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
		for _, e := range s.To {
			queue = append(queue, e.Stage)
		}
	}
	return out
}

// skippedEvidence is what the merge card says about stages a hand move
// skipped. Call with f.mu held.
func (f *Factory) skippedEvidence(it *Item) []string {
	var ev []string
	for _, n := range it.Run.Skipped {
		s := f.stageOf(n)
		if s == nil {
			continue
		}
		who := f.memberName(s.Worker)
		if f.laneOfStage(n) == LaneReviewing {
			ev = append(ev, fmt.Sprintf("Not reviewed: %s (%s) did not run; %s was moved to the merge by hand.", n, who, it.ID))
		} else {
			ev = append(ev, fmt.Sprintf("Not run: %s (%s); %s was moved to the merge by hand.", n, who, it.ID))
		}
	}
	return ev
}

// freshStart sends a merged task round again on a new branch from today's
// base (rule g). Call with f.mu held; the caller saves.
func (f *Factory) freshStart(it *Item, why string) {
	r := it.Run
	f.dropWork(it) // the old branch's folder goes; the branch is kept
	r.Notes = append(r.Notes, why+" It starts again on a new branch from today's base. The Lead's report then:\n"+lastFrom(it, f.def.Foreman))
	r.Base, r.BaseCommit, r.Conflict, r.Fixes, r.Members, r.Route, r.Skipped = "", "", nil, 0, nil, "", nil
	r.Visits = map[string]int{}
	r.Fresh, r.Declined, r.Answers = false, false, nil
	r.noAsk()
	it.Branch, it.Work, it.Check, it.CheckStopped = "", "", nil, false
	it.Result, it.MergeCommit, it.Ended = nil, "", ""
	f.st.Config.StoppedOn = ""
	f.advance(it, "start", "")
}

// stopCheck stops the task's running check (rule e): it runs again when the
// task comes back to the review or the merge. Call with f.mu held.
func (f *Factory) stopCheck(it *Item) {
	if c := f.checkStop[it.ID]; c != nil {
		c()
		delete(f.checkStop, it.ID)
		if it.Checking {
			it.CheckStopped = true
		}
	}
}

// --- the watchdog (§4) ---

// watchEvery is how often the watchdog looks; leadPatience how long a Lead
// turn of a run may run before it counts as no answer.
var (
	watchEvery   = 30 * time.Second
	leadPatience = 20 * time.Minute
)

// mergeLimits are the Merging lane's limits (T-127; task architecture spec
// §5 S4, hub design §8.6): a task not moving for Repair with no card open
// has its check run again; one still not moving Tell after that, or a merge
// card unanswered for Tell in auto mode, or InLane in the lane in all, gets
// one Lead turn of kind stuck. mergeNow is their clock.
var (
	mergeLimits = struct{ Repair, Tell, InLane time.Duration }{2 * time.Minute, 10 * time.Minute, 45 * time.Minute}
	mergeNow    = time.Now
)

func (f *Factory) watchLoop() {
	defer f.engine.Done()
	t := time.NewTicker(watchEvery)
	defer t.Stop()
	for {
		select {
		case <-f.closed:
			return
		case <-t.C:
		}
		f.mu.Lock()
		if !f.shut && !f.isClosed() {
			f.watchOnce()
		}
		f.mu.Unlock()
		f.watchMerging()
		f.backlogAsk()
	}
}

// proofOf says whether the owner of a task's lane will act, and what is
// missing when not. Call with f.mu held.
func (f *Factory) proofOf(it *Item) (bool, string) {
	switch it.Lane {
	case LaneBlocked:
		return len(it.Needs) > 0 && !f.needsMet(it), "nothing it needs is still open"
	case LaneLead:
		if c := runCard(it); c != nil && c.To == "lead" {
			return true, ""
		}
		if k := f.leadStale(it.ID); k != "" {
			return false, "the Lead did not answer the " + turnWords(k)
		}
	case LaneOwner:
		c := runCard(it)
		return c != nil && c.To != "lead", "nothing was asked of you"
	}
	// Waiting, a work lane and Merging are the line: the engine takes a
	// task there by itself.
	return true, ""
}

// leadStale is the kind of a task's run turn the Lead has been on longer
// than leadPatience, or "". Call with f.mu held.
func (f *Factory) leadStale(task string) string {
	for _, t := range f.st.LeadQueue {
		if t.Task != task || !t.Running || !driven(t.Kind) || t.Kind == "stage" || t.Began == "" {
			continue
		}
		if at, err := time.Parse(time.RFC3339Nano, t.Began); err == nil && time.Since(at) > leadPatience {
			return t.Kind
		}
	}
	return ""
}

// watchOnce checks every open task for its lane's proof and repairs what is
// missing; after two repairs the task goes to the owner with a card. Call
// with f.mu held.
func (f *Factory) watchOnce() {
	var ids []string
	for id, it := range f.items {
		if it.Kind == "conversation" && it.Run != nil && it.Lane != "" && it.Lane != LaneDone && it.Lane != LaneStopped && it.Lane != LaneBacklog {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return idNum(ids[i]) < idNum(ids[j]) })
	woke := false
	for _, id := range ids {
		it := f.items[id]
		if it.Lane == LaneBlocked {
			// rig-roll's own rule, run now (needs.go).
			woke = f.lookAtNeeds(it) || woke
			continue
		}
		ok, what := f.proofOf(it)
		if ok {
			continue
		}
		switch it.Lane {
		case LaneOwner:
			f.toOwner(it, fmt.Sprintf("Nothing was asked about %s; what next? Yes goes on at %s.", id, where(it.Run)),
				[]string{"Yes goes on at " + where(it.Run) + ".", "No stops it; its branch is kept.", "Or move it by hand."}, "", "Nothing was asked of you.")
			f.logMove(MoveLine{Task: id, From: it.Lane, To: it.Lane, Who: "rig-roll", Why: "Repair: " + what + "; asked you on a card.", Gen: it.Gen})
			continue
		}
		it.Repairs++
		if it.Repairs > 2 {
			q := fmt.Sprintf("The Lead did not answer %s's %s twice. Go on (ask again)?", id, strings.TrimPrefix(what, "the Lead did not answer the "))
			f.toOwner(it, q, []string{"Yes asks again at " + where(it.Run) + ".", "No stops it; its branch is kept.", "Or move it by hand."}, "",
				capital(what)+" twice. Continue, or move it by hand.")
			continue
		}
		f.logMove(MoveLine{Task: id, From: it.Lane, To: it.Lane, Who: "rig-roll", Why: fmt.Sprintf("Repair %d of 2: %s.", it.Repairs, what), Gen: it.Gen})
		f.saveItem(it)
	}
	if woke {
		f.saveState()
		f.wakeEngine()
	}
}

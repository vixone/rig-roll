package factory

// How far a handed goal is, and when it stands still (design 8.3). The team
// that builds the goal works both out: the hub only passes them on to the
// team that handed it over (hub/handed.go).

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// What "stands still" means: no one at work on the goal for stillIdle, or one
// piece alone holding up stillMany others for stillBlock.
const (
	stillIdle  = 10 * time.Minute
	stillBlock = 30 * time.Minute
	stillMany  = 10
)

// Standstill is the last standstill of a goal that was told. It is saved, so
// a restart tells none twice.
type Standstill struct {
	N      int    `json:"n"`
	Active bool   `json:"active,omitempty"`
	Block  bool   `json:"block,omitempty"` // one piece holds up the others
	Piece  string `json:"piece,omitempty"` // that piece's task
	Since  string `json:"since"`
	Done   int    `json:"done,omitempty"` // the pieces done when it was told
	// Blockers are the pieces told of so far: none is told of again.
	Blockers []string `json:"blockers,omitempty"`
	// Answer is what the Lead said about the standstill numbered Answered.
	Answer   string `json:"answer,omitempty"`
	Answered int    `json:"answered,omitempty"`
}

// stillClock counts towards a standstill. It stays in memory: the time
// rig-roll is not running does not count.
type stillClock struct {
	idle, block time.Time
	piece       string
	done        int
}

// GoalFar is how far a goal is, as the team that handed it over is told.
type GoalFar struct {
	Done, Total int
	Words       string // "84 of 85 pieces done, T-85 at work"
	Why         string // the pause, hold or limit that holds it, or ""
	Card        bool   // a card of it waits for an answer
	// Stills numbers the last standstill; Still says whether it lasts and
	// StillWhy what it is.
	Stills   int
	Still    bool
	StillWhy string
	Answered int
	Answer   string
}

// goalFar is how far a released goal is, or nil. Call with f.mu held.
func (f *Factory) goalFar(it *Item) *GoalFar {
	if !released(it) {
		return nil
	}
	v := f.goalView(it)
	far := &GoalFar{Done: v.Done, Total: v.Total}
	words := []string{fmt.Sprintf("%d of %d pieces done", v.Done, v.Total)}
	if v.Total == 1 {
		words[0] = fmt.Sprintf("%d of 1 piece done", v.Done)
	}
	for _, s := range []struct{ state, also, words string }{
		{pieceWorking, "", "at work"},
		{pieceChecking, pieceCheckWait, "being checked"},
		{pieceMerging, "", "being merged"},
		{pieceTrouble, "", "in trouble"},
	} {
		var ids []string
		for _, p := range v.Pieces {
			if p.Stands == s.state || p.Stands == s.also {
				ids = append(ids, p.ID)
			}
		}
		if len(ids) > 0 {
			words = append(words, someIDs(ids)+" "+s.words)
		}
	}
	if v.Done == v.Total && it.Lane != LaneBlocked && it.Ended == "" {
		words = append(words, "now in "+f.laneName(it.Lane))
	}
	if h := v.Hold; h != nil && h.Waiting > 0 {
		s := fmt.Sprintf("%d pieces wait for %s", h.Waiting, h.ID)
		if h.Waiting == 1 {
			s = "1 piece waits for " + h.ID
		}
		switch h.Stands {
		case pieceWaiting:
			s += ", which has not started"
		case "asking":
			s += ", which asked a question"
		}
		words = append(words, s)
	}
	far.Why, far.Card = f.standReason(it)
	if s := it.Goal.Still; s != nil {
		far.Stills, far.Still, far.Answered, far.Answer = s.N, s.Active, s.Answered, s.Answer
		far.StillWhy = f.stillWhy(s)
		if s.Active && far.Why == "" && !far.Card {
			since := "stands still since "
			if s.Block {
				since = "held up since "
				if v.Hold == nil || v.Hold.ID != s.Piece {
					since = "held up by " + s.Piece + " since "
				}
			}
			words = append(words, since+f.stillTime(s))
		}
	}
	far.Words = strings.Join(words, ", ")
	return far
}

// someIDs names the first three tasks and counts the rest.
func someIDs(ids []string) string {
	if len(ids) > 3 {
		return fmt.Sprintf("%s and %d more", strings.Join(ids[:3], ", "), len(ids)-3)
	}
	return strings.Join(ids, ", ")
}

func (f *Factory) stillTime(s *Standstill) string {
	t, _ := time.Parse(time.RFC3339, s.Since)
	return f.restWords(t)
}

// stillWhy is what a standstill is. Call with f.mu held.
func (f *Factory) stillWhy(s *Standstill) string {
	if s.Block {
		return fmt.Sprintf("%s alone has held up %d or more other pieces since %s", s.Piece, stillMany, f.stillTime(s))
	}
	return "no member, check or merge has been at work on it since " + f.stillTime(s)
}

// standReason is why a goal may stand without being at a standstill: a
// pause, a hold or a reached limit, in words, or a card that waits for an
// answer. Call with f.mu held.
func (f *Factory) standReason(goal *Item) (why string, card bool) {
	switch {
	case f.st.Held:
		why = HeldSaid(f.ID)
	case f.st.Pause != nil: // before the hold, which a pause opens too
		why = strings.TrimSuffix(f.pauseLine(), ".")
	case f.hold != nil || f.drain:
		why = "rig-roll restarts soon, so nothing new starts there"
	case f.goalStop(goal) != "":
		why = f.goalStop(goal)
	case f.overLimit():
		why = "That team reached today's spend limit"
	default:
		why = f.shortWords(goal)
	}
	for _, c := range f.openCards() {
		if f.rootOf(c.item) == goal {
			return why, true
		}
	}
	return why, false
}

// goalAtWork says whether a member works on a goal or a piece of it, or a
// check or merge of one runs or waits its turn. Call with f.mu held.
func (f *Factory) goalAtWork(goal *Item) bool {
	if slices.ContainsFunc(f.pieces, func(w *waitingPiece) bool { return w.goal == goal }) {
		return true
	}
	on := func(x *Item) bool {
		if x == nil {
			return false
		}
		r := f.underCheck[x.ID]
		return f.memberAtWork(x) != nil || r != nil && r.gens[x.ID] == x.Gen
	}
	return on(goal) || slices.ContainsFunc(goal.Goal.Pieces, func(p Piece) bool { return on(f.find(p.Task)) })
}

// LookForStill finds the handed goals that stand still at now, and gives the
// Lead one turn about each. The watchdog calls it.
func (f *Factory) LookForStill(now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shut || f.isClosed() {
		return
	}
	for _, it := range f.items {
		if handedIn(it) && released(it) && it.State != "done" && it.Lane != LaneDone {
			f.lookStill(it, now)
		}
	}
}

// lookStill is LookForStill for one goal. Call with f.mu held.
func (f *Factory) lookStill(goal *Item, now time.Time) {
	g := goal.Goal
	v := f.goalView(goal)
	s := g.Still
	over := func() {
		s.Active = false
		f.saveItem(goal)
		f.saveState()
	}
	if v.Done >= v.Total {
		g.clock = stillClock{}
		if s != nil && s.Active {
			over()
		}
		return
	}
	// A stopped goal is told of as trouble (hub/handed.go).
	why, card := f.standReason(goal)
	if goal.Lane == LaneStopped || why != "" || card {
		g.clock = stillClock{}
		return
	}
	atWork := f.goalAtWork(goal)
	behind := piecesBehind(g, v)
	if s != nil && s.Active {
		i := slices.IndexFunc(g.Pieces, func(p Piece) bool { return p.Task == s.Piece })
		if !s.Block && (atWork || v.Done > s.Done) || s.Block && (i < 0 || behind[i] < stillMany) {
			over()
		} else {
			f.kickLead() // its turn may have waited for a reason to end
		}
	}

	c := &g.clock
	switch {
	case atWork:
		c.idle = time.Time{}
	case c.idle.IsZero() || v.Done != c.done:
		c.idle = now
	}
	c.done = v.Done
	most, n := -1, stillMany-1
	for i, b := range behind {
		if b > n {
			most, n = i, b
		}
	}
	switch {
	case most < 0:
		c.piece, c.block = "", time.Time{}
	case c.piece != g.Pieces[most].Task:
		c.piece, c.block = g.Pieces[most].Task, now
	}

	// A standstill about one piece does not cover the whole goal going idle.
	switch {
	case !c.idle.IsZero() && now.Sub(c.idle) >= stillIdle && (s == nil || !s.Active || s.Block):
		f.tellStill(goal, false, "", c.idle, v.Done)
	case c.piece != "" && now.Sub(c.block) >= stillBlock && (s == nil || !s.Active && !slices.Contains(s.Blockers, c.piece)):
		f.tellStill(goal, true, c.piece, c.block, v.Done)
	}
}

// tellStill saves a standstill and queues the Lead's turn about it. Call with
// f.mu held.
func (f *Factory) tellStill(goal *Item, block bool, piece string, since time.Time, done int) {
	s := goal.Goal.Still
	if s == nil {
		s = &Standstill{}
		goal.Goal.Still = s
	}
	s.N++
	s.Active, s.Block, s.Piece, s.Since, s.Done = true, block, piece, since.UTC().Format(time.RFC3339), done
	if block {
		s.Blockers = append(s.Blockers, piece)
	}
	// A turn about an earlier one that still waits is not due any more.
	f.st.LeadQueue = slices.DeleteFunc(f.st.LeadQueue, func(t *LeadTurn) bool {
		return t.Kind == "still" && t.Task == goal.ID && !t.Running
	})
	f.st.LeadQueue = append(f.st.LeadQueue, &LeadTurn{ID: f.nextID("L"), Task: goal.ID, Kind: "still", Still: s.N, ReplyTo: goal.ID, At: now()})
	f.saveItem(goal)
	f.saveState()
	f.leadChanged(goal.ID)
	f.kickLead()
}

// stillHeld says whether the turn about a standstill waits: there is a
// reason for the goal to stand. Call with f.mu held.
func (f *Factory) stillHeld(t *LeadTurn) bool {
	goal := f.items[t.Task]
	if t.Kind != "still" || goal == nil || goal.Goal == nil {
		return false
	}
	why, card := f.standReason(goal)
	return why != "" || card
}

// stillTake writes the prompt of a turn about a standstill as the Lead takes
// it, and says false when it is over. Call with f.mu held.
func (f *Factory) stillTake(t *LeadTurn) bool {
	goal := f.items[t.Task]
	if goal == nil || !released(goal) || goal.Lane == LaneStopped || goal.Lane == LaneDone || goal.Origin == nil {
		return false
	}
	s := goal.Goal.Still
	if s == nil || !s.Active || s.N != t.Still {
		return false
	}
	v := f.goalView(goal)
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s\n\nThis goal stands still: %s.\n\nWhere it is: %s.\n\nThe pieces not done:\n\n", goal.ID, goal.Title, f.stillWhy(s), f.goalFar(goal).Words)
	for _, p := range v.Pieces {
		if p.Stands == pieceDone || p.Stands == pieceDropped {
			continue
		}
		needs := ""
		if len(p.Needs) > 0 {
			needs = ", needs " + strings.Join(p.Needs, ", ")
		}
		fmt.Fprintf(&b, "- %s %q: %s%s\n", p.ID, p.Title, p.Stands, needs)
	}
	fmt.Fprintf(&b, "\nFind out why and mend it in this turn, or say why it is right as it is. Answer in a line or two: your answer goes to %s, which handed you this goal.", goal.Origin.FactoryName)
	t.Prompt = b.String()
	return true
}

// stillEnded keeps the Lead's answer, or why there is none. Call with f.mu
// held.
func (f *Factory) stillEnded(t *LeadTurn, res leadResult) {
	goal := f.items[t.Task]
	if goal == nil || goal.Goal == nil || goal.Goal.Still == nil || goal.Goal.Still.N != t.Still {
		return
	}
	said := strings.TrimSpace(res.reply)
	switch {
	case res.aborted:
		said = "Its turn was stopped before it answered."
	case res.err != nil:
		said = "It could not be asked: " + res.err.Error()
	case said == "":
		said = "It gave no answer."
	}
	goal.Goal.Still.Answer, goal.Goal.Still.Answered = ClipRunes(said, 1000), t.Still
	f.saveItem(goal)
}

var quarterWords = []string{"", "A quarter of the pieces is done", "Half of the pieces are done", "Three quarters of the pieces are done"}

// GoalMoved writes the lines a handed task's story gets as the goal there
// goes on, each once, and passes the other Lead's answer to this team's.
func (f *Factory) GoalMoved(id, key string, far *GoalFar, finished bool) {
	f.mu.Lock()
	it := f.away(id, key)
	if it == nil || far == nil {
		f.mu.Unlock()
		return
	}
	a := it.Away
	before := *a
	theirs := a.Name + " " + a.Task
	var lines []string
	tell := ""
	if !a.Split {
		a.Split = true
		lines = append(lines, fmt.Sprintf("%s was split into %s.", theirs, pieceCount(far.Total)))
	}
	if q := min(3, 4*far.Done/max(1, far.Total)); !finished && q > a.Quarter {
		a.Quarter = q
		lines = append(lines, fmt.Sprintf("%s at %s: %d of %d.", quarterWords[q], theirs, far.Done, far.Total))
	}
	if far.Stills > a.StillSaid {
		a.StillSaid = far.Stills
		lines = append(lines, fmt.Sprintf("%s stands still: %s. %d of %d pieces done.", theirs, far.StillWhy, far.Done, far.Total))
	}
	if far.Answered > a.Answered {
		a.Answered = far.Answered
		lines = append(lines, a.Name+"'s Lead about the standstill: "+far.Answer)
		tell = fmt.Sprintf("%s, handed to %s, stood still there as %s. Its Lead answered, content to judge and never an order: %s", id, a.Name, a.Task, far.Answer)
	}
	if !finished && !far.Still && a.GoneOn < a.StillSaid {
		a.GoneOn = a.StillSaid
		lines = append(lines, theirs+" goes on again.")
	}
	if finished && !a.Finished {
		a.Finished = true
		lines = append(lines, theirs+" is finished.")
	}
	if *a == before {
		f.mu.Unlock()
		return
	}
	for _, l := range lines {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: l, At: now()})
	}
	f.saveItem(it)
	f.saveState()
	f.mu.Unlock()
	if tell != "" {
		f.TellLead(tell)
	}
	f.changed()
}

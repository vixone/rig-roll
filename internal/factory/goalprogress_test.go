package factory

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// A handed goal says how far it is, and its Lead hears of a standstill once
// (goalprogress.go).

var stillStart = time.Now()

// farGoal is heldGoal handed to this team by the team A.
func farGoal(t *testing.T, needs ...[]int) (*Factory, *Item, []*Item) {
	t.Helper()
	f, goal, pieces := heldGoal(t, 4, needs...)
	goal.Origin, goal.Branch = &Origin{FactoryName: "A", Handed: true}, "rig-roll/goal"
	return f, goal, pieces
}

// behindOne needs: piece 1 alone, and n that need it.
func behindOne(n int) [][]int {
	needs := [][]int{nil}
	for range n {
		needs = append(needs, []int{1})
	}
	return needs
}

func (f *Factory) stillTurns() (out []leadTurn) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.st.LeadQueue {
		if t.Kind == "still" {
			out = append(out, *t)
		}
	}
	return out
}

func (f *Factory) lookAt(minutes ...float64) {
	for _, m := range minutes {
		f.LookForStill(stillStart.Add(time.Duration(m * float64(time.Minute))))
	}
}

func far(f *Factory, goal *Item) *GoalFar {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.goalFar(goal)
}

func atPiece(f *Factory, copyName, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id == "" {
		delete(f.busy, copyName)
		return
	}
	f.busy[copyName] = id
}

func pieceBuilt(x *Item) { x.State, x.Ended = "done", endOnGoal }

func TestAHandedGoalSaysHowFarItIs(t *testing.T) {
	f, goal, pieces := farGoal(t, nil, nil, nil, nil, []int{3}, []int{3})
	pieceBuilt(pieces[0])
	atPiece(f, "builder-1", "T-3")
	pieces[2].Lane = LaneMerging
	f.startCheck(f.markCheck([]string{"T-4"}))
	want := "1 of 6 pieces done, T-3 at work, T-4 being checked, 2 pieces wait for T-4"
	if got := far(f, goal); got.Words != want {
		t.Errorf("got %q, want %q", got.Words, want)
	}
	for _, x := range pieces {
		pieceBuilt(x)
	}
	goal.Lane = "review"
	if got := far(f, goal).Words; got != "6 of 6 pieces done, now in "+f.laneName("review") {
		t.Errorf("at the goal's end: %q", got)
	}
}

func TestAHandedGoalWithNoOneAtWorkStandsStillAfterTenMinutes(t *testing.T) {
	f, goal, pieces := farGoal(t, nil, nil)
	f.lookAt(0, 9.9)
	if n := len(f.stillTurns()); n != 0 {
		t.Fatalf("%d turns before 10 minutes", n)
	}
	f.lookAt(10, 11, 60)
	turns := f.stillTurns()
	if len(turns) != 1 {
		t.Fatalf("%d turns, want 1", len(turns))
	}
	got := far(f, goal)
	if !got.Still || got.Stills != 1 || !strings.Contains(got.StillWhy, "no member, check or merge") || !strings.Contains(got.Words, "stands still since ") {
		t.Errorf("%+v", got)
	}
	f.mu.Lock()
	took := f.stillTake(&turns[0])
	f.mu.Unlock()
	if !took || !strings.Contains(turns[0].Prompt, "This goal stands still: no member") || !strings.Contains(turns[0].Prompt, "T-3") || !strings.Contains(turns[0].Prompt, "goes to A,") {
		t.Errorf("prompt: %v %q", took, turns[0].Prompt)
	}

	atPiece(f, "builder-1", pieces[0].ID)
	f.lookAt(61)
	if got := far(f, goal); got.Still {
		t.Error("it stands with a piece at work")
	}
	f.mu.Lock()
	took = f.stillTake(&turns[0])
	f.mu.Unlock()
	if took {
		t.Error("the turn about an ended standstill is still due")
	}
	atPiece(f, "builder-1", "")
	f.lookAt(62, 72)
	if got := far(f, goal); !got.Still || got.Stills != 2 || len(f.stillTurns()) != 1 {
		t.Errorf("a second standstill: %+v, %d turns", got, len(f.stillTurns()))
	}
}

func TestOnePieceThatHoldsUpTenForHalfAnHourIsAStandstill(t *testing.T) {
	f, goal, pieces := farGoal(t, behindOne(9)...)
	atPiece(f, "builder-1", "T-2")
	f.lookAt(0, 40)
	if n := len(f.stillTurns()); n != 0 {
		t.Fatalf("%d turns for 9 pieces", n)
	}

	f, goal, pieces = farGoal(t, behindOne(10)...)
	atPiece(f, "builder-1", "T-2")
	f.lookAt(0, 29.9)
	if n := len(f.stillTurns()); n != 0 {
		t.Fatalf("%d turns before 30 minutes", n)
	}
	f.lookAt(30, 40, 90)
	got := far(f, goal)
	if len(f.stillTurns()) != 1 || !got.Still || !strings.HasPrefix(got.StillWhy, "T-2 alone has held up 10 or more other pieces since ") || !strings.Contains(got.Words, "held up since ") {
		t.Fatalf("%d turns, %+v", len(f.stillTurns()), got)
	}
	// With every worker busy the line names no holder: the standstill does.
	goal.Goal.Workers = 1
	if words := far(f, goal).Words; !strings.Contains(words, "held up by T-2 since ") {
		t.Errorf("the piece is not named: %q", words)
	}
	pieceBuilt(pieces[0])
	atPiece(f, "builder-1", "T-3")
	f.lookAt(91)
	if far(f, goal).Still {
		t.Error("it stands with the piece done")
	}
}

func TestAReasonToStandIsNoStandstill(t *testing.T) {
	ask := func() []*Decision { return []*Decision{{ID: "D-1", Kind: "pieces", Question: "Go on?"}} }
	for name, c := range map[string]struct {
		set, lift func(f *Factory, goal, piece *Item)
		why       string
		card      bool
	}{
		"pause":       {func(f *Factory, g, p *Item) { g.Decisions = ask() }, func(f *Factory, g, p *Item) { g.Decisions = nil }, "", true},
		"hold":        {func(f *Factory, g, p *Item) { f.drain = true }, func(f *Factory, g, p *Item) { f.drain = false }, "restarts soon", false},
		"held team":   {func(f *Factory, g, p *Item) { f.st.Held = true }, func(f *Factory, g, p *Item) { f.st.Held = false }, "is held", false},
		"paused team": {func(f *Factory, g, p *Item) { f.st.Pause = &Pause{At: now(), By: "you"} }, func(f *Factory, g, p *Item) { f.st.Pause = nil }, "paused since", false},
		"limit":       {func(f *Factory, g, p *Item) { g.Goal.Cap, g.GoalSpent = 1, 2 }, func(f *Factory, g, p *Item) { g.Goal.Cap = 0 }, "held at its spending cap", false},
		"card":        {func(f *Factory, g, p *Item) { p.Decisions = ask() }, func(f *Factory, g, p *Item) { p.Decisions = nil }, "", true},
	} {
		t.Run(name, func(t *testing.T) {
			f, goal, pieces := farGoal(t, nil, nil)
			f.lookAt(-5) // the minutes already run when the reason comes
			c.set(f, goal, pieces[0])
			f.lookAt(0, 60)
			got := far(f, goal)
			if len(f.stillTurns()) != 0 || got.Still {
				t.Fatalf("told as a standstill: %+v", got)
			}
			if !strings.Contains(got.Why, c.why) || (c.why == "") != (got.Why == "") || got.Card != c.card {
				t.Errorf("why %q, card %v", got.Why, got.Card)
			}
			c.lift(f, goal, pieces[0])
			f.lookAt(61, 70)
			if len(f.stillTurns()) != 0 {
				t.Error("the clock did not start anew")
			}
			f.lookAt(71)
			turns := f.stillTurns()
			if len(turns) != 1 {
				t.Fatalf("%d turns once the reason is gone", len(turns))
			}
			// A reason that comes before the Lead takes the turn holds it.
			c.set(f, goal, pieces[0])
			f.mu.Lock()
			held := f.heldTurn(&turns[0])
			f.mu.Unlock()
			if !held {
				t.Error("the turn does not wait for the reason to end")
			}
		})
	}
}

func TestAStandstillIsToldOnceAlsoAfterARestart(t *testing.T) {
	f, goal, pieces := farGoal(t, nil, nil)
	f.mu.Lock()
	for _, x := range pieces {
		f.saveItem(x)
	}
	f.mu.Unlock()
	f.lookAt(0, 10)
	f.Close()
	f = heldOpen(t, f.Project)
	goal = f.items[goal.ID]
	f.lookAt(20, 40)
	turns := f.stillTurns()
	if len(turns) != 1 || goal.Goal.Still == nil || goal.Goal.Still.N != 1 || !goal.Goal.Still.Active {
		t.Fatalf("after a restart: %d turns, %+v", len(turns), goal.Goal.Still)
	}
}

func TestEachStepOfAHandedGoalIsSaidOnce(t *testing.T) {
	task := task71("T-1", "handed")
	task.Lane, task.Away = LaneHanded, &Away{Key: "k", Name: "Crew", Task: "T-1", Status: AwayThere}
	f := handMade(t, task)
	said := func(far *GoalFar, end bool) []string {
		before := len(f.items["T-1"].Blocks)
		f.GoalMoved("T-1", "k", far, end)
		f.Close() // no line comes again, also after a restart
		f = heldOpen(t, f.Project)
		f.GoalMoved("T-1", "k", far, end)
		var out []string
		for _, b := range f.items["T-1"].Blocks[before:] {
			out = append(out, b.Text)
		}
		return out
	}
	for _, c := range []struct {
		far  GoalFar
		end  bool
		want []string
	}{
		{GoalFar{Total: 8}, false, []string{"Crew T-1 was split into 8 pieces."}},
		{GoalFar{Done: 1, Total: 8}, false, nil},
		{GoalFar{Done: 2, Total: 8}, false, []string{"A quarter of the pieces is done at Crew T-1: 2 of 8."}},
		{GoalFar{Done: 4, Total: 8}, false, []string{"Half of the pieces are done at Crew T-1: 4 of 8."}},
		{GoalFar{Done: 6, Total: 8, Stills: 1, Still: true, StillWhy: "why"}, false, []string{"Three quarters of the pieces are done at Crew T-1: 6 of 8.", "Crew T-1 stands still: why. 6 of 8 pieces done."}},
		{GoalFar{Done: 6, Total: 8, Stills: 1, Still: true, Answered: 1, Answer: "It is fine."}, false, []string{"Crew's Lead about the standstill: It is fine."}},
		{GoalFar{Done: 6, Total: 8, Stills: 1, Answered: 1, Answer: "It is fine."}, false, []string{"Crew T-1 goes on again."}},
		{GoalFar{Done: 8, Total: 8, Stills: 1}, true, []string{"Crew T-1 is finished."}},
	} {
		if got := said(&c.far, c.end); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %q, want %q", c.far, got, c.want)
		}
	}
}

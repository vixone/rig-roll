package factory

import (
	"fmt"
	"testing"
)

// A goal's page says why fewer Workers are at work than it may have (T-326).

// heldGoal is a goal T-1 under way with a piece T-2, T-3 and on for each list
// of needs, given as the numbers of the pieces it needs. Every piece waits.
// Its seat may run 6 Builders and the goal asks for workers.
func heldGoal(t *testing.T, workers int, needs ...[]int) (*Factory, *Item, []*Item) {
	t.Helper()
	goal := task71("T-1", "goal")
	goal.Goal = &Goal{PlanNumbers: PlanNumbers{Workers: workers}}
	goal.Lane = LaneBlocked
	items := []*Item{goal}
	var pieces []*Item
	for i, n := range needs {
		x := task71(fmt.Sprintf("T-%d", i+2), "build")
		x.Lane, x.PartOf = LaneWaiting, goal.ID
		x.Run.Members = map[string]string{"builder": "builder-1"}
		p := Piece{Key: fmt.Sprintf("p%d", i+1), Task: x.ID, Title: x.Title}
		for _, k := range n {
			p.Needs = append(p.Needs, fmt.Sprintf("p%d", k))
		}
		goal.Goal.Pieces = append(goal.Goal.Pieces, p)
		items, pieces = append(items, x), append(pieces, x)
	}
	return handMadeAs(t, []string{"builder:implement:2:6", "reviewer:review"}, items...), goal, pieces
}

func holdLine(f *Factory, goal *Item) (string, *GoalView) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.goalView(goal)
	if v.Hold == nil {
		return "none", v
	}
	return fmt.Sprintf("%+v", *v.Hold), v
}

func TestAGoalSaysWhatItsWorkersWaitFor(t *testing.T) {
	// 51 pieces behind the first one, some through others, and one apart.
	needs := [][]int{nil}
	for i := 2; i <= 52; i++ {
		needs = append(needs, []int{1})
		if i > 30 {
			needs[i-1] = []int{i - 20}
		}
	}
	needs = append(needs, nil)
	f, goal, pieces := heldGoal(t, 10, needs...)
	goal.Goal.Pieces[0].Title = "The catalogue of junk types"
	pieces[0].Title, pieces[0].Lane = "The catalogue of junk types", LaneMerging
	f.startCheck(f.markCheck([]string{"T-2"}))
	f.mu.Lock()
	f.busy["builder-1"] = pieces[52].ID
	f.mu.Unlock()
	// The goal asks for 10, the seat may run 6.
	want := "{At:1 Of:6 Waiting:51 ID:T-2 Title:The catalogue of junk types Stands:checking}"
	if got, _ := holdLine(f, goal); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestTheHeldLineCountsWhatReallyWaits(t *testing.T) {
	// p1 holds two, p4 holds three through a chain; p8 is done and p9
	// dropped, so neither counts.
	f, goal, pieces := heldGoal(t, 4, nil, []int{1}, []int{1}, nil, []int{4}, []int{5}, []int{6}, []int{4}, []int{4})
	pieces[7].State, pieces[7].Ended = "done", EndOnGoal
	goal.Goal.Pieces[8].Dropped = true
	want := "{At:0 Of:4 Waiting:3 ID:T-5 Title:Task T-5 Stands:waiting}"
	if got, _ := holdLine(f, goal); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	// Nothing holds another up: only the numbers.
	f2, goal2, _ := heldGoal(t, 4, nil, nil)
	if got, _ := holdLine(f2, goal2); got != "{At:0 Of:4 Waiting:0 ID: Title: Stands:}" {
		t.Errorf("no holder: %s", got)
	}
}

func TestTheHeldLineGoesAway(t *testing.T) {
	f, goal, pieces := heldGoal(t, 2, nil, []int{1}, nil)
	f.mu.Lock()
	f.busy["builder-1"] = pieces[0].ID
	f.mu.Unlock()
	line := func(want bool, when string) {
		t.Helper()
		if got, v := holdLine(f, goal); (got != "none") != want {
			t.Errorf("%s: %s, why %q", when, got, v.Why)
		}
	}
	line(true, "1 of 2 at work")
	f.mu.Lock()
	f.busy["builder-2"] = pieces[2].ID
	f.mu.Unlock()
	line(false, "enough at work")
	f.mu.Lock()
	delete(f.busy, "builder-2")
	f.mu.Unlock()

	// Only the piece that is worked on and a finished one are left.
	for _, x := range pieces[1:] {
		x.State, x.Ended = "done", EndOnGoal
	}
	line(false, "nothing waits")
	for _, x := range pieces[1:] {
		x.State, x.Ended = "open", ""
	}

	goal.Lane = LaneStopped
	line(false, "stopped")
	goal.Lane, goal.State = LaneDone, "done"
	line(false, "done")
	goal.Lane, goal.State, goal.Run.Step = LaneBlocked, "open", "start"
	line(false, "not approved")
	goal.Run.Step = "goal"
	goal.Goal.Cap, goal.GoalSpent = 1, 2
	line(false, "at its cap")
	if _, v := holdLine(f, goal); v.Why == "" {
		t.Error("the cap says nothing")
	}
}

func TestAPiecesRowSaysWhatItWaitsFor(t *testing.T) {
	f, goal, pieces := heldGoal(t, 6, nil, []int{1})
	x := pieces[0]
	row := func(when, state, worker string) {
		t.Helper()
		_, v := holdLine(f, goal)
		if p := v.Pieces[0]; p.Stands != state || p.Worker != worker {
			t.Errorf("%s: %q by %q, want %q by %q", when, p.Stands, p.Worker, state, worker)
		}
	}
	f.mu.Lock()
	builder := f.workerLabel(f.copyNamed("builder-1"))
	f.busy["builder-1"] = x.ID
	f.mu.Unlock()
	row("a copy on it", "working", builder)

	// It asked and waits for the Lead: nobody is at work, and the line does
	// not say the piece waits for a worker.
	x.Run.Step, x.Run.Asking = "work", true
	x.Decisions = []*Decision{{ID: "D-1", Kind: "ask", To: "lead", Stage: "build", Question: "Which?"}}
	row("it asks", "waiting", builder)
	if got, _ := holdLine(f, goal); got != "{At:0 Of:6 Waiting:1 ID:T-2 Title:Task T-2 Stands:asking}" {
		t.Errorf("it asks: %s", got)
	}
	x.Run.Step, x.Run.Asking, x.Decisions = "build", false, nil

	f.mu.Lock()
	delete(f.busy, "builder-1")
	f.mu.Unlock()
	x.Lane = LaneMerging
	f.st.Config.Check = ""
	row("at the merge, no check", "merging", "")
	f.st.Config.Check = "true"
	row("at the merge, before its check", "checkwait", "")
	r := f.markCheck([]string{x.ID})
	row("its check waits", "checkwait", "")
	f.startCheck(r)
	row("being checked", "checking", "")
	x.Gen++ // a move drops the check's mark
	x.Lane = LaneWaiting
	row("moved away", "waiting", builder)
}

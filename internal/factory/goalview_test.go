package factory

import (
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The goal view: a goal is one card with its pieces inside it.

func (r *goalRig) view() *GoalView {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	return r.f.summaryOf(r.f.items["T-1"]).Goal
}

func (r *goalRig) waitStates(want string) *GoalView {
	r.t.Helper()
	waitFor(r.t, "pieces "+want, func() bool { return states(r.view()) == want })
	return r.view()
}

func states(v *GoalView) string {
	var s []string
	for _, p := range v.Pieces {
		s = append(s, p.Stands)
	}
	return strings.Join(s, " ")
}

func boardCards(f *Factory) (ids string, cards map[string]*BoardCard) {
	cards = map[string]*BoardCard{}
	var all []string
	for _, c := range f.Board().Tasks {
		all = append(all, c.ID)
		cards[c.ID] = c
	}
	slices.Sort(all)
	return strings.Join(all, " "), cards
}

func TestTheGoalViewFollowsItsPieces(t *testing.T) {
	g, rules := costly(t, 1.5, 0, 0)
	sg, split := splitGate(t)
	split.Cost = 1
	r := &goalRig{t: t, dir: project(t, goalsBlueprint, "builder:implement:1:10"), rules: append(rules, split)}
	r.log = pitest.Use(t, r.rules...)
	r.open()
	d := planned(t, r.f, sg, pc(1), pc(2), pc(3, "p1"))

	// Before the owner's Yes there are no tasks, only the split.
	v := r.view()
	if states(v) != "waiting waiting waiting" || v.Total != 3 || v.Done != 0 || v.Pieces[0].ID != "" || v.Pieces[0].Title != "Add p1 part" ||
		!slices.Equal(v.Pieces[2].Needs, []string{"p1"}) || !v.Ask || v.Why != d.Question {
		t.Fatalf("before the Yes: %+v", v)
	}
	two := 2
	if err := r.f.AnswerWith(d.ID, "yes", "", false, PlanAnswer{Workers: &two}); err != nil {
		t.Fatal(err)
	}
	v = r.waitStates("working working waiting")
	first := v.Pieces[0].ID
	if v.Pieces[0].Worker == "" || v.Pieces[0].Worker == v.Pieces[1].Worker || v.Pieces[2].Worker != "" || !slices.Equal(v.Pieces[2].Needs, []string{first}) || v.Ask {
		t.Fatalf("at work: %+v", v.Pieces)
	}
	// One card and one task: the pieces stand inside it.
	ids, cards := boardCards(r.f)
	if ids != "T-1" || cards["T-1"].Goal == nil || len(cards["T-1"].Goal.Pieces) != 3 {
		t.Fatalf("cards %q", ids)
	}
	if s := r.f.Summary(); s.Open != 1 || s.Done != 0 {
		t.Fatalf("open %d, done %d", s.Open, s.Done)
	}
	r.f.mu.Lock()
	part := r.f.summaryOf(r.f.items[first]).PartOf
	r.f.mu.Unlock()
	if part != "T-1" {
		t.Fatalf("part of %q", part)
	}

	g[0].Open()
	v = r.waitStates("done working working")
	if v.Done != 1 || v.Total != 3 || v.Pieces[0].Cost != 1.5 || v.Spent != 2.5 || v.Pieces[0].Worker == "" {
		t.Fatalf("one done: %+v", v)
	}
	// A retry counts the piece's limits anew, but not what it cost.
	r.f.mu.Lock()
	countAnew(r.f.items[first])
	r.f.spentOn("builder-"+first, 0.5)
	// A copy that has stopped since keeps its name.
	gone := r.f.pieceWorker(&Item{ID: "T-99", Run: &Run{Members: map[string]string{"builder": "builder-9"}}})
	r.f.mu.Unlock()
	if gone != "Builder-9" {
		t.Fatalf("a stopped copy is %q", gone)
	}
	if v = r.view(); v.Pieces[0].Cost != 2 {
		t.Fatalf("after a retry: piece %v, goal %v", v.Pieces[0].Cost, v.Spent)
	}
	g[1].Open()
	g[2].Open()
}

func TestAStoppedGoalShowsItsPiecesWaitingAndContinues(t *testing.T) {
	g := pitest.NewGate(t)
	r := startGoal(t, goalsBlueprint, "", parts(2, g.File), pc(1), pc(2))
	r.waitStates("working working")
	r.stopAndContinue(func() {
		if v := r.view(); !v.Stopped || states(v) != "waiting waiting" || v.Ask || v.Why != "" {
			t.Errorf("stopped: %+v", v)
		}
	})
	if v := r.waitStates("working working"); v.Stopped {
		t.Errorf("continued: %+v", v)
	}
	g.Open()
}

func TestAPieceThatAsksMakesItsGoalWaitOnTheOwner(t *testing.T) {
	g := pitest.NewGate(t)
	r := startGoal(t, goalsBlueprint, "", parts(2, g.File), pc(1), pc(2))
	r.waitStates("working working")
	piece := r.piece(2).ID
	if _, err := r.f.AskOwner("builder", askWords("Which colour?"), nil, piece); err != nil {
		t.Fatal(err)
	}
	if v := r.view(); !v.Ask || v.Why != piece+" waits on you: Which colour?" {
		t.Fatalf("a piece asks: %v %q", v.Ask, v.Why)
	}
	if _, cards := boardCards(r.f); !cards["T-1"].ForYou {
		t.Error("the goal's card does not wait on the owner")
	}
	if _, err := r.f.AskOwner("lead", askWords("Ship it today?"), nil, "T-1"); err != nil {
		t.Fatal(err)
	}
	if v := r.view(); v.Why != "Ship it today?" {
		t.Errorf("the goal's own question: %q", v.Why)
	}
	g.Open()
}

func TestTroubleDroppedAndTheEndOfAGoal(t *testing.T) {
	rules := append([]pitest.Rule{wrong("p1")}, parts(2, "")...)
	r, lead := troubled(t, "true", rules, pc(1), pc(2))
	r.stopped(1)
	r.turn(1)
	if v := r.waitStates("trouble done"); v.Done != 1 || v.Total != 2 {
		t.Fatalf("in trouble: %+v", v)
	}
	r.change(GoalChange{Drop: []string{"p1"}})
	if v := r.view(); states(v) != "dropped done" || v.Done != 1 || v.Total != 1 {
		t.Fatalf("dropped: %+v", v)
	}
	lead.Open()
	d := r.card("merge")
	if v := r.view(); !v.Ask || v.Why != d.Question {
		t.Fatalf("the merge card: %q", v.Why)
	}
	r.answer(d, "yes", "")
	r.merged()
	if v := r.view(); v.Ask || v.Why != "" || v.Done != 1 {
		t.Fatalf("finished: %+v", v)
	}

	// In the archive too only the goal is listed; a whole id finds a piece.
	for _, id := range []string{"T-2", "T-3", "T-1"} {
		if err := r.f.archive(id); err != nil {
			t.Fatal(err)
		}
	}
	older := func() {
		t.Helper()
		all, n := r.f.Older("", 10)
		if n != 1 || all[0].ID != "T-1" || all[0].Goal == nil || states(all[0].Goal) != "dropped done" {
			t.Fatalf("older: %d %+v", n, all)
		}
		if one, n := r.f.Older("t-3", 10); !slices.ContainsFunc(one, func(s *ItemSummary) bool { return s.ID == "T-3" && s.PartOf == "T-1" }) {
			t.Fatalf("T-3 typed: %d found", n)
		}
		if it := item(t, r.f, "T-1"); it.View == nil || states(it.View) != "dropped done" || it.View.Pieces[1].Worker == "" {
			t.Fatalf("the opened goal: %+v", it.View)
		}
		if s := r.f.Summary(); s.Done != 1 || s.Older != 1 {
			t.Fatalf("done %d, older %d", s.Done, s.Older)
		}
	}
	older()
	r.restart()
	older()
}

// why waits until the goal's view says a sentence that holds sub.
func (r *goalRig) why(sub string) {
	r.t.Helper()
	waitFor(r.t, "why: "+sub, func() bool { r.f.wakeScale(); return strings.Contains(r.view().Why, sub) })
	if v := r.view(); v.Why != r.limitOf("T-1") {
		r.t.Errorf("the view says %q, the goal's line %q", v.Why, r.limitOf("T-1"))
	}
}

func TestTheGoalViewSaysWhyAtItsCap(t *testing.T) {
	g, rules := costly(t, 0, 0)
	r := cappedGoal(t, 1, 100, rules, 1, pc(1), pc(2))
	r.waitStates("working waiting")
	r.spendPast()
	r.card("cap")
	r.why("spending cap")
	if !r.view().Ask {
		t.Error("the cap card waits on the owner")
	}
	g[0].Open()
	g[1].Open()
}

func TestTheGoalViewSaysWhyItRests(t *testing.T) {
	rules := append([]pitest.Rule{reportRule, {Match: "Add p1 part", Fail: chatGPTLimit, Once: true}}, parts(1, "")...)
	r := startGoal(t, goalsBlueprint, "", rules, pc(1))
	restingGoal(t, r)
	r.why("Resting until ")
}

func TestTheGoalViewSaysWhyFewerWorkersRun(t *testing.T) {
	t.Cleanup(func() { fakeFree.Store(0) })
	fakeFree.Store(-1)
	r := startGoal(t, goalsBlueprint, "", append([]pitest.Rule{reportRule}, parts(2, "")...), pc(1), pc(2))
	r.why("free memory is below 0.5 GB")
}

func TestTheGoalViewSaysWhyItIsPausedForTrouble(t *testing.T) {
	rules := append([]pitest.Rule{wrong("p1")}, parts(2, "")...)
	rules = append([]pitest.Rule{{Match: troubleAsk, Reply: "I will think about it."}, reportRule}, rules...)
	r := startGoal(t, goalsBlueprint, "true", rules, pc(1), pc(2))
	d := r.card("pieces")
	if v := r.view(); !v.Ask || v.Why != d.Question || !strings.Contains(v.Why, "is paused") {
		t.Fatalf("paused: %q", v.Why)
	}
}

// A piece's task has a clipped title; the view shows the piece's whole one,
// until the task is renamed.
func TestTheGoalViewShowsAPiecesWholeTitle(t *testing.T) {
	g := pitest.NewGate(t)
	long := pc(1)
	long.Title = "Add p1 part: translate the error messages so that a person can read them"
	r := startGoal(t, goalsBlueprint, "", parts(2, g.File), long, pc(2))
	v := r.waitStates("working working")
	if v.Pieces[0].Title != long.Title {
		t.Fatalf("the title is %q", v.Pieces[0].Title)
	}
	if _, err := r.f.EditTaskByOwner(v.Pieces[0].ID, "Translate the errors", ""); err != nil {
		t.Fatal(err)
	}
	if v = r.view(); v.Pieces[0].Title != "Translate the errors" {
		t.Fatalf("renamed: %q", v.Pieces[0].Title)
	}
	g.Open()
}

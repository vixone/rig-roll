package factory

import (
	"math"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A goal can run without a spending cap (T-307): 0 on its plan card or its
// cap card means no cap.

// saysNoCap says that a line tells there is no cap, and never shows one of $0.
func saysNoCap(t *testing.T, what, line string) {
	t.Helper()
	if !strings.Contains(line, "no spending cap") || strings.Contains(line, "$0 ") || strings.Contains(line, "of $0") || strings.Contains(line, "$0 spending") {
		t.Errorf("%s: %q", what, line)
	}
}

func TestAPlanCardsZeroCapStartsAGoalWithNoCap(t *testing.T) {
	dir := goalProject(t)
	g, rule := splitGate(t)
	pitest.Use(t, rule)
	f := open(t, dir)
	d := planned(t, f, g, pc(1), pc(2))
	zero := 0.0
	if err := f.AnswerWith(d.ID, "yes", "", false, PlanAnswer{Cap: &zero}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the pieces", func() bool { return len(pieceTasks(t, f, "T-1")) == 2 })
	it := item(t, f, "T-1")
	if it.Goal.Cap != 0 || it.Decisions[0].Plan.Cap != 0 {
		t.Fatalf("cap %v, on the card %v", it.Goal.Cap, it.Decisions[0].Plan.Cap)
	}
	saysNoCap(t, "the answered card", it.Decisions[0].Question)
	started := ""
	for _, b := range it.Blocks {
		if strings.HasPrefix(b.Text, "Started ") {
			started = b.Text
		}
	}
	saysNoCap(t, "the started line", started)
}

func TestACapCardsZeroLiftsTheCap(t *testing.T) {
	g, rules := costly(t, 1.5, 3, 3)
	r := cappedGoal(t, 1, 2, rules, 1, pc(1), pc(2), pc(3))
	r.waitSaid("Add p1 part", 1)
	g[0].Open()
	d := r.card("cap")
	for _, bad := range []float64{-1, math.NaN(), math.Inf(1)} {
		err := r.f.AnswerWith(d.ID, "yes", "", false, PlanAnswer{Cap: &bad})
		if err == nil || !strings.Contains(err.Error(), "0 for no limit") {
			t.Fatal(bad, err)
		}
	}
	zero := 0.0
	if err := r.f.AnswerWith(d.ID, "yes", "", false, PlanAnswer{Cap: &zero}); err != nil {
		t.Fatal(err)
	}
	for _, x := range r.goal().Decisions {
		if x.ID == d.ID {
			saysNoCap(t, "the answered card", x.Question)
		}
	}
	g[1].Open()
	g[2].Open()
	waitFor(t, "the other pieces", func() bool { return r.pieceDone(2) && r.pieceDone(3) })
	r.waitSaid(reportAsk, 1)
	if it := r.goal(); it.Goal.Cap != 0 || it.GoalSpent < 8 || openCaps(it) != 0 {
		t.Fatalf("cap %v, spent %v, %d cards", it.Goal.Cap, it.GoalSpent, openCaps(it))
	}
}

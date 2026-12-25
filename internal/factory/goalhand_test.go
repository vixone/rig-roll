package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A piece is built in its goal's team, within the goal's worker number and cap.
func TestAPieceIsNotHandedOver(t *testing.T) {
	sg, split := splitGate(t)
	_, rules := builtPieces(t, 2)
	pitest.Use(t, append([]pitest.Rule{split}, rules...)...)
	f := open(t, goalProject(t))
	d := planned(t, f, sg, pc(1), pc(2))
	one := 1
	if err := f.AnswerWith(d.ID, "yes", "", false, PlanAnswer{Workers: &one}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "one piece at work", func() bool { return len(pieceTasks(t, f, "T-1")) == 2 && atWork(f) == 1 })
	p := pieceTasks(t, f, "T-1")[1]
	if _, err := f.CanHand(p.ID); err == nil || !strings.Contains(err.Error(), "piece of T-1") {
		t.Errorf("hand over the waiting piece %s: %v", p.ID, err)
	}
}

// Work handed over goes back as one branch, which a goal has not.
func TestATaskHandedToAGoalsTeamIsNoGoal(t *testing.T) {
	_, split := splitGate(t)
	_, rules := builtPieces(t, 1)
	pitest.Use(t, append([]pitest.Rule{split}, rules...)...)
	f := open(t, goalProject(t))
	id, err := f.OpenHanded("Add p1 part", "From another team", Origin{Handed: true, Key: "k"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a split or a branch", func() bool { return splitRunning(f) || item(t, f, id).Branch != "" })
	if splitRunning(f) {
		t.Errorf("%s was handed over, and the Lead is asked to split it", id)
	}
}

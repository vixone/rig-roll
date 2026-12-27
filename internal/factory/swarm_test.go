package factory

import (
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A goal handed over by a linked team is split, built and checked as any
// goal, and goes back as one branch with no merge card.

var fromA = Origin{Factory: "a", FactoryName: "A", Task: "T-7", Handed: true, Key: "0123456789abcdef", Base: "sent"}

// handedGoal hands a goal of two pieces to a new goals team and answers its
// plan card.
func handedGoal(t *testing.T, check string, rules ...pitest.Rule) *Factory {
	t.Helper()
	dir := project(t, goalsReviewed, "builder:implement:1:10", "reviewer:review")
	git(t, dir, "branch", "sent")
	sg, split := splitGate(t)
	pitest.Use(t, append(append(rules, parts(2, "")...), split, pitest.Rule{Match: "Review it.", Reply: "Fine.\nVERDICT: ready"})...)
	f := open(t, dir)
	if check != "" {
		if err := f.PatchConfig(ConfigPatch{Check: &check}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.OpenHanded("Build the whole thing", "From A T-7: the whole", fromA); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the split turn", func() bool { return leadRunning(f, "split") })
	if _, err := f.GoalSplit("lead", "", []Piece{pc(1), pc(2, "p1")}); err != nil {
		t.Fatal(err)
	}
	sg.Next()
	d := cardShown(t, f, "T-1", "plan")
	if got, _ := f.TheirTask("T-1", "0123456789abcdef"); !got.Asks {
		t.Errorf("with the plan card open, the giving team reads %+v", got)
	}
	if err := f.AnswerWith(d.ID, "yes", "", false); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestAHandedGoalGoesBackAsOneBranchWithNoMergeCard(t *testing.T) {
	f := handedGoal(t, "", reportRule)
	waitFor(t, "it to be handed back", func() bool { return item(t, f, "T-1").Ended == EndHandedBack })
	it := item(t, f, "T-1")
	for _, d := range it.Decisions {
		if d.Kind == "merge" {
			t.Errorf("a merge card: %q", d.Question)
		}
	}
	theirs, ok := f.TheirTask("T-1", "0123456789abcdef")
	if !ok || theirs.Branch != "rig-roll/goal-T-1" || theirs.Asks || !strings.Contains(theirs.Report, "Built and checked.") {
		t.Fatalf("the giving team reads %+v", theirs)
	}
	if got := git(t, f.Project, "show", theirs.Branch+":p1.txt") + git(t, f.Project, "show", theirs.Branch+":p2.txt"); !strings.Contains(got, "p1") || !strings.Contains(got, "p2") {
		t.Errorf("the branch holds %q", got)
	}
	if got := git(t, f.Project, "branch", "--list", "rig-roll/T-*"); strings.TrimSpace(got) != "" {
		t.Errorf("piece branches are left: %s", got)
	}
	if got := git(t, f.Project, "log", "--format=%s", "sent"); strings.Contains(got, "p1") {
		t.Errorf("merged here: %s", got)
	}
}

func TestAHandedGoalThatDidNotPassSaysSoInItsReport(t *testing.T) {
	// The two pieces pass their check, the whole does not.
	runs := filepath.Join(t.TempDir(), "runs")
	f := handedGoal(t, "echo . >>"+runs+"; test $(wc -l <"+runs+") -le 2",
		pitest.Rule{Match: "The end of this goal failed", Reply: "Only you can settle it."},
		pitest.Rule{Match: "Fix the end of T-1", Reply: "Tried."},
		reportRule)
	waitFor(t, "a card about the goal", func() bool {
		d := pending(item(t, f, "T-1"))
		return d != nil && d.Kind == "goal"
	})
	d := pending(item(t, f, "T-1"))
	if all := d.Question + d.Why + d.Yes + d.No + strings.Join(d.Evidence, " "); strings.Contains(all, "merge") || !strings.Contains(d.Yes, "back to A") {
		t.Errorf("the card says %q", all)
	}
	if err := f.AnswerWith(d.ID, "yes", "", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "it to be handed back", func() bool { return item(t, f, "T-1").Ended == EndHandedBack })
	if theirs, _ := f.TheirTask("T-1", "0123456789abcdef"); !strings.Contains(theirs.Report, "Not reviewed") {
		t.Errorf("the report is %q", theirs.Report)
	}
}

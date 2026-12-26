package factory

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
)

// A goal in auto mode starts by itself, and its plan proposes the numbers its
// text names (goalnumbers.go).

// everyBuildHeld keeps every piece's builder at work.
func everyBuildHeld(t *testing.T) pitest.Rule {
	return pitest.Rule{Match: "of goal T-1", Reply: "Built.", Until: pitest.NewGate(t).File}
}

func autoSwitch(t *testing.T, f *Factory, on bool) {
	t.Helper()
	if err := f.PatchConfig(ConfigPatch{Auto: &on}); err != nil {
		t.Fatal(err)
	}
}

// startedByItself waits until auto mode answered the goal's plan card and the
// pieces are tasks, and returns the card.
func startedByItself(t *testing.T, f *Factory) *Decision {
	t.Helper()
	waitFor(t, "the pieces of T-1", func() bool { return released(item(t, f, "T-1")) })
	d := lastKind(item(t, f, "T-1"), "plan")
	if d.Answer != "yes" || !d.Auto || d.By != "auto" || d.To != "" {
		t.Fatalf("plan card: answer %q, auto %v, by %q, to %q", d.Answer, d.Auto, d.By, d.To)
	}
	return d
}

func TestInAutoModeAGoalStartsByItselfAndCanBeStopped(t *testing.T) {
	g, rule := splitGate(t)
	pitest.Use(t, rule, everyBuildHeld(t))
	f := open(t, goalProject(t))
	autoSwitch(t, f, true)
	f.Say("lead", "Build the whole thing", "")
	waitFor(t, "the split turn", func() bool { return leadRunning(f, "split") })
	said, err := f.GoalSplit("lead", "", []Piece{pc(1), pc(2), pc(3, "p1")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said, "Auto mode is on") {
		t.Errorf("the split's reply: %s", said)
	}
	g.Next()
	d := startedByItself(t, f)
	for _, want := range []string{"3 pieces", "6 workers", "$100"} {
		if !strings.Contains(d.Question, want) {
			t.Errorf("the card lacks %q: %s", want, d.Question)
		}
	}
	if len(d.Evidence) < 3 || !strings.Contains(strings.Join(d.Evidence, "\n"), "Add p3 part") {
		t.Errorf("evidence %q", d.Evidence)
	}
	if cards := f.PhoneCards(); len(cards) != 0 {
		t.Errorf("phone cards %+v", cards)
	}
	if _, err := f.StopTask("lead", "T-1", "enough"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the goal and its pieces to stop", func() bool {
		for _, p := range pieceTasks(t, f, "T-1") {
			if p.Lane != LaneStopped {
				return false
			}
		}
		return item(t, f, "T-1").Lane == LaneStopped
	})
}

func TestAutoModeSwitchedOnStartsAnOpenPlanCard(t *testing.T) {
	for _, way := range []string{"settings", "reload", "restart"} {
		t.Run(way, func(t *testing.T) {
			dir := goalProject(t)
			g, rule := splitGate(t)
			pitest.Use(t, rule, everyBuildHeld(t))
			f := open(t, dir)
			planned(t, f, g, pc(1), pc(2)) // auto mode off: the owner is asked
			if n := taskCount(f); n != 1 {
				t.Fatalf("%d tasks before a Yes", n)
			}
			on := true
			switch way {
			case "settings":
				autoSwitch(t, f, true)
			case "reload":
				if err := ofs.SetSwitches(DefDir(dir), nil, &on); err != nil {
					t.Fatal(err)
				}
				if err := f.Reload(); err != nil {
					t.Fatal(err)
				}
			case "restart":
				f.Close()
				if err := ofs.SetSwitches(DefDir(dir), nil, &on); err != nil {
					t.Fatal(err)
				}
				f = open(t, dir)
			}
			startedByItself(t, f)
		})
	}
}

func TestAHandedGoalDoesNotStartByItself(t *testing.T) {
	g, rule := splitGate(t)
	pitest.Use(t, rule)
	f := open(t, goalProject(t))
	planned(t, f, g, pc(1))
	f.mu.Lock()
	f.items["T-1"].Origin = &Origin{Factory: "a", Task: "T-9", Handed: true}
	f.mu.Unlock()
	autoSwitch(t, f, true)
	if d := pending(item(t, f, "T-1")); d == nil || d.Kind != "plan" {
		t.Fatalf("the plan card of a handed goal was answered: %+v", lastKind(item(t, f, "T-1"), "plan"))
	}
}

func TestInAutoModeTheDailyLimitStillHoldsAGoal(t *testing.T) {
	g, rule := splitGate(t)
	pitest.Use(t, rule)
	f := open(t, goalProject(t))
	autoSwitch(t, f, true)
	f.Say("lead", "Build the whole thing", "")
	waitFor(t, "the split turn", func() bool { return leadRunning(f, "split") })
	one := 1.0
	f.mu.Lock()
	f.st.Config.SpendLimit = &one
	f.st.Spend = map[string]float64{today(): 5}
	f.mu.Unlock()
	if _, err := f.GoalSplit("lead", "", []Piece{pc(1)}); err != nil {
		t.Fatal(err)
	}
	g.Next()
	waitFor(t, "the spend card", func() bool {
		d := pending(item(t, f, "T-1"))
		return d != nil && d.Kind == "spend"
	})
	if n := taskCount(f); n != 1 {
		t.Errorf("%d tasks past the limit", n)
	}
	more := 100.0
	if err := f.PatchConfig(ConfigPatch{SpendLimit: &more}); err != nil {
		t.Fatal(err)
	}
	startedByItself(t, f)
}

func TestThePlanProposesTheNumbersTheGoalNames(t *testing.T) {
	g, rule := splitGate(t)
	pitest.Use(t, rule)
	dir := project(t, goalsBlueprint, "builder:implement:1:3")
	f := open(t, dir)
	f.Say("lead", "Build it with 20  Workers and\nno cap.", "")
	waitFor(t, "the split turn", func() bool { return leadRunning(f, "split") })
	split := func(said PlanSaid) error {
		_, err := f.GoalSplit("lead", "", []Piece{pc(1)}, said)
		return err
	}
	if err := split(PlanSaid{Cap: &SaidNumber{0, "remove the cap"}}); err == nil || !strings.Contains(err.Error(), "remove the cap") {
		t.Fatalf("words the goal does not have: %v", err)
	}
	if item(t, f, "T-1").Goal != nil {
		t.Fatal("a refused split filed something")
	}
	if err := split(PlanSaid{Workers: &SaidNumber{20, "20 workers"}, Cap: &SaidNumber{0, "no cap"}}); err != nil {
		t.Fatal(err)
	}
	g.Next()
	d := cardShown(t, f, "T-1", "plan")
	if d.Plan.Workers != 3 || d.Plan.Cap != 0 {
		t.Fatalf("plan numbers %+v", d.Plan)
	}
	all := strings.Join(d.Evidence, "\n")
	for _, want := range []string{`"20 workers"`, "lowered from 20 to 3", `"no cap"`} {
		if !strings.Contains(all, want) {
			t.Errorf("the card lacks %q:\n%s", want, all)
		}
	}
}

func TestWordsOnAnEarlierPlanCountAsTheGoals(t *testing.T) {
	g, rule := splitGate(t)
	pitest.Use(t, rule)
	f := open(t, goalProject(t))
	d := planned(t, f, g, pc(1))
	if err := f.Answer(d.ID, "other", "Use 2 workers, cap $1,000."); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second split turn", func() bool { return leadRunning(f, "split") })
	if _, err := f.GoalSplit("lead", "", []Piece{pc(1)}, PlanSaid{Workers: &SaidNumber{2, "2 workers"}, Cap: &SaidNumber{1000, "cap $1,000"}}); err != nil {
		t.Fatal(err)
	}
	g.Next()
	if d := cardShown(t, f, "T-1", "plan"); d.Plan.Workers != 2 || d.Plan.Cap != 1000 {
		t.Fatalf("plan numbers %+v", d.Plan)
	}
}

// Without words the plan proposes the usual numbers, the workers no more than
// the builder's highest, and says so.
func TestAPlanWithoutNamedNumbersKeepsTheUsualOnes(t *testing.T) {
	g, rule := splitGate(t)
	pitest.Use(t, rule)
	f := open(t, project(t, goalsBlueprint, "builder:implement:1:2"))
	d := planned(t, f, g, pc(1))
	if d.Plan.Workers != 2 || d.Plan.Cap != 100 {
		t.Fatalf("plan numbers %+v", d.Plan)
	}
	if all := strings.Join(d.Evidence, "\n"); !strings.Contains(all, "not the usual 6") {
		t.Errorf("the card does not say the number was lowered:\n%s", all)
	}
}

func TestANumberNeedsWordsThatNameIt(t *testing.T) {
	goal := "Ten workers on it, 10 workers. Spend at most $1,000.50, maybe 2k dollars later. Fix T-7. No capital letters. Twenty-five pages."
	for _, c := range []struct {
		cap    bool
		number float64
		words  string
		ok     bool
	}{
		{false, 10, "10 workers", true},
		{false, 10, "ten  WORKERS", true},
		{false, 0, "0 workers", false}, // inside "10 workers"
		{false, 9, "10 workers", false},
		{false, 7, "Fix T-7", false}, // names no workers
		{false, 2.5, "10 workers", false},
		{false, 10, "12 workers", false}, // not in the goal
		{true, 1000.5, "$1,000.50", true},
		{true, 1, "$1", false}, // cut out of $1,000.50
		{true, 1000, "$1,000", false},
		{true, 2000, "2k dollars", true},
		{true, 2, "2k dollars", false},
		{true, 10, "10 workers", false}, // no money named
		{true, 0, "No cap", false},      // inside "No capital"
		{true, 0, "Spend at most", false},
		{true, math.Inf(1), "Spend at most", false},
		{true, -1, "Spend at most", false},
		{true, 100, "", false},
	} {
		err := checkSaid([]string{goal}, c.cap, SaidNumber{c.number, c.words})
		if (err == nil) != c.ok {
			t.Errorf("cap %v, %v from %q: %v", c.cap, c.number, c.words, err)
		}
	}
	for _, words := range []string{"no cap", "no spending cap", "Remove the cap", "uncapped", "unlimited budget", "cap 0", "cap of $0", "without a cap"} {
		if err := checkSaid([]string{"Do it, " + words + "."}, true, SaidNumber{0, words}); err != nil {
			t.Errorf("%q: %v", words, err)
		}
	}
	if err := checkSaid([]string{"cap $0.50"}, true, SaidNumber{0, "cap $0"}); err == nil {
		t.Error("cap $0 cut out of $0.50 was taken for no cap")
	}
}

// A message on the goal is the owner's words too. One sent while the Lead
// splits waits for that turn to end, so the split's reply tells it.
func TestAMessageOnTheGoalCountsAsItsWords(t *testing.T) {
	g, rule := splitGate(t)
	pitest.Use(t, rule, everyBuildHeld(t))
	f := open(t, goalProject(t))
	autoSwitch(t, f, true)
	f.Say("lead", "Build the whole thing", "")
	waitFor(t, "the split turn", func() bool { return leadRunning(f, "split") })
	if _, err := f.Say("lead", "Cap it at $20.", "T-1"); err != nil {
		t.Fatal(err)
	}
	said, err := f.GoalSplit("lead", "", []Piece{pc(1)})
	if err != nil || !strings.Contains(said, "Cap it at $20.") || !strings.Contains(said, "goal_split again") {
		t.Fatalf("the split's reply does not tell the message: %q %v", said, err)
	}
	if _, err := f.GoalSplit("lead", "", []Piece{pc(1)}, PlanSaid{Cap: &SaidNumber{20, "Cap it at $20"}}); err != nil {
		t.Fatal(err)
	}
	g.Next()
	if d := startedByItself(t, f); d.Plan.Cap != 20 {
		t.Fatalf("plan numbers %+v", d.Plan)
	}
}

func TestInAutoModeASpentOrStuckGoalStillAsks(t *testing.T) {
	stillAsks := func(t *testing.T, r *goalRig, kind string) {
		t.Helper()
		if d := r.card(kind); d.Auto || d.To != "" {
			t.Errorf("the %s card: auto %v, held for %q", kind, d.Auto, d.To)
		}
	}
	t.Run("cap", func(t *testing.T) {
		g, rules := costly(t, 1.5, 0)
		r := cappedGoal(t, 1, 2, rules, 1, pc(1), pc(2))
		autoSwitch(t, r.f, true)
		r.waitSaid("Add p1 part", 1)
		g[0].Open()
		stillAsks(t, r, "cap")
	})
	t.Run("paused", func(t *testing.T) {
		gate := filepath.Join(t.TempDir(), "gate")
		rules, pieces := eight(3, gate)
		r, _ := troubled(t, "true", rules, pieces...)
		autoSwitch(t, r.f, true)
		for _, n := range []string{"1", "2", "3"} {
			openGate(t, gate+n)
		}
		stillAsks(t, r, "pieces")
	})
	t.Run("failed end", func(t *testing.T) {
		g := pitest.NewGate(t)
		rules := append([]pitest.Rule{reportRule,
			{Match: "The end of this goal failed", Reply: "Only the owner can settle it."},
			{Match: "Fix the end of", Reply: "No idea."},
		}, parts(1, g.File)...)
		r := startGoal(t, goalsBlueprint, "test ! -f bad.txt", rules, pc(1))
		autoSwitch(t, r.f, true)
		r.onMain("bad.txt", "bad\n")
		g.Open()
		stillAsks(t, r, "goal")
	})
}

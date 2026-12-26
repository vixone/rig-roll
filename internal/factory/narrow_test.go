package factory

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// shaped is pieces in steps of these sizes, each needing the first piece of
// the step before.
func shaped(sizes ...int) []Piece {
	var out []Piece
	before, n := "", 0
	for _, size := range sizes {
		first := n + 1
		for range size {
			n++
			if before == "" {
				out = append(out, pc(n))
			} else {
				out = append(out, pc(n, before))
			}
		}
		before = pc(first).Key
	}
	return out
}

func TestANarrowPlaceHoldsManyPiecesUp(t *testing.T) {
	line, narrow := spreadLine(shaped(11, 1, 51, 19, 1, 1), 6, "")
	want := "Side by side: 11, then 1, then 51, 19, 1, 1. Narrow place in step 2: only p12 (Add p12 part) can run while 72 pieces wait."
	if !narrow || line != want {
		t.Errorf("Slop's split (narrow %v):\n%s\nwant\n%s", narrow, line, want)
	}
	if line, _ := spreadLine(shaped(2, 10), 6, ""); !strings.Contains(line, "only p1 (Add p1 part) and p2 (Add p2 part) can run") {
		t.Errorf("two pieces:\n%s", line)
	}
	// Under half of ten workers is up to four pieces; three are named.
	line, _ = spreadLine(shaped(4, 10), 10, "")
	if want := "Narrow place in step 1: only p1 (Add p1 part), p2 (Add p2 part), p3 (Add p3 part) and 1 more can run while 10 pieces wait."; !strings.Contains(line, want) {
		t.Errorf("four pieces:\n%s", line)
	}
	for name, sizes := range map[string][]int{
		"one gathering piece at the end": {20, 1},
		"a short chain":                  {1, 1, 1, 1, 1, 1},
		"one piece":                      {1},
		"half of the workers":            {3, 30},
	} {
		if line, narrow := spreadLine(shaped(sizes...), 6, "Because."); narrow || strings.Contains(line, "Narrow") || strings.Contains(line, "Because") {
			t.Errorf("%s: %s", name, line)
		}
	}
}

func TestANarrowSplitIsFiledOnlyWithAReason(t *testing.T) {
	dir := goalProject(t)
	g, rule := splitGate(t)
	log := pitest.Use(t, rule)
	f := open(t, dir)
	f.Say("lead", "Build the whole thing", "")
	waitFor(t, "the split turn", func() bool { return leadRunning(f, "split") })

	narrow := shaped(1, 6)
	const spread = "Side by side: 1, then 6. Narrow place in step 1: only p1 (Add p1 part) can run while 6 pieces wait."
	said := func(want string) int {
		n := 0
		for _, b := range item(t, f, "T-1").Blocks {
			if b.Who == "rig-roll" && b.Text == want {
				n++
			}
		}
		return n
	}
	for _, reason := range []string{"", "  \n "} {
		_, err := f.GoalSplit("lead", "", narrow, PlanSaid{Reason: reason})
		if err == nil {
			t.Fatal("a narrow split with no reason was filed")
		}
		for _, w := range []string{"Nothing was filed", spread, "reason", "first draft"} {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%q lacks %q", err, w)
			}
		}
		if it := item(t, f, "T-1"); it.Goal != nil || said(spread) != 0 {
			t.Fatalf("a refused split filed %+v", it.Goal)
		}
	}
	out, err := f.GoalSplit("lead", "", narrow, PlanSaid{Reason: "  Each piece\n reads p1's names "})
	if err != nil {
		t.Fatal(err)
	}
	line := spread + " The Lead's reason: Each piece reads p1's names."
	if !strings.Contains(out, line) {
		t.Errorf("the answer: %s", out)
	}
	// In the chat before there is any card, so a plan that starts without one
	// has said it too.
	if it := item(t, f, "T-1"); pending(it) != nil || said(line) != 1 {
		t.Errorf("the chat says it %d times: %+v", said(line), it.Blocks)
	}
	g.Next()
	if d := cardShown(t, f, "T-1", "plan"); d.Evidence[0] != line {
		t.Errorf("the card: %v", d.Evidence)
	}
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), "A narrow place is") || !strings.Contains(string(b), "first draft") {
		t.Errorf("the split turn does not say what a narrow place is:\n%s", b)
	}
}

func TestOnlyATeamWithoutGoalsPutsSharedGroundworkFirst(t *testing.T) {
	pitest.Use(t)
	const first = "Shared groundwork goes first, and only the parts built on it need it."
	if got := splitText(t, open(t, fromTemplate(t, "../../templates/swarm")), "lead"); strings.Contains(got, first) || !strings.Contains(got, "as the split turn says") {
		t.Errorf("a swarm's Lead is told:\n%s", got)
	}
	if got := splitText(t, open(t, fromTemplate(t, "../../templates/starter")), "lead"); !strings.Contains(got, first) {
		t.Errorf("a team without goals is told:\n%s", got)
	}
}

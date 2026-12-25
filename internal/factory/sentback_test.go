package factory

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// sb is a move as the moves log has it, with its reason; the time is that many seconds after
// 10:00:00 on one day.
func sb(second int, task, from, to, why string) MoveLine {
	l := mv(fmt.Sprintf("2026-12-20T10:%02d:%02dZ", second/60, second%60), task, from, to)
	l.Why = why
	return l
}

// sentBackMoves is every shape of a move to Building, one task each.
func sentBackMoves() []MoveLine {
	const done, clash = "Review is done.", "Fixing a clash with hub in a.go."
	rv, b, m, lead, owner := LaneReviewing, LaneBuilding, LaneMerging, LaneLead, LaneOwner
	hand := sb(95, "T-20", owner, b, "Moved by you from Waiting on the owner to Building.")
	hand.Who = "you"
	return []MoveLine{
		// Verdicts: through the Lead, straight, and a clash fix not approved.
		sb(1, "T-1", b, rv, "Build is done."), sb(2, "T-1", rv, lead, done), sb(2, "T-1", lead, b, done),
		sb(3, "T-1", b, rv, "Build is done."), sb(4, "T-1", rv, b, done),
		sb(5, "T-2", b, rv, ""), sb(10, "T-2", rv, m, done), sb(10, "T-2", m, b, done),
		// Clashes: found in Review, at the merge, with the Lead, and a refused merge.
		sb(20, "T-3", b, rv, "Build is done."), sb(21, "T-3", rv, b, clash),
		sb(22, "T-4", b, m, "Build is done."), sb(23, "T-4", m, b, clash),
		sb(24, "T-5", rv, lead, done), sb(25, "T-5", lead, b, clash),
		sb(26, "T-6", m, b, "Fixing a merge conflict in a.go."),
		// The same task, one of each.
		sb(27, "T-3", b, rv, "Build is done."), sb(28, "T-3", rv, b, done),
		// Neither: the Lead judged the criteria himself or chose the way, or a card
		// was answered.
		sb(30, "T-10", rv, lead, done), sb(40, "T-10", lead, b, "Sent back to Build: criterion 1 was not met."),
		sb(50, "T-11", rv, lead, done), sb(60, "T-11", lead, b, "The Lead is choosing what comes after review."),
		// A route card the owner answered, as the engine logs it, and one held for
		// the Lead in auto mode: the move to Building does not say who chose.
		sb(61, "T-12", rv, lead, done), sb(61, "T-12", lead, owner, "Where should the run go after review?"),
		sb(62, "T-12", owner, lead, "Going back to the team now."), sb(62, "T-12", lead, b, "Builder is building."),
		sb(67, "T-17", rv, lead, "Waiting on the Lead: Where should the run go after review?"), sb(68, "T-17", lead, b, "Builder is building."),
		sb(63, "T-13", rv, lead, done), sb(64, "T-13", lead, b, "The Lead answered: D-2 → build"),
		sb(65, "T-14", rv, owner, done), sb(66, "T-14", owner, b, "Auto mode answered: Go on?"),
		// Neither: the check of a clash fix failed, a start, and a move by hand.
		sb(70, "T-15", b, m, "Build is done."), sb(70, "T-15", m, b, "Build is done."),
		sb(80, "T-16", LaneWaiting, lead, "Starting."), sb(81, "T-16", lead, b, "Starting."),
		sb(90, "T-20", rv, owner, done), hand,
	}
}

func TestSentBackCountsVerdictsAndClashes(t *testing.T) {
	at := flowAt(t, "2026-12-20T11:00:00Z")
	moves := sentBackMoves()
	p := flowOf(testLanes, FlowAll, at, moves, nil)
	want := []FlowBack{
		{Kind: "verdict", Name: "Sent back by the review's verdict", Count: 4, Worst: "T-1", Times: 2},
		{Kind: "clash", Name: "Sent back for a clash with merged work", Count: 4, Worst: "T-3", Times: 1},
	}
	if !slices.Equal(p.SentBack, want) {
		t.Errorf("sent back:\n%+v\nwant\n%+v", p.SentBack, want)
	}
	// A period that starts between the two moves through the Lead counts the
	// verdict: the moves before it are still read.
	half := []MoveLine{sb(1, "T-1", LaneReviewing, LaneLead, ""), sb(3, "T-1", LaneLead, LaneBuilding, "Going on.")}
	if p := flowBetween(testLanes, flowAt(t, "2026-12-20T10:00:02Z"), at, half, nil); p.SentBack[0].Count != 1 {
		t.Errorf("between the hops: %+v", p.SentBack)
	}
	if p := flowOf(defOfNoImplement(), FlowAll, at, moves, nil); len(p.SentBack) != 0 {
		t.Errorf("no implement stage: %+v", p.SentBack)
	}

	text := flowText(flowOf(testLanes, FlowAll, at, moves, nil), false)
	for _, line := range []string{
		"- Sent back by the review's verdict: 4 times (T-1 most, 2).",
		"- Sent back for a clash with merged work: 4 times (T-3 most, 1).",
	} {
		if !strings.Contains(text, line) {
			t.Errorf("lacks %q in:\n%s", line, text)
		}
	}
	got := sentBackOften(testLanes, moves, []flowTask{{id: "T-1", title: "One"}, {id: "T-3", title: "Three"}}, flowAt(t, "2026-12-20T10:00:00Z"), at)
	often := []string{
		`T-1 "One": 2 times (2 by the review's verdict, 0 for a clash)`,
		`T-3 "Three": 2 times (1 by the review's verdict, 1 for a clash)`,
	}
	if !slices.Equal(got, often) {
		t.Errorf("often: %q", got)
	}
}

func defOfNoImplement() []teamLane {
	return teamLanes(defOf("lead", "find:a:triage", "look:c:review"), true)
}

// A route card sends the task back through the real engine: the owner's answer,
// or auto mode's, is nobody's verdict.
func TestARouteCardsSendBackIsNoVerdict(t *testing.T) {
	for _, auto := range []bool{false, true} {
		t.Run(fmt.Sprintf("auto=%v", auto), func(t *testing.T) {
			dir := project(t, verdictWays, "builder:implement", "reviewer:review")
			// The Lead names no next stage, so the question becomes a card.
			pitest.Use(t, append([]pitest.Rule{{Match: "Choose where the run goes next", Reply: "I cannot say."}}, verdictRules(
				pitest.Rule{Match: `Stage "review"`, Reply: "Not sure.", Once: true},
				pitest.Rule{Match: `Stage "review"`, Reply: "Fine now.\nVERDICT: ready"})...)...)
			f := open(t, dir)
			f.mu.Lock()
			f.st.Config.Auto = auto
			f.mu.Unlock()
			f.Say("lead", "Make it", "")
			if !auto {
				waitFor(t, "route card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "route" })
				if err := f.Answer(pending(item(t, f, "T-1")).ID, "other", "build"); err != nil {
					t.Fatal(err)
				}
			}
			waitFor(t, "merge card", func() bool { return lastKind(item(t, f, "T-1"), "merge") != nil })
			if got := stagesOf(item(t, f, "T-1")); got != "build review build review" {
				t.Fatalf("stages %s", got)
			}
			if p := f.Flow(FlowAll); p.SentBack[0].Count != 0 {
				t.Errorf("counted as a verdict: %+v\nmoves: %+v", p.SentBack, f.readMoves())
			}
		})
	}
}

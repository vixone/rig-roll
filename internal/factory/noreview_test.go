package factory

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A goal's end speaks of a review only in a team with a review stage.

func TestAGoalsEndSpeaksOfAReviewOnlyWithAReviewStage(t *testing.T) {
	for name, c := range map[string]struct {
		blueprint           string
		ask, evidence, back string
		reviewed            bool
	}{
		"no review stage": {goalsBlueprint,
			"If you found something that must be fixed, call goal_split",
			"No report: the goal's end did not pass, so it was skipped.",
			"hands the goal's branch back to A, which checks and merges it", false},
		"a review stage": {goalsReviewed,
			"If the review found something that must be fixed, call goal_split",
			"Not reviewed and no report: the goal's end did not pass, so both were skipped.",
			"hands the goal's branch back to A, which reviews, checks and merges it", true},
	} {
		t.Run(name, func(t *testing.T) {
			rules := append([]pitest.Rule{reportRule, {Match: `Stage "review"`, Reply: "Read it.\nVERDICT: ready"}}, parts(1, "")...)
			r := startGoal(t, c.blueprint, "true", rules, pc(1))
			r.card("merge")
			b, _ := os.ReadFile(r.log)
			var turn string
			for _, line := range strings.Split(string(b), "\n") {
				if strings.Contains(line, `"type":"prompt"`) && strings.Contains(line, reportAsk) {
					turn = line
				}
			}
			if !strings.Contains(turn, c.ask) || strings.Contains(strings.ToLower(turn), "review") != c.reviewed {
				t.Errorf("the report turn: %s", turn)
			}
			r.f.mu.Lock()
			defer r.f.mu.Unlock()
			failed := &Item{Goal: &Goal{}}
			if got := r.f.goalHandedReport(failed); got != c.evidence {
				t.Errorf("evidence %q", got)
			}
			handed := &Item{Goal: &Goal{}, Origin: &Origin{Handed: true, FactoryName: "A"}}
			if _, _, then := r.f.goalAfter(handed); !strings.Contains(then, c.back) {
				t.Errorf("after a handed goal: %q", then)
			}
		})
	}
}

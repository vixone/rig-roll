package hub

// The mark "not for merging" on a task handed to another team (T-385).

import (
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// The mark goes along, and what is set or removed here while the other team
// has the task counts when its work comes back.
func TestTheMarkGoesAlongAndHoldsOnTheWayBack(t *testing.T) {
	for _, keep := range []bool{true, false} {
		work := pitest.NewGate(t)
		rules := crewRules(0)
		rules[0].Until = work.File
		h, a, b := crewHub(t, false, rules)
		id := keptTask(t, a, "Study the parser")
		if _, err := h.Hand("a", "B", []string{id}, "", "", !keep); err != nil {
			t.Fatal(err)
		}
		theirs := item(t, b, "T-1")
		if theirs.NoMerge == keep || theirs.Origin.NoMerge == keep || item(t, a, id).NoMerge == keep {
			t.Fatalf("keep %v: handed %v there, %v here", keep, theirs.NoMerge, item(t, a, id).NoMerge)
		}
		if _, err := a.Mark("you", id, keep); err != nil {
			t.Fatal(err)
		}
		head := gitIn(t, a.Project, "rev-parse", "HEAD")
		work.Open()
		if keep {
			waitFor(t, "kept", func() bool { return item(t, a, id).Ended == factory.EndKept })
			it := item(t, a, id)
			if mergeCardOf(it) != "" || !strings.Contains(it.Summary, it.Branch) || gitIn(t, a.Project, "rev-parse", "HEAD") != head {
				t.Fatalf("ended %q: %q", it.Ended, it.Summary)
			}
			if show := gitIn(t, a.Project, "show", it.Branch+":parser.txt"); show != "parser" {
				t.Fatalf("parser.txt on %s = %q", it.Branch, show)
			}
		} else {
			waitFor(t, "the merge card", func() bool { return mergeCardOf(item(t, a, id)) != "" })
		}
		if got := item(t, b, "T-1").Ended; got != factory.EndHandedBack {
			t.Fatalf("their task ended %q", got)
		}
		h.Close()
	}
}

package factory

import (
	"strings"
	"testing"
)

// A card about a task that is not for merging promises no merge.
func TestTheCardsOfAMarkedTaskPromiseNoMerge(t *testing.T) {
	f := &Factory{}
	it := &Item{ID: "T-1", Title: "Study the timing", NoMerge: true, Branch: "rig-roll/T-1", Goal: &Goal{}}
	w := f.goalWords(it, "Its check fails.")
	if !strings.Contains(w.Question, "Keep it as it is?") || !strings.Contains(w.Yes, "nothing is merged") {
		t.Errorf("goal card: %q %q", w.Question, w.Yes)
	}
	if err := w.check(); err != nil {
		t.Error(err)
	}
	if yes := HandWords("T-1", it.Title, "Lab", "Study it.", true).Yes; !strings.Contains(yes, "nothing is merged") || strings.Contains(yes, "merge card") {
		t.Errorf("hand card: %q", yes)
	}
	if yes := HandWords("T-1", it.Title, "Lab", "Study it.", false).Yes; !strings.Contains(yes, "merge card") {
		t.Errorf("hand card: %q", yes)
	}
}

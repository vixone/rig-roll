package factory

import (
	"slices"
	"testing"
)

// The phone gets every card that waits on the owner, also two of one task,
// and is told what became of each (8.11).
func TestTheCardsForThePhone(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	f.mu.Lock()
	it := &Item{ID: "T-9", Kind: "conversation", Title: "Add a parser", State: "waiting"}
	f.items[it.ID] = it
	merge := &Decision{ID: "D-1", Kind: "merge", Question: "Merge?", Evidence: []string{"2 files."},
		Check: &CheckResult{Command: "go test", OK: true}, Criteria: []Criterion{{Text: "It parses.", Mark: "met"}}}
	ask := &Decision{ID: "D-2", Kind: "ask", From: "builder", Question: "Which library?"}
	held := &Decision{ID: "D-3", Kind: "ask", From: "builder", Question: "Which colour?", To: "lead"}
	retro := &Decision{ID: "D-4", Kind: "retro", Question: "Adopt?"}
	it.Decisions = []*Decision{merge, ask, held, retro}
	f.mu.Unlock()

	ids := func() (out []string) {
		for _, c := range f.PhoneCards() {
			out = append(out, c.ID)
		}
		return out
	}
	cards := f.PhoneCards()
	if got := ids(); !slices.Equal(got, []string{"D-1", "D-2", "D-4"}) {
		t.Fatalf("cards: %q", got)
	}
	if c := cards[0]; c.Task != "T-9 Add a parser" || c.Kind != "Merge" || !c.Words ||
		!slices.Equal(c.Facts, []string{"2 files.", "Check passed: go test", "Criterion 1, met: It parses."}) {
		t.Fatalf("merge card: %+v", c)
	}
	if cards[2].Words {
		t.Fatal("a retro proposal takes only Yes or No")
	}
	it.Checking = true
	if got := ids(); !slices.Equal(got, []string{"D-2", "D-4"}) {
		t.Fatalf("while the check runs: %q", got)
	}
	it.Checking = false

	end := func(id, want string) {
		t.Helper()
		got, open := f.PhoneCardEnd("T-9", id)
		if got != want || open != (want == "") {
			t.Errorf("%s: %q, open %v; want %q", id, got, open, want)
		}
	}
	end("D-1", "")
	end("D-3", "")
	merge.Answer, merge.By = "yes", "auto"
	ask.Answer, ask.Text, ask.By = "other", "The old one", "lead"
	held.Withdrawn = true
	retro.Answer, retro.Text, retro.By = "no", "not now", "you"
	end("D-1", "Auto mode answered: Yes")
	end("D-2", "The Lead answered: The old one")
	end("D-3", "Closed, not answered: the task was stopped.")
	end("D-4", "You answered: No. not now")
	end("D-7", "This card is closed.")
	held.Text, held.By = "Moved by hand", "you"
	end("D-3", "Closed, not answered: the task was moved by hand.")
}

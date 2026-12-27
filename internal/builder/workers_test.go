package builder

import (
	"path/filepath"
	"testing"
)

// The New factory chat's numbers on the template "Lead and workers": "a lead
// and 10 workers" keeps one running, "a lead and one worker" is one and one.
func TestTheWorkersTemplateWithOtherNumbers(t *testing.T) {
	for _, c := range []struct {
		copies CopySpec
		want   string
		cap    int
	}{
		{CopySpec{Name: "worker", Highest: new(10)}, "1-10", 11},
		{CopySpec{Name: "worker", Lowest: new(1), Highest: new(1)}, "1-1", 0},
	} {
		b, _ := newBuilder(t, "workers")
		chat, _ := b.Open("factory")
		if _, err := b.ProposeFactory(chat.ID, Proposal{Name: "W", Folder: filepath.Join(t.TempDir(), "w"), Template: "workers", Copies: []CopySpec{c.copies}}); err != nil {
			t.Fatal(err)
		}
		got, _ := b.Get(chat.ID)
		if m := card(t, b, chat.ID); m["worker"] != c.want || m["lead"] != "1-1" || len(m) != 2 || got.Proposal.Cap != c.cap {
			t.Fatalf("card: %v, cap %d", m, got.Proposal.Cap)
		}
	}
}

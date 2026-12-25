package builder

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"rigroll/internal/hub"
)

// The New factory chat's numbers on the template "Lead and workers": "a lead
// and 10 workers" keeps two running, "a lead and one worker" is one and one.
func TestTheWorkersTemplateWithOtherNumbers(t *testing.T) {
	for _, c := range []struct {
		copies CopySpec
		want   string
		cap    int
	}{
		{CopySpec{Name: "worker", Highest: num(10)}, "2-10", 11},
		{CopySpec{Name: "worker", Lowest: num(1), Highest: num(1)}, "1-1", 0},
	} {
		b, _ := newBuilder(t)
		h, err := hub.New(hub.Options{Home: t.TempDir(), Templates: map[string]fs.FS{"workers": os.DirFS("../../templates/workers")}, Order: []string{"workers"}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.Close)
		b.opt.Hub = h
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

package builder

import (
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/ofs"
)

// scalingOf proposes p in a new dialog and launches it: what the card says
// about Scaling, and whether the new team has it on.
func scalingOf(t *testing.T, b *Builder, h *hub.Hub, p Proposal) (said, on bool, made *hub.Created) {
	t.Helper()
	c, _ := b.Open("factory")
	if _, err := b.ProposeFactory(c.ID, p); err != nil {
		t.Fatal(err)
	}
	got, _ := b.Get(c.ID)
	made, err := b.Confirm(c.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return got.Proposal.Scaling, !h.Factory(made.ID).Config().NoScale, made
}

// Asking for several copies is asking for Scaling; anything else starts with
// it off. The card says which before the owner's Yes, and the team's
// factory.yaml keeps it.
func TestSeveralCopiesSwitchScalingOn(t *testing.T) {
	b, h := newBuilder(t)
	for _, c := range []struct {
		name   string
		copies []CopySpec
		want   bool
	}{
		{"none", nil, false},
		{"one", []CopySpec{{Name: "builder", Highest: new(1)}}, false},
		{"several", []CopySpec{{Name: "builder", Highest: new(5)}}, true},
	} {
		folder := filepath.Join(t.TempDir(), c.name)
		said, on, _ := scalingOf(t, b, h, Proposal{Name: c.name, Folder: folder, Template: "starter", Copies: c.copies})
		if said != c.want || on != c.want {
			t.Errorf("%s: the card says %v, the team has %v", c.name, said, on)
		}
		def, err := ofs.Load(factory.DefDir(folder))
		if err != nil {
			t.Fatal(err)
		}
		if def.Scaling != c.want {
			t.Errorf("%s: factory.yaml says %v", c.name, def.Scaling)
		}
	}
}

// A folder that already holds a team keeps that team's switch, and the owner
// is told when the card said otherwise.
func TestAnEarlierTeamsScalingIsSaid(t *testing.T) {
	b, h := newBuilder(t)
	folder := filepath.Join(t.TempDir(), "x")
	_, _, made := scalingOf(t, b, h, tenWorkers(folder, 1))
	if err := h.Remove(made.ID); err != nil {
		t.Fatal(err)
	}
	said, on, made := scalingOf(t, b, h, tenWorkers(folder, 10))
	if !said || on || !strings.Contains(strings.Join(made.Notes, " "), "Scaling is off for the team in this folder") {
		t.Fatalf("card %v, team %v, notes %v", said, on, made.Notes)
	}
}

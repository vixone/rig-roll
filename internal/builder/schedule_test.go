package builder

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

// A research team and its schedule are proposed together: neither exists
// before the owner's Launch, both do after it, and a schedule that cannot be
// read goes back to the builder.
func TestAProposalWithAScheduleMakesBothOnLaunch(t *testing.T) {
	pi := t.TempDir()
	pkg := filepath.Join(pi, "npm", "node_modules", "pi-web-access")
	os.MkdirAll(pkg, 0o755)
	os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"pi-web-access","pi":{"extensions":["./index.js"]}}`), 0o644)
	os.WriteFile(filepath.Join(pkg, "index.js"), []byte("export default function () {}\n"), 0o644)
	os.WriteFile(filepath.Join(pi, "settings.json"), []byte(`{"packages":["npm:pi-web-access"]}`), 0o644)
	pitest.Use(t)
	t.Setenv("RIGROLL_OWNER_PI", pi)
	h, err := hub.New(hub.Options{Home: t.TempDir(), Templates: map[string]fs.FS{"research": os.DirFS("../../templates/research")}, Order: []string{"research"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	b, err := New(Options{Hub: h, URL: "http://127.0.0.1:1", Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	c, _ := b.Open("factory")
	folder := filepath.Join(t.TempDir(), "vacuum")
	p := Proposal{Name: "Vacuum offers", Folder: folder, Template: "research"}
	propose := func(s factory.Schedule) error {
		p.Schedule = &Schedule{Schedule: s}
		_, err := b.ProposeFactory(c.ID, p)
		return err
	}
	text := "Find the top 3 cordless vacuum cleaners in Germany up to 250 EUR."
	for _, bad := range []factory.Schedule{
		{Text: text, Kind: factory.EveryDay, At: "half past eight"},
		{Text: text, Kind: factory.AllTheTime, Pause: 5},
		{Text: text, Kind: factory.EveryDay, At: "08:00", Zone: "Mars/Olympus"},
		{Kind: factory.EveryDay, At: "08:00"},
	} {
		if err := propose(bad); err == nil || !strings.Contains(err.Error(), "schedule") {
			t.Errorf("%+v was taken: %v", bad, err)
		}
	}
	if got, _ := b.Get(c.ID); got.Proposal != nil {
		t.Fatalf("a bad schedule reached the card: %+v", got.Proposal)
	}
	if err := propose(factory.Schedule{Text: text, Kind: factory.EveryDay, At: "08:00"}); err != nil {
		t.Fatal(err)
	}
	got, _ := b.Get(c.ID)
	if got.Proposal.Schedule == nil || got.Proposal.Schedule.Words != "Every day at 08:00" {
		t.Fatalf("the card's schedule: %+v", got.Proposal.Schedule)
	}
	if len(h.Overview().Factories) != 0 {
		t.Fatal("a team exists before Launch")
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Fatal("the folder exists before Launch")
	}

	b.SetZone(c.ID, "Europe/Berlin")
	out, err := b.Confirm(c.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	s := h.Factory(out.ID).Schedules()
	if len(s) != 1 || s[0].Text != text || s[0].At != "08:00" || s[0].Zone != "Europe/Berlin" || !s[0].Enabled {
		t.Fatalf("schedules: %+v (notes %v)", s, out.Notes)
	}
}

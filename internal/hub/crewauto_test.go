package hub

// A crew starts on auto mode, with a link that asks nothing (crewauto.go).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

func askedFirst(t *testing.T, a *factory.Factory, id string) string {
	t.Helper()
	for _, d := range item(t, a, id).Decisions {
		if d.Kind == "link" {
			return d.ID
		}
	}
	return ""
}

// autoNotes counts the lines in a team's activity about auto mode that
// rig-roll switched on for a crew made before.
func autoNotes(f *factory.Factory) (n int) {
	for _, e := range f.Since(0) {
		if e.Kind == "note" && strings.Contains(e.Text, "A crew now starts on auto mode") {
			n++
		}
	}
	return n
}

func TestACrewStartsOnAutoModeAndTakesWorkWithoutACard(t *testing.T) {
	h, _ := crewOwner(t, defined(t, true), crewRules(0)...)
	a := h.Factory("a")
	out, err := h.MakeCrew("a", crewAsked)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Factory(out.ID).Config().Auto || a.Config().Auto {
		t.Fatalf("auto: crew %v, first team %v", h.Factory(out.ID).Config().Auto, a.Config().Auto)
	}
	if said := strings.Join(out.Notes, "\n"); strings.Count(said, "Auto mode is on") != 1 {
		t.Fatalf("notes %q", said)
	}
	if ls := h.Links(); len(ls) != 1 || ls[0].Ask {
		t.Fatalf("links %+v", ls)
	}

	id := keptTask(t, a, "Build the parser")
	if _, err := h.Hand("a", "A crew", []string{id}, "", ""); err != nil {
		t.Fatal(err)
	}
	if card := askedFirst(t, a, id); card != "" {
		t.Fatalf("a card asks before the hand-over: %s", card)
	}
	waitFor(t, "A's merge card", func() bool { return mergeCardOf(item(t, a, id)) != "" })

	// Ask me first can still be switched on for the link.
	if err := h.SetLinkAsk(h.Links()[0].ID, true); err != nil {
		t.Fatal(err)
	}
	two := keptTask(t, a, "Use the parser")
	if _, err := h.Hand("a", "A crew", []string{two}, "", ""); err != nil {
		t.Fatal(err)
	}
	if askedFirst(t, a, two) == "" {
		t.Fatal("Ask me first is on, and no card asks")
	}
}

func TestASwarmStartsOnAutoMode(t *testing.T) {
	pitest.Use(t)
	opt := swarmOptions(t.TempDir())
	h := swarmHub(t, opt)
	for tpl, auto := range map[string]bool{"swarm": true, "workers": false} {
		p, err := h.Preview(CreateRequest{Template: tpl})
		if err != nil || p.Auto != auto {
			t.Fatalf("%s: preview %+v %v", tpl, p, err)
		}
		out, err := h.Create(CreateRequest{Name: tpl, Project: repo(t), Template: tpl})
		if err != nil {
			t.Fatal(err)
		}
		if got := h.Factory(out.ID).Config().Auto; got != auto {
			t.Fatalf("%s: auto %v", tpl, got)
		}
	}
	out, err := h.MakeCrew("workers", CrewRequest{Name: "Crew", Template: "swarm", Prompt: "Build."})
	if err != nil {
		t.Fatal(err)
	}
	if said := strings.Join(out.Notes, "\n"); !h.Factory(out.ID).Config().Auto || strings.Count(said, "Auto mode is on") != 1 {
		t.Fatalf("auto %v, notes %q", h.Factory(out.ID).Config().Auto, said)
	}
}

// A crew made before gets auto mode and a link that asks nothing once; what
// the owner switches after that stays, and other teams are not touched.
func TestAnOldCrewGetsTheAutoStartOnce(t *testing.T) {
	h, _ := crewOwner(t, defined(t, true))
	opt := h.opt
	out, err := h.MakeCrew("a", crewAsked)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(CreateRequest{Name: "B", Project: repo(t), Template: "workers"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddLink("a", "b", "Look at it.", true); err != nil {
		t.Fatal(err)
	}
	switches := func(auto, ask bool) {
		t.Helper()
		if err := h.Factory(out.ID).PatchConfig(factory.ConfigPatch{Auto: &auto}); err != nil {
			t.Fatal(err)
		}
		if err := h.SetLinkAsk(h.Links()[0].ID, ask); err != nil {
			t.Fatal(err)
		}
	}
	restart := func() {
		t.Helper()
		h.Close()
		if h, err = New(opt); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.Close)
		h.Start()
	}
	check := func(what string, auto, ask bool) {
		t.Helper()
		if got, ls := h.Factory(out.ID).Config().Auto, h.Links(); got != auto || ls[0].Ask != ask || !ls[1].Ask || h.Factory("a").Config().Auto || h.Factory("b").Config().Auto {
			t.Fatalf("%s: crew auto %v, links %+v", what, got, ls)
		}
	}

	// As rig-roll left a crew before.
	switches(false, true)
	path := filepath.Join(opt.Home, "registry.json")
	var reg []Entry
	if _, err := store.ReadJSON(path, &reg); err != nil {
		t.Fatal(err)
	}
	for i := range reg {
		reg[i].CrewAuto = false
	}
	if err := store.WriteJSON(path, reg); err != nil {
		t.Fatal(err)
	}
	restart()
	check("at the first start", true, false)
	if n := autoNotes(h.Factory(out.ID)); n != 1 {
		t.Fatalf("%d notes in the crew", n)
	}

	switches(false, true)
	restart()
	restart()
	check("after the owner switched back", false, true)
	if n := autoNotes(h.Factory(out.ID)); n != 1 {
		t.Fatalf("%d notes in the crew", n)
	}
	if b, err := os.ReadFile(path); err != nil || strings.Count(string(b), `"crewAuto": true`) != 1 {
		t.Fatalf("registry: %s %v", b, err)
	}
}

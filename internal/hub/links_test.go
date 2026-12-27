package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/store"
)

// newHub makes a hub whose registry already holds the given factories.
func newHub(t *testing.T, ids ...string) (*Hub, string) {
	t.Helper()
	home := t.TempDir()
	var reg []Entry
	for _, id := range ids {
		reg = append(reg, Entry{ID: id, Name: id, Project: t.TempDir()})
	}
	if reg != nil {
		if err := store.WriteJSON(filepath.Join(home, "registry.json"), reg); err != nil {
			t.Fatal(err)
		}
	}
	return openHub(t, Options{Home: home}), home
}

// reopen opens the hub of home again, its teams not started.
func reopen(t *testing.T, home string) *Hub {
	t.Helper()
	return openHub(t, Options{Home: home})
}

// openHub opens a hub and closes it when the test ends.
func openHub(t *testing.T, opt Options) *Hub {
	t.Helper()
	h, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}

// startHub is openHub with the teams started.
func startHub(t *testing.T, opt Options) *Hub {
	t.Helper()
	h := openHub(t, opt)
	h.Start()
	return h
}

func TestNoFileNoLinks(t *testing.T) {
	h, _ := newHub(t, "a", "b")
	if ls := h.Links(); ls == nil || len(ls) != 0 {
		t.Fatalf("links = %#v", ls)
	}
	if h.Overview().Links == nil {
		t.Fatal("overview links is nil")
	}
}

func TestAddLinkSurvivesReload(t *testing.T) {
	h, home := newHub(t, "a", "b")
	l, err := h.AddLink("a", "b", " review it ", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(l.ID, "lnk-") || len(l.ID) != 12 || l.When != "done" || l.Prompt != "review it" || !l.Ask {
		t.Fatalf("link = %+v", l)
	}
	got := reopen(t, home).Links()
	if len(got) != 1 || got[0] != l {
		t.Fatalf("after reload = %+v", got)
	}
	raw, _ := os.ReadFile(filepath.Join(home, "links.json"))
	for _, k := range []string{`"id"`, `"from"`, `"to"`, `"when"`, `"prompt"`, `"ask"`} {
		if !strings.Contains(string(raw), k) {
			t.Fatalf("links.json lacks %s: %s", k, raw)
		}
	}
}

func TestAddLinkRefusals(t *testing.T) {
	h, _ := newHub(t, "a", "b")
	if _, err := h.AddLink("a", "zzz", "check it", true); err == nil {
		t.Fatal("unknown factory accepted")
	}
	if _, err := h.AddLink("a", "a", "check it", true); err == nil {
		t.Fatal("link to itself accepted")
	}
	if _, err := h.AddLink("a", "b", "check it", true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddLink("a", "b", "check it", false); err != ErrLinkExists {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := h.AddLink("b", "a", "check it", true); err != nil {
		t.Fatalf("the other direction should work: %v", err)
	}
}

func TestSetLinkAskSurvivesReload(t *testing.T) {
	h, home := newHub(t, "a", "b")
	l, _ := h.AddLink("a", "b", "check it", true)
	if err := h.SetLinkAsk(l.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := reopen(t, home).Links(); len(got) != 1 || got[0].Ask {
		t.Fatalf("after reload = %+v", got)
	}
	if err := h.SetLinkAsk("nope", true); err != ErrNoLink {
		t.Fatalf("unknown id: %v", err)
	}
}

func TestRemoveLink(t *testing.T) {
	h, home := newHub(t, "a", "b")
	l, _ := h.AddLink("a", "b", "check it", true)
	if err := h.RemoveLink("nope"); err != ErrNoLink {
		t.Fatalf("unknown id: %v", err)
	}
	if err := h.RemoveLink(l.ID); err != nil {
		t.Fatal(err)
	}
	if len(h.Links()) != 0 || len(reopen(t, home).Links()) != 0 {
		t.Fatal("link still there")
	}
}

func TestRemovingAFactoryRemovesItsLinks(t *testing.T) {
	h, home := newHub(t, "a", "b", "c")
	h.AddLink("a", "b", "check it", true)
	h.AddLink("c", "a", "check it", true)
	keep, _ := h.AddLink("b", "c", "check it", true)
	if err := h.Remove("a"); err != nil {
		t.Fatal(err)
	}
	for _, hh := range []*Hub{h, reopen(t, home)} {
		got := hh.Links()
		if len(got) != 1 || got[0] != keep {
			t.Fatalf("links = %+v", got)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(home, "links.json"))
	if strings.Count(string(raw), `"id"`) != 1 {
		t.Fatalf("file still has dead links: %s", raw)
	}
}

func TestDamagedLinksFile(t *testing.T) {
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "links.json"), []byte("{not json"), 0o644)
	_, err := New(Options{Home: home})
	if err == nil || !strings.Contains(err.Error(), "links.json") {
		t.Fatalf("err = %v", err)
	}
}

func TestALinkNeedsAPrompt(t *testing.T) {
	h, _ := newHub(t, "a", "b")
	for _, p := range []string{"", "   \n "} {
		if _, err := h.AddLink("a", "b", p, true); err == nil || err.Error() != "Say what should happen between these two." {
			t.Fatalf("prompt %q: %v", p, err)
		}
	}
	if _, err := h.AddLink("a", "b", strings.Repeat("x", maxLinkPrompt+1), true); err == nil {
		t.Fatal("a prompt past the limit was taken")
	}
	if len(h.Links()) != 0 {
		t.Fatal("a refused link was kept")
	}
	l, _ := h.AddLink("a", "b", "check it", true)
	if err := h.SetLinkPrompt(l.ID, " "); err == nil || err.Error() != "Say what should happen between these two." {
		t.Fatalf("empty change: %v", err)
	}
	if err := h.SetLinkPrompt("nope", "x"); err != ErrNoLink {
		t.Fatalf("unknown id: %v", err)
	}
}

func TestSetLinkPromptSurvivesReload(t *testing.T) {
	h, home := newHub(t, "a", "b")
	l, _ := h.AddLink("a", "b", "check it", true)
	if err := h.SetLinkPrompt(l.ID, " turn it into tasks "); err != nil {
		t.Fatal(err)
	}
	if got := reopen(t, home).Links(); len(got) != 1 || got[0].Prompt != "turn it into tasks" || !got[0].Ask {
		t.Fatalf("after reload = %+v", got)
	}
}

// A links.json from before prompts: its why becomes the prompt.
func TestAnOldLinkFileLoadsWhyAsThePrompt(t *testing.T) {
	_, home := newHub(t, "a", "b")
	old := `[{"id":"lnk-00000001","from":"a","to":"b","when":"done","why":"Write the docs.","ask":true},{"id":"lnk-00000002","from":"b","to":"a","why":"x","ask":false}]`
	if err := os.WriteFile(filepath.Join(home, "links.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	got := reopen(t, home).Links()
	if len(got) != 2 || got[0].Prompt != "Write the docs." || got[0].Why != "" || got[1].When != "done" || got[1].Prompt != "x" {
		t.Fatalf("links = %+v", got)
	}
}

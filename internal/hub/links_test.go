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
	h, err := New(Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h, home
}

func reopen(t *testing.T, home string) *Hub {
	t.Helper()
	h, err := New(Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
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
	l, err := h.AddLink("a", "b", "  done ", " review it ", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(l.ID, "lnk-") || len(l.ID) != 12 || l.When != "done" || l.Why != "review it" || !l.Ask {
		t.Fatalf("link = %+v", l)
	}
	got := reopen(t, home).Links()
	if len(got) != 1 || got[0] != l {
		t.Fatalf("after reload = %+v", got)
	}
	raw, _ := os.ReadFile(filepath.Join(home, "links.json"))
	for _, k := range []string{`"id"`, `"from"`, `"to"`, `"when"`, `"why"`, `"ask"`} {
		if !strings.Contains(string(raw), k) {
			t.Fatalf("links.json lacks %s: %s", k, raw)
		}
	}
}

func TestAddLinkRefusals(t *testing.T) {
	h, _ := newHub(t, "a", "b")
	if _, err := h.AddLink("a", "zzz", "", "", true); err == nil {
		t.Fatal("unknown factory accepted")
	}
	if _, err := h.AddLink("a", "a", "", "", true); err == nil {
		t.Fatal("link to itself accepted")
	}
	if _, err := h.AddLink("a", "b", "", "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddLink("a", "b", "", "", false); err != ErrLinkExists {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := h.AddLink("b", "a", "", "", true); err != nil {
		t.Fatalf("the other direction should work: %v", err)
	}
}

func TestSetLinkAskSurvivesReload(t *testing.T) {
	h, home := newHub(t, "a", "b")
	l, _ := h.AddLink("a", "b", "", "", true)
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
	l, _ := h.AddLink("a", "b", "", "", true)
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
	h.AddLink("a", "b", "", "", true)
	h.AddLink("c", "a", "", "", true)
	keep, _ := h.AddLink("b", "c", "", "", true)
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

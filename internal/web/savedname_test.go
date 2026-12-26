package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestARenameThatCannotBeSavedIsSaid(t *testing.T) {
	e := &leadEnv{env: start(t)}
	e.id = e.create("Old")
	reg := filepath.Join(e.hub.Home(), "registry.json") // a folder in its place, so the write fails
	if err := os.Remove(reg); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(reg, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	const notSaved, others = "The new name was not saved", "The other settings in this change were saved."
	kept := func(cap int) {
		t.Helper()
		if sum := e.f().Summary(); sum.Name != "Old" || e.hub.Entries()[0].Name != "Old" || sum.TeamCap != cap {
			t.Fatal(sum.Name, e.hub.Entries()[0].Name, sum.TeamCap)
		}
	}
	resp, b := e.do("PATCH", "/api/f/"+e.id+"/config", e.origin(), map[string]any{"name": "New"}, nil)
	if resp.StatusCode == 200 || !strings.Contains(string(b), notSaved) || strings.Contains(string(b), others) {
		t.Fatal(resp.StatusCode, string(b))
	}
	resp, b = e.do("PATCH", "/api/f/"+e.id+"/config", e.origin(), map[string]any{"name": "New", "teamCap": 7}, nil)
	if resp.StatusCode == 200 || !strings.Contains(string(b), notSaved) || !strings.Contains(string(b), others) {
		t.Fatal(resp.StatusCode, string(b))
	}
	kept(7)
	code, out := e.call("lead", "team_settings", map[string]any{"action": "set", "name": "New", "teamCap": 8, "reason": "x"})
	if code == 200 || !strings.Contains(out, notSaved) || !strings.Contains(out, "still called Old") || !strings.Contains(out, others) {
		t.Fatal(code, out)
	}
	kept(8)
}

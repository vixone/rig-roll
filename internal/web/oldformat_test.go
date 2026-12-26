package web

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

// A team whose state.json or one item is from before v0.1.0 does not open:
// the page says why, nothing in its folder changes, and the next team opens.
func TestATeamFromBeforeTheFirstReleaseDoesNotOpen(t *testing.T) {
	pitest.Use(t)
	e := start(t)
	old, other := e.project(), e.project()
	home := t.TempDir()
	first, _, _ := hubOn(t, home)
	for name, project := range map[string]string{"One": old, "Two": other} {
		if _, err := first.Create(hub.CreateRequest{Name: name, Project: project, Template: "starter"}); err != nil {
			t.Fatal(err)
		}
	}
	first.Close()

	rr := factory.StateDir(old)
	state := filepath.Join(rr, "state.json")
	item := filepath.Join(rr, "items", "T-1.json")
	saved, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	// numbered is state.json with another format number, or with none.
	numbered := func(n int) []byte {
		var m map[string]any
		if err := json.Unmarshal(saved, &m); err != nil {
			t.Fatal(err)
		}
		delete(m, "format")
		if n > 0 {
			m["format"] = n
		}
		b, _ := json.Marshal(m)
		return b
	}
	snapshot := func() map[string]string {
		out := map[string]string{}
		filepath.WalkDir(rr, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := os.ReadFile(p)
				out[p] = string(b)
			}
			return nil
		})
		return out
	}
	const want = "This team's files are from before the first release of rig-roll. Start the team once with rig-roll v0.1.0, which brings them up to date, then start it here again. Nothing was changed."
	os.MkdirAll(filepath.Dir(item), 0o755)
	for n := 0; n < factory.OldestFormat; n++ { // 0 is no number
		for _, file := range []string{"state.json", "one item"} {
			os.WriteFile(state, saved, 0o644)
			os.Remove(item)
			if file == "state.json" {
				os.WriteFile(state, numbered(n), 0o644)
			} else {
				it := map[string]any{"id": "T-1", "kind": "conversation", "state": "done"}
				if n > 0 {
					it["format"] = n
				}
				b, _ := json.Marshal(it)
				os.WriteFile(item, b, 0o644)
			}
			before := snapshot()
			h, _, get := hubOn(t, home)
			h.Start()
			var o struct{ Factories []struct{ ID, Error string } }
			if err := json.Unmarshal([]byte(get("/api/hub")), &o); err != nil || len(o.Factories) != 2 {
				t.Fatalf("%v: %+v", err, o)
			}
			for _, f := range o.Factories {
				if said := map[string]string{"one": want, "two": ""}[f.ID]; f.Error != said {
					t.Errorf("format %d in %s: %s says %q", n, file, f.ID, f.Error)
				}
			}
			if h.Factory("two") == nil {
				t.Errorf("format %d in %s: the other team did not open", n, file)
			}
			h.Close()
			if now := snapshot(); !reflect.DeepEqual(now, before) {
				t.Errorf("format %d in %s: the folder changed: %d files, were %d", n, file, len(now), len(before))
			}
			if _, err := os.Stat(filepath.Join(rr, "hub.lock")); err == nil {
				t.Errorf("format %d in %s: a lock was written", n, file)
			}
		}
	}
}

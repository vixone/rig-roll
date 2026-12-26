package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

// A team saved while rig-roll still had a mission store (T-110): its
// state.json has a mission in its config, and its worker files still
// speak of it. It opens, runs a task, and the next save drops the value.
func TestATeamSavedWithAMissionStillOpens(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	def := DefDir(dir)
	lead := filepath.Join(def, "workers", "lead", "worker.md")
	b, _ := os.ReadFile(lead)
	os.WriteFile(lead, append(b, []byte("\nThe plan lives in the mission store under mission-abcd: read it with mx before you plan.\n")...), 0o644)
	old := map[string]any{
		"format": OldestFormat, "members": map[string]any{}, "counters": map[string]any{}, "queue": []string{}, "spend": map[string]any{},
		"config": map[string]any{"mission": "mission-abcd", "name": "Old team"},
	}
	state := filepath.Join(dir, ".rig-roll", "state.json")
	if err := store.WriteJSON(state, old); err != nil {
		t.Fatal(err)
	}
	pitest.Use(t,
		pitest.Rule{Match: `Stage "understand"`, Reply: "Plan: add a file."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	cardShown(t, f, "T-1", "merge")
	f.Close()
	saved, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "mission") {
		t.Fatalf("the saved state still has the mission:\n%s", saved)
	}
}

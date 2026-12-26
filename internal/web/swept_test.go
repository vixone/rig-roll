package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// createSwept makes a team and waits for its sweep at start. That sweep runs
// on its own and takes the sessions of tasks that are not there, also ones a
// test writes while it has not begun; TidyNow can run ahead of it.
func (e *env) createSwept(t *testing.T, name string) string {
	t.Helper()
	project := e.project()
	early := filepath.Join(project, ".rig-roll", "conversations", "T-89") // for the sweep to take
	if err := os.MkdirAll(early, 0o755); err != nil {
		t.Fatal(err)
	}
	resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": name, "project": project, "template": "starter"}, nil)
	var out struct{ ID string }
	if err := json.Unmarshal(b, &out); err != nil || resp.StatusCode != 200 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	// Its plan is made before it removes anything.
	wait(t, "the sweep at start", func() bool { _, err := os.Stat(early); return err != nil })
	return out.ID
}

package factory

// T-358: a saved field that nothing reads is gone; old files still open.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestATaskSavedWithTheMergeWaitFieldsOpensAsBefore(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	id := newTask(f, "Old")
	hand(t, f, id, LaneBuilding, HandMove{})
	saved := func(f *Factory) string {
		f.mu.Lock()
		defer f.mu.Unlock()
		b, _ := json.Marshal(f.find(id))
		return string(b)
	}
	want := saved(f)
	f.Close()

	path := filepath.Join(dir, ".rig-roll", "items", id+".json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var it map[string]any
	if err := json.Unmarshal(b, &it); err != nil {
		t.Fatal(err)
	}
	run := it["run"].(map[string]any)
	run["mergeFrom"], run["mergeWaited"] = "2026-12-01T10:00:00Z", 12.5
	b, _ = json.Marshal(it)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}

	if got := saved(open(t, dir)); got != want {
		t.Fatalf("the task changed:\n%s\nwant\n%s", got, want)
	}
}

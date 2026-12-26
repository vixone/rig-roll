package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The recorded team of testdata/lanes is public: a branch there holds the
// task's id and no words, and few finished work items are kept that no task
// points to.
func TestTheRecordedTeamHoldsNoWordsInBranches(t *testing.T) {
	names, _ := filepath.Glob(filepath.Join("testdata", "lanes", "items", "*.json"))
	var items []Item
	named := map[string]bool{}
	for _, p := range names {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var it Item
		if err := json.Unmarshal(b, &it); err != nil {
			t.Fatal(p, err)
		}
		items = append(items, it)
		if it.Kind == "conversation" && it.Run != nil {
			named[it.Run.WorkItem] = true
		}
	}
	if len(items) == 0 {
		t.Fatal("no test data")
	}
	spare := 0
	for _, it := range items {
		task := it.ID
		if it.Parent != "" {
			task = it.Parent
		}
		if it.Branch != "" && it.Branch != "rig-roll/"+task {
			t.Errorf("%s has the branch %q, want rig-roll/%s", it.ID, it.Branch, task)
		}
		if it.Kind == "work" && it.State == "done" && !named[it.ID] {
			spare++
		}
	}
	if spare > 10 {
		t.Errorf("%d finished work items that no task points to, want 10 at most", spare)
	}
}

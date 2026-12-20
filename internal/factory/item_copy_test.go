package factory

import (
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The page reads an item while the engine works on it: the copy Item gives
// must share nothing the engine writes to, or turning it into JSON crashes
// the server (concurrent map iteration and map write).
func TestItemCopySharesNoRunState(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "C-1", func() bool { _, ok := f.Item("C-1"); return ok })
	c, _ := f.Item("C-1")
	f.mu.Lock()
	live := f.items["C-1"].Run
	live.Visits["probe"] = 99
	live.Log = append(live.Log, StageRun{Stage: "probe"})
	f.mu.Unlock()
	if c.Run == live || c.Run.Visits["probe"] == 99 {
		t.Fatal("the copy shares the live run")
	}
}

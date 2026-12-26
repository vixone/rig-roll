package factory

import (
	"os"
	"testing"
	"time"
)

// A merge that needs a check of its own gets it through a restart's hold,
// also past a check that was waiting; else the restart would wait on itself.
func TestAMergesCheckGetsThroughARestartsHold(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	f.mu.Lock()
	f.items["T-1"] = &Item{ID: "T-1", Merging: true}
	f.mu.Unlock()
	f.SetHold(true)
	run := func(id string, merge bool) chan *CheckResult {
		done := make(chan *CheckResult, 1)
		go func() {
			done <- f.runCheckOn([]string{id}, "echo checked", merge, func(dir string) (string, []string, error) {
				return "head", []string{id}, os.MkdirAll(dir, 0o755)
			})
		}()
		return done
	}
	other := run("T-2", false)
	select {
	case <-other:
		t.Fatal("a new check ran under the hold")
	case <-time.After(300 * time.Millisecond):
	}
	select {
	case r := <-run("T-1", true):
		if r == nil || !r.OK {
			t.Fatalf("the merge's check: %+v", r)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the merge's check waits for the restart")
	}
	f.mu.Lock()
	delete(f.items, "T-1")
	f.mu.Unlock()
	f.SetHold(false)
	select {
	case r := <-other:
		if r == nil || !r.OK {
			t.Fatalf("the waiting check: %+v", r)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the waiting check never ran")
	}
}

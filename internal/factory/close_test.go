package factory

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// Close stops a member that is still starting, and nothing writes the
// factory's files once Close has returned. A late write used to make the
// test folder's cleanup fail now and then ("directory not empty").
func TestNothingIsWrittenAfterClose(t *testing.T) {
	for i := 0; i < 10; i++ {
		dir := project(t, linear, "analyst:spec", "builder:implement")
		pitest.Use(t)
		f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
		if err != nil {
			t.Fatal(err)
		}
		f.Say("lead", "Add a file", "")
		waitFor(t, "T-1", func() bool { _, ok := f.Item("T-1"); return ok })
		f.Close()
		if err := os.RemoveAll(filepath.Join(dir, ".rig-roll")); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		time.Sleep(20 * time.Millisecond)
		if _, err := os.Stat(filepath.Join(dir, ".rig-roll")); err == nil {
			t.Fatalf("round %d: the factory wrote after Close", i)
		}
	}
}

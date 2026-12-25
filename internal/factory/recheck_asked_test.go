package factory

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/worktree"
)

// T-269: a second check rig-roll starts itself keeps the limit on clashes.
// The watchdog's is in TestARecheckWithNoFixRoundsLeft.
func TestARestartKeepsTheClashLimit(t *testing.T) {
	f, dir, count, hang := cardOnList(t)
	f.mu.Lock()
	f.items["T-1"].Run.Fixes = ConflictRounds
	f.mu.Unlock()
	os.WriteFile(hang, nil, 0o644)
	if _, err := f.Recheck("T-1"); err != nil { // saves the used-up tries too
		t.Fatal(err)
	}
	waitFor(t, "the recheck to run", func() bool { return f.ChecksRunning() == 1 && runs(count) == 2 })
	f.Close()
	os.Remove(hang)
	base := moveBase(t, dir, "list.txt", listClash)
	f = open(t, dir)
	waitFor(t, "the second run's result", func() bool {
		it := item(t, f, "T-1")
		d := pending(it)
		return !it.Checking && d != nil && d.Check != nil
	})
	it := item(t, f, "T-1")
	d := pending(it)
	if d.Kind != "merge" || it.Run.Conflict != nil || runs(count) != 3 || worktree.Contains(dir, d.Check.Commit, base) {
		t.Fatalf("card %+v, conflict %+v, runs %d", d, it.Run.Conflict, runs(count))
	}
	said := false
	for _, b := range it.Blocks {
		said = said || strings.Contains(b.Text, "does not cover the newest main")
	}
	if !said {
		t.Fatal("the task does not say its check lacks main")
	}
}

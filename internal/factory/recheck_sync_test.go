package factory

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

// T-135: a second check on an open merge card first brings the base in;
// a clash goes back to the Builder as before a new card.

const (
	listStart = "a\nb\nc\nd\ne\nf\n"
	listTeam  = "a\nb\nc\nd\ne\nTEAM\n" // the Builder's change: the last line
	listClean = "BASE\nb\nc\nd\ne\nf\n" // the base's change on another line
	listClash = "a\nb\nc\nd\ne\nBASE\n" // the base's change on the same line
)

// cardOnList makes a task whose Builder changes list.txt and waits for its
// merge card with a check result. The check counts its runs in count and
// hangs while hang exists.
func cardOnList(t *testing.T) (f *Factory, dir, count, hang string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the check commands here are for sh")
	}
	dir = project(t, linear, "analyst:spec", "builder:implement")
	os.WriteFile(filepath.Join(dir, "list.txt"), []byte(listStart), 0o644)
	git(t, dir, "add", "list.txt")
	git(t, dir, "commit", "-q", "-m", "list")
	pitest.Use(t,
		// The fix of a clash takes its time, so the task is seen in build.
		pitest.Rule{Match: "rig-roll found that", Reply: "Resolved.", DelayMs: 3000},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "list.txt", Text: listTeam}},
	)
	f = open(t, dir)
	marks := t.TempDir()
	count, hang = filepath.Join(marks, "count"), filepath.Join(marks, "hang")
	check := "echo run >> '" + count + "'; while [ -f '" + hang + "' ]; do sleep 0.1; done; echo all good"
	if err := f.PatchConfig(ConfigPatch{Check: &check}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Change the list", "")
	waitFor(t, "merge card with its check", func() bool {
		d := pending(item(t, f, "T-1"))
		return d != nil && d.Kind == "merge" && d.Check != nil
	})
	return
}

// moveBase commits text as file on main, as another task's merge
// would, and returns main's new commit.
func moveBase(t *testing.T, dir, file, text string) string {
	t.Helper()
	os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644)
	git(t, dir, "add", file)
	git(t, dir, "commit", "-q", "-m", "merged meanwhile")
	return strings.TrimSpace(git(t, dir, "rev-parse", "HEAD"))
}

// holdsBase fails unless the card's check ran on a commit that contains
// the base's newest commit.
func holdsBase(t *testing.T, dir string, d *Decision, base string) {
	t.Helper()
	if d == nil || d.Check == nil || !d.Check.OK {
		t.Fatalf("card %+v", d)
	}
	if !worktree.Contains(dir, d.Check.Commit, base) {
		t.Fatalf("the check ran on %s, which does not hold the base's %s", d.Check.Commit, base)
	}
}

func TestARecheckBringsTheBaseInFirst(t *testing.T) {
	t.Run("the same file, another line", func(t *testing.T) { recheckOnMoved(t, "list.txt", listClean) })
	t.Run("another file", func(t *testing.T) { recheckOnMoved(t, "other.txt", "other\n") })
}

func recheckOnMoved(t *testing.T, file, text string) {
	f, dir, _, _ := cardOnList(t)
	old := pending(item(t, f, "T-1"))
	base := moveBase(t, dir, file, text)
	if err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the new result", func() bool {
		it := item(t, f, "T-1")
		d := pending(it)
		return !it.Checking && d != nil && d.Check != nil
	})
	d := pending(item(t, f, "T-1"))
	if d.ID != old.ID {
		t.Fatalf("card %s, want the same card %s", d.ID, old.ID)
	}
	holdsBase(t, dir, d, base)
}

func TestARecheckAfterARestartBringsTheBaseInFirst(t *testing.T) {
	f, dir, _, hang := cardOnList(t)
	os.WriteFile(hang, nil, 0o644)
	if err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the recheck to run", func() bool { return f.ChecksRunning() == 1 })
	f.Close()
	os.Remove(hang)
	base := moveBase(t, dir, "list.txt", listClean)
	f = open(t, dir)
	waitFor(t, "the second run's result", func() bool {
		it := item(t, f, "T-1")
		d := pending(it)
		return !it.Checking && d != nil && d.Check != nil
	})
	holdsBase(t, dir, pending(item(t, f, "T-1")), base)
}

func TestTheWatchdogsRepairBringsTheBaseInFirst(t *testing.T) {
	f, dir, _, _ := cardOnList(t)
	oldNow := mergeNow
	t.Cleanup(func() { mergeNow = oldNow })
	t0 := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
	// The task stands in Merging with no card and nothing running: the
	// watchdog repairs it.
	f.mu.Lock()
	it := f.items["T-1"]
	var kept []*Decision
	for _, d := range it.Decisions {
		if d.Kind != "merge" {
			kept = append(kept, d)
		}
	}
	it.Decisions = kept
	it.LaneAt = t0.Format(time.RFC3339)
	it.Run.Paused = ""
	f.dequeue("T-1")
	f.saveItem(it)
	f.mu.Unlock()
	if l := item(t, f, "T-1").Lane; l != LaneMerging {
		t.Fatalf("lane %s", l)
	}
	base := moveBase(t, dir, "list.txt", listClean)
	at := func(d time.Duration) {
		mergeNow = func() time.Time { return t0.Add(d) }
		f.watchMerging()
	}
	at(0)
	at(3 * time.Minute)
	if it := item(t, f, "T-1"); it.MergeTried == "" || strings.Contains(it.MergeTried, "tried to") {
		t.Fatalf("repair: %q", it.MergeTried)
	}
	waitFor(t, "the repair's check", func() bool { it := item(t, f, "T-1"); return !it.Checking && it.Check != nil })
	at(3*time.Minute + 30*time.Second) // the merge step raises the card
	d := mergeCard(t, f, "T-1")
	waitFor(t, "the card's check", func() bool { d = pending(item(t, f, "T-1")); return d != nil && d.Check != nil })
	holdsBase(t, dir, d, base)
}

func TestARecheckOnAClashGoesBackToTheBuilder(t *testing.T) {
	f, dir, count, _ := cardOnList(t)
	old := pending(item(t, f, "T-1"))
	ran := runs(count)
	moveBase(t, dir, "list.txt", listClash)
	if err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	look := func(when string) {
		t.Helper()
		it := item(t, f, "T-1")
		if it.Run.Stage != "build" || it.Run.Conflict == nil || !inList(it.Run.Conflict.Files, "list.txt") {
			t.Fatalf("%s: stage %q, conflict %+v", when, it.Run.Stage, it.Run.Conflict)
		}
		if it.Lane != LaneBuilding {
			t.Fatalf("%s: lane %s", when, it.Lane)
		}
		if c := openMergeCard(it); c != nil {
			t.Fatalf("%s: merge card %s still open", when, c.ID)
		}
		for _, d := range it.Decisions {
			if d.ID == old.ID && (!d.Withdrawn || d.Answer != "") {
				t.Fatalf("%s: old card %+v", when, d)
			}
		}
		if it.Checking || runs(count) != ran || f.ChecksRunning() != 0 {
			t.Fatalf("%s: checking %v, runs %d (was %d)", when, it.Checking, runs(count), ran)
		}
		if line := lastClash(it); !strings.Contains(line, "list.txt") {
			t.Fatalf("%s: clash line %q", when, line)
		}
	}
	look("at once")
	waitFor(t, "the Builder on it", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	look("with the Builder")
	if err := f.Answer(old.ID, "yes", ""); err == nil || !strings.Contains(err.Error(), "went back to its Builder") {
		t.Fatalf("a Yes on the old card: %v", err)
	}
}

// After a restart the clash is found too, before the check runs.
func TestARestartOnAClashGoesBackToTheBuilder(t *testing.T) {
	f, dir, count, hang := cardOnList(t)
	os.WriteFile(hang, nil, 0o644)
	if err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the recheck to run", func() bool { return f.ChecksRunning() == 1 && runs(count) == 2 })
	f.Close()
	os.Remove(hang)
	moveBase(t, dir, "list.txt", listClash)
	f = open(t, dir)
	waitFor(t, "the task in build", func() bool {
		it := item(t, f, "T-1")
		return it.Run.Stage == "build" && it.Run.Conflict != nil && inList(it.Run.Conflict.Files, "list.txt")
	})
	if it := item(t, f, "T-1"); openMergeCard(it) != nil || it.Checking || it.CheckStopped || runs(count) != 2 {
		t.Fatalf("card %+v, checking %v, stopped %v, runs %d", openMergeCard(it), it.Checking, it.CheckStopped, runs(count))
	}
}

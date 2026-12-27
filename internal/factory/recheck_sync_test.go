package factory

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
	fix := pitest.NewGate(t) // never opened
	pitest.Use(t,
		// The fix of a clash does not end, so the task is seen in build.
		pitest.Rule{Match: "rig-roll found that", Reply: "Resolved.", Until: fix.File},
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
	if _, err := f.Recheck("T-1"); err != nil {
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
	if _, err := f.Recheck("T-1"); err != nil {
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

// repairOn moves main and lets the watchdog repair T-1, which stands in
// Merging with no card and nothing running. at runs a later pass.
func repairOn(t *testing.T, f *Factory, dir, text string) (base string, at func(time.Duration)) {
	t.Helper()
	oldNow := mergeNow
	t.Cleanup(func() { mergeNow = oldNow })
	t0 := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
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
	f.drain = true // the engine takes nothing up: the task stands still
	f.saveItem(it)
	f.mu.Unlock()
	if l := item(t, f, "T-1").Lane; l != LaneMerging {
		t.Fatalf("lane %s", l)
	}
	base = moveBase(t, dir, "list.txt", text)
	at = func(d time.Duration) {
		mergeNow = func() time.Time { return t0.Add(d) }
		f.watchMerging()
	}
	at(0)
	at(3 * time.Minute)
	return base, at
}

func TestTheWatchdogsRepairBringsTheBaseInFirst(t *testing.T) {
	f, dir, _, _ := cardOnList(t)
	base, at := repairOn(t, f, dir, listClean)
	if it := item(t, f, "T-1"); !strings.HasPrefix(it.MergeTried, "rig-roll ran its check again") {
		t.Fatalf("repair: %q", it.MergeTried)
	}
	waitFor(t, "the repair's check", func() bool { it := item(t, f, "T-1"); return !it.Checking && it.Check != nil })
	f.mu.Lock()
	f.drain = false
	f.mu.Unlock()
	at(3*time.Minute + 30*time.Second) // the merge step raises the card
	d := cardShown(t, f, "T-1", "merge")
	holdsBase(t, dir, d, base)
}

// The watchdog's line says the task went back, not that a check started.
func TestTheWatchdogsRepairOnAClashSaysSo(t *testing.T) {
	f, dir, count, _ := cardOnList(t)
	ran := runs(count)
	repairOn(t, f, dir, listClash)
	it := item(t, f, "T-1")
	if it.Lane != LaneBuilding || it.Run.Conflict == nil || it.MergeTried != "" || runs(count) != ran {
		t.Fatalf("lane %s, conflict %+v, tried %q, runs %d (was %d)", it.Lane, it.Run.Conflict, it.MergeTried, runs(count), ran)
	}
	said := false
	for _, l := range moveLines(t, f) {
		if strings.Contains(l.Why, "check started again") {
			t.Fatalf("line %q", l.Why)
		}
		said = said || strings.Contains(l.Why, "went back to its Builder and no check ran")
	}
	if !said {
		t.Fatal("no line says the task went back")
	}
}

// A task with no tries left to fix a clash still gets a clean merge of the
// base; a clash is undone, the check runs, and the task says what it lacks.
func TestARecheckWithNoFixRoundsLeft(t *testing.T) {
	recheck := func(t *testing.T, text string, start func(*Factory, string) (bool, error)) (f *Factory, dir, base string) {
		f, dir, _, _ = cardOnList(t)
		f.mu.Lock()
		f.items["T-1"].Run.Fixes = conflictRounds
		f.mu.Unlock()
		base = moveBase(t, dir, "list.txt", text)
		if back, err := start(f, "T-1"); err != nil || back {
			t.Fatalf("back %v, %v", back, err)
		}
		waitFor(t, "the new result", func() bool {
			it := item(t, f, "T-1")
			d := pending(it)
			return !it.Checking && d != nil && d.Check != nil
		})
		return
	}
	t.Run("clean", func(t *testing.T) {
		f, dir, base := recheck(t, listClean, (*Factory).Recheck)
		holdsBase(t, dir, pending(item(t, f, "T-1")), base)
	})
	t.Run("clash", func(t *testing.T) {
		// An asked-for recheck sends the clash back (recheck_asked_test.go
		// in web), so this one starts as the watchdog does.
		f, dir, base := recheck(t, listClash, mergeRepair)
		it := item(t, f, "T-1")
		d := pending(it)
		if d.Kind != "merge" || it.Run.Conflict != nil || worktree.Contains(dir, d.Check.Commit, base) {
			t.Fatalf("card %+v, conflict %+v", d, it.Run.Conflict)
		}
		f.mu.Lock()
		work := f.workOf(f.items["T-1"])
		f.mu.Unlock()
		if s := git(t, work, "status", "--porcelain"); strings.TrimSpace(s) != "" {
			t.Fatalf("the worktree is not clean: %s", s)
		}
		last := it.Blocks[len(it.Blocks)-1].Text
		if !strings.Contains(last, "does not cover the newest main") || !strings.Contains(last, "list.txt") {
			t.Fatalf("the task says %q", last)
		}
	})
}

func TestARecheckOnAClashGoesBackToTheBuilder(t *testing.T) {
	f, dir, count, _ := cardOnList(t)
	old := pending(item(t, f, "T-1"))
	ran := runs(count)
	moveBase(t, dir, "list.txt", listClash)
	if back, err := f.Recheck("T-1"); err != nil || !back {
		t.Fatalf("back %v, %v", back, err)
	}
	look := func(when string) {
		t.Helper()
		it := item(t, f, "T-1")
		if it.Run.Stage != "build" || it.Run.Conflict == nil || !slices.Contains(it.Run.Conflict.Files, "list.txt") {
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
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the recheck to run", func() bool { return f.ChecksRunning() == 1 && runs(count) == 2 })
	f.Close()
	os.Remove(hang)
	moveBase(t, dir, "list.txt", listClash)
	f = open(t, dir)
	waitFor(t, "the task in build", func() bool {
		it := item(t, f, "T-1")
		return it.Run.Stage == "build" && it.Run.Conflict != nil && slices.Contains(it.Run.Conflict.Files, "list.txt")
	})
	if it := item(t, f, "T-1"); openMergeCard(it) != nil || it.Checking || it.CheckStopped || runs(count) != 2 {
		t.Fatalf("card %+v, checking %v, stopped %v, runs %d", openMergeCard(it), it.Checking, it.CheckStopped, runs(count))
	}
}

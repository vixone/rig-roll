package factory

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/platform"
	"rigroll/internal/store"
)

// T-83: a restart could leave Checking saved as true with nothing running;
// Recheck then said "The check is already running." for good.
func TestASavedCheckingFlagDoesNotOutliveARestart(t *testing.T) {
	f, dir := checked(t, "true")
	f.Close()
	p := f.itemPath("T-1")
	var it Item
	if _, err := store.ReadJSON(p, &it); err != nil {
		t.Fatal(err)
	}
	it.Checking = true
	if err := store.WriteJSON(p, &it); err != nil {
		t.Fatal(err)
	}
	f = open(t, dir)
	if got := item(t, f, "T-1"); got.Checking {
		t.Fatal("Checking is still set after the restart")
	}
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatalf("recheck after the restart: %v", err)
	}
	waitFor(t, "the check result", func() bool {
		it := item(t, f, "T-1")
		d := pending(it)
		return !it.Checking && d != nil && d.Check != nil && d.Check.OK
	})
}

// A recheck cut short by a restart is marked, and the team runs it again
// by itself when it opens (T-123); a finished check leaves no mark.
func TestARecheckCutShortByARestartIsMarked(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "hang")
	// Hangs only while the mark file is there.
	check := "if [ -f " + mark + " ]; then sleep 60; fi; echo done"
	f, dir := checked(t, check)
	it := item(t, f, "T-1")
	if it.CheckStopped || pending(it).Check == nil {
		t.Fatalf("a finished check: stopped %v, card check %+v", it.CheckStopped, pending(it).Check)
	}
	os.WriteFile(mark, nil, 0o644)
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the recheck to run", func() bool { return f.ChecksRunning() == 1 })
	if d := pending(item(t, f, "T-1")); d.Check != nil {
		t.Fatalf("the card keeps the old result while the recheck runs: %+v", d.Check)
	}
	f.Close()
	var saved Item
	if _, err := store.ReadJSON(f.itemPath("T-1"), &saved); err != nil {
		t.Fatal(err)
	}
	// Saved as running or as stopped: loadItems marks either as cut short.
	if !saved.CheckStopped && !saved.Checking {
		t.Fatalf("saved after the cut: stopped %v, checking %v", saved.CheckStopped, saved.Checking)
	}
	os.Remove(mark)
	f = open(t, dir)
	waitFor(t, "the second run's result", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Check != nil && d.Check.OK })
	if it := item(t, f, "T-1"); it.CheckStopped || it.Checking {
		t.Fatalf("after the second run: stopped %v, checking %v", it.CheckStopped, it.Checking)
	}
}

// A stopped check is interrupted before it is killed, so that go test can
// remove its work folder; what does not go on the interrupt is killed.
func TestAStoppedCheckIsInterruptedBeforeItIsKilled(t *testing.T) {
	tmp := t.TempDir()
	hang, pid, said := filepath.Join(tmp, "hang"), filepath.Join(tmp, "pid"), filepath.Join(tmp, "interrupted")
	// The sleep in the background is deaf to an interrupt, as sh makes it.
	check := "if [ -f " + hang + " ]; then trap 'touch " + said + "; exit 1' INT; sleep 60 & echo $! > " + pid + "; wait; fi; echo done"
	f, _ := checked(t, check)
	os.WriteFile(hang, nil, 0o644)
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	var sleeper int
	waitFor(t, "the check to hang", func() bool {
		b, _ := os.ReadFile(pid)
		sleeper, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return sleeper > 0
	})
	f.Close()
	waitFor(t, "the interrupt", func() bool { return exists(said) })
	waitFor(t, "the deaf child to be killed", func() bool { return !platform.Alive(sleeper) })
}

// cutCheck makes a task with an open merge card, cuts a recheck on it short
// with a restart, and opens the team again. The check hangs while hang is
// there and fails while fail is there; fail is made before the restart
// when failing is set. With auto set, auto mode is on before the restart,
// after the card was raised, and the checkout is on a branch that is not
// main.
func cutCheck(t *testing.T, auto, failing bool) *Factory {
	t.Helper()
	marks := t.TempDir()
	hang, fail := filepath.Join(marks, "hang"), filepath.Join(marks, "fail")
	check := "if [ -f " + hang + " ]; then sleep 60; fi; test ! -f " + fail + " && echo all good"
	dir := project(t, linear, "analyst:spec", "builder:implement")
	git(t, dir, "checkout", "-q", "-b", "work") // auto mode never merges into main
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{Check: &check}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Add a file", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" && d.Check != nil })
	if auto {
		autoOn(t, f)
	}
	os.WriteFile(hang, nil, 0o644)
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the recheck to run", func() bool { return f.ChecksRunning() == 1 })
	f.Close()
	os.Remove(hang)
	if failing {
		os.WriteFile(fail, nil, 0o644)
	}
	var saved Item
	if _, err := store.ReadJSON(f.itemPath("T-1"), &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.CheckStopped && !saved.Checking || pending(&saved) == nil || pending(&saved).Check != nil {
		t.Fatalf("saved after the cut: stopped %v, checking %v, card %+v", saved.CheckStopped, saved.Checking, pending(&saved))
	}
	return open(t, dir)
}

// T-123: a check cut by a restart runs again by itself when the team opens,
// and its result is handled as on a new merge card.
func TestACheckCutByARestartRunsAgain(t *testing.T) {
	t.Run("auto mode merges a pass", func(t *testing.T) {
		f := cutCheck(t, true, false)
		waitFor(t, "merged", func() bool { it := item(t, f, "T-1"); return it.State == "done" && it.Result != nil })
		it := item(t, f, "T-1")
		if it.Ended != EndMerged {
			t.Fatalf("ended %q, summary %q", it.Ended, it.Summary)
		}
		d := lastKind(it, "merge")
		if d == nil || d.Answer != "yes" || !d.Auto || d.By != "auto" || d.Check == nil || !d.Check.OK {
			t.Fatalf("merge card %+v", d)
		}
		if it.CheckStopped || it.Checking {
			t.Fatalf("stopped %v, checking %v", it.CheckStopped, it.Checking)
		}
		if !hasBlock(it, againWords) {
			t.Fatal("the conversation does not say the check runs again")
		}
	})
	t.Run("without auto mode a pass waits on the owner", func(t *testing.T) {
		f := cutCheck(t, false, false)
		waitFor(t, "the result", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Check != nil })
		it := item(t, f, "T-1")
		d := pending(it)
		if !d.Check.OK || d.Answer != "" || it.CheckStopped || it.Checking {
			t.Fatalf("card %+v, stopped %v, checking %v", d, it.CheckStopped, it.Checking)
		}
		if it.Summary != d.Question {
			t.Fatalf("summary %q, want the card's question", it.Summary)
		}
	})
	t.Run("a failed check waits on the owner, even in auto mode", func(t *testing.T) {
		f := cutCheck(t, true, true)
		waitFor(t, "the result", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Check != nil })
		it := item(t, f, "T-1")
		d := pending(it)
		if d.Check.OK || d.Answer != "" || it.CheckStopped || it.State == "done" {
			t.Fatalf("card %+v, stopped %v, state %s", d, it.CheckStopped, it.State)
		}
	})
}

// While the second run waits or runs, the task's place says so.
func TestTheSecondRunSaysSo(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "hang")
	check := "if [ -f " + mark + " ]; then sleep 60; fi; echo done"
	f, dir := checked(t, check)
	os.WriteFile(mark, nil, 0o644)
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the recheck to run", func() bool { return f.ChecksRunning() == 1 })
	f.Close()
	f = open(t, dir) // the mark stays: the second run hangs
	it := item(t, f, "T-1")
	if !it.Checking || !it.CheckStopped || it.Summary != againWords {
		t.Fatalf("checking %v, stopped %v, summary %q", it.Checking, it.CheckStopped, it.Summary)
	}
	waitFor(t, "the second run", func() bool { return f.ChecksRunning() == 1 })
	f.Close()
	os.Remove(mark)
}

package factory

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// T-80: "Build and restart" closes every team before the new build starts.
// A check that was running (rig-roll's own is go test ./..., minutes long)
// held Close until it finished. Close now stops the check at once, keeps no
// result for it, and the check runs again after the restart.
func TestCloseStopsARunningCheckAndItRunsAgainAfterTheRestart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the check command here is for sh")
	}
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	mark := filepath.Join(t.TempDir(), "ran")
	// The first run hangs (sleep is a child of sh, as go test is); the run
	// after the restart passes at once.
	check := "if [ -f " + mark + " ]; then echo second run; exit 0; fi; touch " + mark + "; sleep 60"
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.PatchConfig(ConfigPatch{Check: &check}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Add a file", "")
	waitFor(t, "the check to start", func() bool { _, err := os.Stat(mark); return err == nil })
	if n := f.ChecksRunning(); n != 1 {
		t.Fatalf("checks running: %d, want 1", n)
	}
	start := time.Now()
	f.Close()
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("Close took %s while a check ran; it must stop the check", took.Round(time.Second))
	}
	it := item(t, f, "T-1")
	if it.Check != nil || pending(it) != nil {
		t.Fatalf("the stopped check was kept as a result: check %+v, card %+v", it.Check, pending(it))
	}
	f = open(t, dir)
	waitFor(t, "the merge card after the restart", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	d := pending(item(t, f, "T-1"))
	if d.Check == nil || !d.Check.OK {
		t.Fatalf("the check after the restart: %+v", d.Check)
	}
}

// A member stopped in the middle of its turn by a restart is stopped within
// seconds, and its stage is given again after the restart.
func TestAMemberStoppedMidTurnByARestartGetsItsStageAgain(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 60000, Once: true},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the brief sent", func() bool { return len(sentTo(t, log, `Stage \"build\"`)) == 1 })
	if n := f.WorkingMembers(); n != 1 {
		t.Fatalf("working members: %d, want 1", n)
	}
	start := time.Now()
	f.Close()
	if took := time.Since(start); took > 12*time.Second {
		t.Fatalf("Close took %s with a member mid-turn", took.Round(time.Second))
	}
	f = open(t, dir)
	// (The fake Pi's "once" is per process, so the new Pi is slow again:
	// the brief given again is what counts here.)
	waitFor(t, "the brief again", func() bool { return len(sentTo(t, log, `Stage \"build\"`)) == 2 })
	if got := f.BusyWith()["builder-1"]; got != "T-1" {
		t.Fatalf("after the restart the builder works on %q, want T-1", got)
	}
}

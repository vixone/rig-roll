package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A task parked for a rebuild goes on after the restart. The new process
// starts with the drain off, so SetDrain(false) never runs and nothing else
// ended the words "Waiting for the rebuild"; and the first thing the task
// does on its way to the review is rig-roll's check, which said nothing, so
// the old words stood for the minutes the check took while the Reviewer
// was free (T-105, T-111 on Dec 22).
func TestATaskParkedForARebuildGoesOnAfterTheRestart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the check command here is for sh")
	}
	dir := project(t, buildReview, "builder:implement:1:2", "reviewer:review")
	slowBuild(t, 400, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right."})
	f := open(t, dir)
	gate, check := gateCheck(t)
	f.PatchConfig(ConfigPatch{Check: &check})
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.SetDrain(true)
	waitFor(t, "T-1 parked after its build", func() bool {
		return strings.HasPrefix(item(t, f, "T-1").Summary, drainWait) && len(f.Busy()) == 0
	})
	f.Close() // the hub restarts: the drain is not saved

	f = open(t, dir)
	it := item(t, f, "T-1")
	if strings.HasPrefix(it.Summary, drainWait) || strings.HasPrefix(it.LaneWhy, drainWait) {
		t.Fatalf("T-1 at open still says %q / %q", it.Summary, it.LaneWhy)
	}
	waitFor(t, "T-1's check before the review", func() bool {
		it := item(t, f, "T-1")
		return it.Summary == "rig-roll is checking the work before the review." && it.LaneWhy == it.Summary
	})
	if b := f.BusyWith()["reviewer-1"]; b != "" {
		t.Fatalf("the reviewer is on %q before the check ended", b)
	}
	openGate(t, gate)
	waitFor(t, "the reviewer on T-1", func() bool { return f.BusyWith()["reviewer-1"] == "T-1" })
	mergeAll(t, f, "T-1")
	if log := item(t, f, "T-1").Run.Log; len(log) != 2 || log[1].Stage != "review" {
		t.Fatalf("T-1 stages %+v", log)
	}
}

// A task that waited for another task's merge says so no longer once that
// merge is done: not while its own check runs, and not after a restart that
// found the old words saved.
func TestAMergeWaitEndsWithTheMerge(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the check command here is for sh")
	}
	dir := project(t, buildReview, "builder:implement:2", "reviewer:review")
	slowBuild(t, 300, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right."})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	first, second := otherMerge(t, f, "T-1", "T-2")
	stale := mergeWait(first)

	gate, check := gateCheck(t)
	f.PatchConfig(ConfigPatch{Check: &check})
	f.Answer(pending(item(t, f, first)).ID, "yes", "")
	waitFor(t, first+" merged", func() bool { return item(t, f, first).State == "done" })
	waitFor(t, second+" past its wait", func() bool {
		return item(t, f, second).Summary == "Running rig-roll's check before the merge card."
	})
	if it := item(t, f, second); pending(it) != nil || it.Summary != "Running rig-roll's check before the merge card." {
		t.Fatalf("%s says %q (card %v) once %s merged", second, it.Summary, pending(it), first)
	}

	// A restart in the middle; the saved words are the old wait.
	f.Close()
	path := filepath.Join(dir, ".rig-roll", "items", second+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["summary"], m["laneWhy"] = stale, stale
	raw, _ = json.Marshal(m)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	f = open(t, dir)
	if it := item(t, f, second); it.Summary == stale || it.LaneWhy == stale {
		t.Fatalf("%s at open still says %q / %q", second, it.Summary, it.LaneWhy)
	}
	openGate(t, gate)
	mergeAll(t, f, second)
	if it := item(t, f, second); it.Ended != EndMerged {
		t.Fatalf("%s ended %q: %s", second, it.Ended, it.Summary)
	}
}

// gateCheck is a check command that runs until the test opens its gate, so
// words that stand while a check runs are read by order, not by timing.
func gateCheck(t *testing.T) (gate, command string) {
	gate = filepath.Join(t.TempDir(), "go")
	return gate, "while [ ! -f '" + gate + "' ]; do sleep 0.1; done"
}

func openGate(t *testing.T, gate string) {
	t.Helper()
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

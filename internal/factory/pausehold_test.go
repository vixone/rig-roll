package factory

import (
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A copy the pause holds says the pause, not a restart, and the page is told
// again when it goes on.
func TestACopyThePauseHoldsSaysSoUntilResume(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	build := heldBuild(t, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right."})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	builder := func() MemberInfo {
		for _, m := range f.Members() {
			if m.Name == "builder" {
				return m
			}
		}
		t.Fatal("no builder")
		return MemberInfo{}
	}
	waitFor(t, "its turn", func() bool { return builder().Copies[0].Status == "working" })
	f.Pause("you", "", "")
	f.HoldMembers() // a restart's second step, but none is under way
	if f.HoldsMembers() {
		t.Error("a pause counts as a restart's hold")
	}
	if got := f.Hold("builder-1"); got != "wait" {
		t.Fatalf("a member's next call: %q", got)
	}
	if m := builder(); m.StatusText != heldPaused || m.Copies[0].StatusText != heldPaused {
		t.Errorf("says %q and %q", m.StatusText, m.Copies[0].StatusText)
	}
	// Resume while a restart holds them lets no member go.
	f.SetHold(true)
	f.HoldMembers()
	f.Resume()
	if m := builder(); len(m.Held) != 1 || m.StatusText != restartWaits {
		t.Errorf("resumed under a restart: held %v, %q", m.Held, m.StatusText)
	}
	f.SetHold(false)
	f.Pause("you", "", "")
	f.Hold("builder-1")
	seen := f.log.since(0)
	f.Resume()
	told := false
	for _, e := range f.log.since(seen[len(seen)-1].Seq) {
		told = told || e.Kind == "member" && e.Copy == "builder-1"
	}
	if !told || len(builder().Held) != 0 {
		t.Errorf("told %v, held %v", told, builder().Held)
	}
	build.Open()
	mergeAll(t, f, "T-1")
}

// A check that waits out a pause is not the team at work.
func TestAPausedTeamSaysNoCheckThatWaits(t *testing.T) {
	f := heldOpen(t, project(t, linear, "analyst:spec", "builder:implement"))
	handTasks(f, &Item{ID: "T-1"})
	r := f.markCheck([]string{"T-1"})
	f.Pause("you", "", "")
	if status, word, _, kind := checkNowSays(f); status == "working" || kind != "" {
		t.Errorf("a waiting check: %q %q %q", status, word, kind)
	}
	f.startCheck(r) // one under way may finish, and is said
	wantSays(t, f, "working", "Checking T-1", "rig-roll is checking T-1. No task waits for it.", "checking")
}

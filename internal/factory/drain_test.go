package factory

import (
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// While a rebuild drains the factory, the running stage finishes, no new
// stage or task starts, and nothing counts as busy; when the drain ends the
// line goes on by itself.
func TestADrainLetsRunningStagesFinishAndStartsNothing(t *testing.T) {
	dir := project(t, buildReview, "builder:implement:1:2", "reviewer:review")
	build := heldBuild(t, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right."})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.SetDrain(true)
	if n := f.DrainStages(); n != 1 {
		t.Fatalf("drain waits for %d stages, want 1", n)
	}
	f.Say("lead", "Make beta", "")
	if s := item(t, f, "T-2").Summary; !strings.HasPrefix(s, "Queued: "+drainWait) {
		t.Fatalf("T-2 summary %q", s)
	}
	build.Next()
	waitFor(t, "T-1 parked after its build", func() bool {
		return strings.HasPrefix(item(t, f, "T-1").Summary, drainWait) && len(f.Busy()) == 0
	})
	time.Sleep(300 * time.Millisecond)
	if b := f.BusyWith(); len(b) != 0 || len(active(f)) != 0 {
		t.Fatalf("busy %v, active %v during the drain", b, active(f))
	}
	if p, _ := f.placeOf("T-1"); p.Short != "Waits for the rebuild" {
		t.Fatalf("T-1 place %+v", p)
	}
	if n := f.DrainStages(); n != 0 {
		t.Fatalf("drain waits for %d stages, want 0", n)
	}
	if !hasLinePrefix(f, "A rebuild of rig-roll waits") {
		t.Fatalf("the Scaling list: %v", sizeLog(f))
	}
	f.SetDrain(false)
	if !hasLinePrefix(f, "The rebuild no longer waits") {
		t.Fatalf("the Scaling list: %v", sizeLog(f))
	}
	build.Open()
	mergeAll(t, f, "T-1", "T-2")
	if log := item(t, f, "T-1").Run.Log; len(log) != 2 || log[1].Stage != "review" {
		t.Fatalf("T-1 stages %+v", log)
	}
}

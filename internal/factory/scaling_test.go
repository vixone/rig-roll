package factory

import (
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func ptr[T any](v T) *T { return &v }

// quickIdle sets the idle wait to 100 ms.
func quickIdle(t *testing.T, f *Factory) {
	t.Helper()
	if err := f.PatchConfig(ConfigPatch{IdleMinutes: ptr(0.1 / 60)}); err != nil {
		t.Fatal(err)
	}
}

// sizeLog is the Scaling list, oldest first.
func sizeLog(f *Factory) []string {
	var out []string
	es := f.Scale().Entries
	for i := len(es) - 1; i >= 0; i-- {
		out = append(out, es[i].Text)
	}
	return out
}

func hasLine(f *Factory, line string) bool {
	for _, l := range sizeLog(f) {
		if l == line {
			return true
		}
	}
	return false
}

func waitLine(t *testing.T, f *Factory, line string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !hasLine(f, line) {
		if time.Now().After(deadline) {
			t.Fatalf("no Scaling line %q in %q", line, sizeLog(f))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitAnyLine waits for one of the lines and returns the one it found.
func waitAnyLine(t *testing.T, f *Factory, lines ...string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		for _, l := range lines {
			if hasLine(f, l) {
				return l
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("none of the Scaling lines %q in %q", lines, sizeLog(f))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func copiesOf(f *Factory, role string) string {
	for _, r := range f.Scale().Roles {
		if r.Name == role {
			return strings.Join(r.Copies, " ")
		}
	}
	return "?"
}

// Builder 1..2 and two tasks: the second brings up Builder-2, both build
// at once, and Builder-2 stops after the idle wait. The Lead's next prompt
// starts with the team line.
func TestTwoQueuedTasksBringUpASecondBuilderThatStopsWhenIdle(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:2")
	log := pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 1500, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	f := open(t, dir)
	quickIdle(t, f)
	if got := copiesOf(f, "builder"); got != "builder-1" {
		t.Fatalf("builder starts with %q", got)
	}
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waitFor(t, "both builders at work", func() bool {
		b := f.BusyWith()
		return b["builder-1"] != "" && b["builder-2"] != ""
	})
	waitLine(t, f, "Started Builder-2: 1 stage waiting for Builder.")
	first, _ := otherMerge(t, f, "T-1", "T-2")
	// The copy that sat idle first stops; Builder runs at its lowest again.
	waitFor(t, "one builder after the idle wait", func() bool {
		return strings.Count(copiesOf(f, "builder"), "builder-") == 1 &&
			(hasLine(f, "Stopped Builder-2: idle for 0.1 seconds.") || hasLine(f, "Stopped Builder-1: idle for 0.1 seconds."))
	})
	f.Answer(pending(item(t, f, first)).ID, "yes", "")
	// The size changes made no Lead turn of their own; the next one starts
	// with the team line, after the turn's label.
	if _, err := f.MessageMember(copiesOf(f, "builder"), "lead", "Anything else?", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a Lead prompt with the team line", func() bool {
		for _, id := range sentTo(t, log, "Team: Builder ×1 (1 to 2; stopped Builder-") {
			if id == "test-lead" {
				return true
			}
		}
		return false
	})
}

// A copy in a stage is never stopped, even pinned at 0; it stops once it is
// idle, and the role then has no copy until it is automatic again.
func TestACopyInAStageIsNeverStopped(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 1200, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	f := open(t, dir)
	quickIdle(t, f)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder at work", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	if _, err := f.SetPin("builder", ptr(0), "owner", "", false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if got := copiesOf(f, "builder"); got != "builder-1" {
		t.Fatalf("a copy in a stage was stopped: %q", got)
	}
	mergeCard(t, f, "T-1")
	waitLine(t, f, "Stopped Builder-1: Builder is fixed at 0.")
	if got := copiesOf(f, "builder"); got != "" {
		t.Fatalf("pinned at 0, builder runs %q", got)
	}
	if m := f.Member("builder"); m == nil || m.DisplayName() != "Builder" {
		t.Fatal("a role with no copy has no stand-in")
	}
	if _, err := f.SetPin("builder", nil, "owner", "", false); err != nil {
		t.Fatal(err)
	}
	waitLine(t, f, "Started Builder-1: Builder's lowest is 1.")
	if !hasLine(f, "Fixed Builder at 0, by you.") || !hasLine(f, "Builder is back to rig-roll decides, by you.") {
		t.Fatalf("the pin lines: %v", sizeLog(f))
	}
}

// A copy whose Pi ends mid-stage starts again; the brief goes again in the
// same session, and the task finishes.
func TestACopyThatEndsMidStageIsReplaced(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Exit: true, Once: true},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	mergeCard(t, f, "T-1")
	waitLine(t, f, "Started Builder-1 again: Builder-1 ended unexpectedly.")
	if got := sentTo(t, log, `Stage \"build\"`); len(got) != 2 || got[0] != "test-builder-T-1" || got[1] != "test-builder-T-1" {
		t.Fatalf("the brief went to %v", got)
	}
}

// A hub restart with two stages running: both briefs are given again, the
// copies come back, and the pin and the Scaling list are kept.
func TestARestartWithTwoStagesRunning(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:2")
	build := pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: build.File, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waitFor(t, "both builders at work", func() bool {
		b := f.BusyWith()
		return b["builder-1"] != "" && b["builder-2"] != ""
	})
	waitFor(t, "both briefs sent", func() bool { return len(sentTo(t, log, `Stage \"build\"`)) == 2 })
	if _, err := f.SetPin("builder", ptr(2), "owner", "", false); err != nil {
		t.Fatal(err)
	}
	f.Close()
	f = open(t, dir)
	if p := f.Scale().Pins["builder"]; p == nil || p.N != 2 || p.By != "owner" {
		t.Fatalf("the pin after the restart: %+v", p)
	}
	if !hasLine(f, "Started Builder-2: 1 stage waiting for Builder.") || !hasLine(f, "Fixed Builder at 2, by you.") {
		t.Fatalf("the list after the restart: %v", sizeLog(f))
	}
	waitFor(t, "both builders at work again", func() bool {
		b := f.BusyWith()
		return b["builder-1"] != "" && b["builder-2"] != ""
	})
	build.Open()
	otherMerge(t, f, "T-1", "T-2")
	for _, s := range []string{"test-builder-T-1", "test-builder-T-2"} {
		n := 0
		for _, id := range sentTo(t, log, `Stage \"build\"`) {
			if id == s {
				n++
			}
		}
		if n != 2 {
			t.Fatalf("%s got the brief %d times, want 2: %v %v", s, n, sentTo(t, log, `Stage \"build\"`), sizeLog(f))
		}
	}
}

// At the team cap a second Builder stage waits and says why; it goes on
// once a copy is free.
func TestTheTeamCapHoldsAStage(t *testing.T) {
	dir := project(t, buildOnly, "analyst:spec", "builder:implement:1:2")
	build := pitest.NewGate(t)
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: build.File, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{TeamCap: ptr(3)}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.Say("lead", "Make beta", "")
	want := "Waiting for Builder: the team is at its cap of 3 copies. Raise it in Settings, Scaling, or it goes on when a copy is free."
	waitFor(t, "T-2 held by the cap", func() bool { return item(t, f, "T-2").Summary == want })
	waitLine(t, f, "Held Builder-2: the team is at its cap of 3.")
	build.Next()
	waitFor(t, "T-2 built on Builder-1", func() bool { return f.BusyWith()["builder-1"] == "T-2" })
	waitLine(t, f, "Builder is no longer held.")
	if hasLine(f, "Started Builder-2: 1 stage waiting for Builder.") {
		t.Fatal("a copy started past the cap")
	}
}

// Past the slow-down point no copy above lowest starts, and the task says
// so; a higher limit lets it start.
func TestTheSlowDownPointHoldsANewCopy(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:2")
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 2500, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.AddSpend(8.1)
	f.Say("lead", "Make beta", "")
	want := "Waiting for Builder: today's spend is 8.10 of 10.00 USD, so no extra copies start. Raise the limit in Settings, Spend."
	waitFor(t, "T-2 held by the spend", func() bool { return item(t, f, "T-2").Summary == want })
	if err := f.PatchConfig(ConfigPatch{SpendLimit: ptr(100.0)}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "T-2 on Builder-2", func() bool { return f.BusyWith()["builder-2"] == "T-2" })
}

// The owner and the Lead pin within their rights, in plain words.
func TestPinsAndBounds(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:2", "reviewer:review")
	pitest.Use(t)
	f := open(t, dir)
	refused := func(err error, want string) {
		t.Helper()
		if err == nil || err.Error() != want {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
	_, err := f.ScaleRole("lead", "builder", ptr(3), "three tasks")
	refused(err, "Builder can be fixed between 1 and 2 copies, its lowest and highest. To go past them, use team_seat (action scale) with anyway true, or change them with action bounds; the owner is told.")
	_, err = f.ScaleRole("lead", "builder", ptr(2), "")
	refused(err, "Say why, in a few plain words (why); it is kept in the Scaling log.")
	_, err = f.ScaleRole("builder-1", "builder", ptr(2), "more")
	refused(err, "Only the Lead can change how many copies a member runs.")
	_, err = f.ScaleRole("lead", "lead", ptr(1), "me")
	refused(err, "Lead leads the team and always runs as exactly one, so it cannot be scaled.")
	if _, err := f.ScaleRole("lead", "builder", ptr(2), "two tasks need building"); err != nil {
		t.Fatal(err)
	}
	waitLine(t, f, "Started Builder-2: Builder is fixed at 2.")
	if !hasLine(f, "Fixed Builder at 2, by the Lead: two tasks need building.") {
		t.Fatalf("%v", sizeLog(f))
	}
	_, err = f.SetPin("builder", ptr(3), "owner", "", false)
	refused(err, "Builder's highest is 2. Fix it at 3 anyway? Send it again with anyway, or raise the highest.")
	_, err = f.SetPin("builder", ptr(6), "owner", "", true)
	refused(err, "The team cap is 6 copies, the Lead included, so Builder cannot be fixed at 6. Raise the team cap in Settings, Scaling first.")
	if _, err := f.SetPin("builder", ptr(3), "owner", "", true); err != nil {
		t.Fatal(err)
	}
	_, err = f.ScaleRole("lead", "builder", nil, "back to normal")
	refused(err, "Builder is fixed by the owner. Only the owner can change that, unless you use team_seat (action scale) with anyway true; the owner is told.")
	refused(f.SetBounds("builder", 3, 2), "Builder: highest must be at least lowest.")
	refused(f.SetBounds("builder", -1, 2), "Builder: lowest must be 0 or more.")
	refused(f.SetBounds("lead", 1, 2), "Lead leads the team and always runs as exactly one, so it has no lowest or highest.")
	if err := f.SetBounds("reviewer", 0, 3); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.Scale().Roles {
		if r.Name == "reviewer" && (r.Lowest != 0 || r.Highest != 3) {
			t.Fatalf("reviewer bounds %d..%d", r.Lowest, r.Highest)
		}
	}
	if !hasLine(f, "Reviewer's lowest is now 0 and its highest 3, by you.") {
		t.Fatalf("%v", sizeLog(f))
	}
	for _, bad := range []ConfigPatch{{TeamCap: ptr(0)}, {IdleMinutes: ptr(-1.0)}, {SlowAtPercent: ptr(101)}} {
		if err := f.PatchConfig(bad); err == nil {
			t.Fatalf("%+v was taken", bad)
		}
	}
}

// The Lead's pin ends by itself once nothing waited for the idle wait.
func TestALeadPinEndsByItself(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:2")
	pitest.Use(t)
	f := open(t, dir)
	quickIdle(t, f)
	if _, err := f.ScaleRole("lead", "builder", ptr(2), "a burst is coming"); err != nil {
		t.Fatal(err)
	}
	waitLine(t, f, "Builder is back to rig-roll decides: the Lead's fixed number ended, as nothing waited for Builder for 0.1 seconds.")
	// Either copy may be the one idle long enough first: Builder-2 starts
	// a little later, and on a slow machine Builder-1 gets there first.
	one, two := "Stopped Builder-1: idle for 0.1 seconds.", "Stopped Builder-2: idle for 0.1 seconds."
	got := waitAnyLine(t, f, one, two)
	other := two
	if got == two {
		other = one
	}
	if hasLine(f, other) {
		t.Fatalf("both copies stopped, lowest is 1: %q", sizeLog(f))
	}
}

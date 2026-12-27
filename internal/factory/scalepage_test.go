package factory

import (
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// The pill names each running task with its stage, and cuts the list after
// three; Runs carries all of them for the short list it opens.
func TestThePillNamesEachRunningTask(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:4")
	heldBuild(t)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "one builder at work", func() bool { return len(f.BusyWith()) == 1 })
	if s := f.Summary(); !strings.HasPrefix(s.Pill, "Working · ") || s.PillItem == "" {
		t.Fatalf("one run: %q %q", s.Pill, s.PillItem)
	}
	f.Say("lead", "Make beta", "")
	waitFor(t, "two at work", func() bool { return len(f.BusyWith()) == 2 })
	if s := f.Summary(); s.Pill != "2 working: T-1 build, T-2 build" {
		t.Fatalf("two runs: %q", s.Pill)
	}
	f.Say("lead", "Make gamma", "")
	f.Say("lead", "Make delta", "")
	waitFor(t, "four at work", func() bool { return len(f.BusyWith()) == 4 })
	if s := f.Summary(); s.Pill != "4 working: T-1 build, T-2 build, T-3 build, …" {
		t.Fatalf("four runs: %q", s.Pill)
	}
}

// At the team cap a second Builder stage waits: the task says why, the top
// bar says the same words with the task to open, and it goes on once a copy
// is free, with no copy past the cap.
func TestAHeldTaskAndTheTopBarSayTheSame(t *testing.T) {
	dir := project(t, buildOnly, "analyst:spec", "builder:implement:1:2")
	build := heldBuild(t)
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{TeamCap: new(3)}); err != nil {
		t.Fatal(err)
	}
	if s := f.Summary(); s.HeldLine != "" || s.HeldItem != "" {
		t.Fatalf("held before anything runs: %+v", s)
	}
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.Say("lead", "Make beta", "")
	want := "Waiting for Builder: the team is at its cap of 3 copies. Raise it in Settings, Members, under Scaling, or it goes on when a copy is free."
	waitFor(t, "T-2 held by the cap", func() bool { return item(t, f, "T-2").Summary == want })
	s := f.Summary()
	if s.HeldLine != "1 task held. "+want || s.HeldItem != "T-2" {
		t.Fatalf("top bar %q, opens %q", s.HeldLine, s.HeldItem)
	}
	if b := roleInfo(t, f, "builder"); b.Hold == nil || b.Hold.Kind != "cap" || b.Hold.Wait != want {
		t.Fatalf("the role's hold: %+v", b.Hold)
	}
	waitLine(t, f, "Held Builder-2: the team is at its cap of 3.")
	build.Next()
	waitFor(t, "T-2 built on Builder-1", func() bool { return f.BusyWith()["builder-1"] == "T-2" })
	waitLine(t, f, "Builder is no longer held.")
	if hasLine(f, "Started Builder-2: 1 stage waiting for Builder.") {
		t.Fatal("a copy started past the cap")
	}
	build.Open()
	waitFor(t, "no longer held", func() bool { return f.Summary().HeldLine == "" })
}

// The three scaling fields come back in the summary.
func TestTheScalingConfigIsInTheSummary(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	if s := f.Summary(); s.TeamCap != DefaultTeamCap || s.IdleMinutes != 10 || s.SlowAtPercent != DefaultSlowAt {
		t.Fatalf("defaults: %d %v %d", s.TeamCap, s.IdleMinutes, s.SlowAtPercent)
	}
	if err := f.PatchConfig(ConfigPatch{TeamCap: new(4), IdleMinutes: new(2.5), SlowAtPercent: new(90)}); err != nil {
		t.Fatal(err)
	}
	if s := f.Summary(); s.TeamCap != 4 || s.IdleMinutes != 2.5 || s.SlowAtPercent != 90 {
		t.Fatalf("patched: %d %v %d", s.TeamCap, s.IdleMinutes, s.SlowAtPercent)
	}
}

// A role's tab carries its pin and why it last changed size.
func TestARoleSaysItsPinAndWhyItScaled(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:2", "reviewer:review:0:1")
	pitest.Use(t)
	f := open(t, dir)
	if r := roleInfo(t, f, "reviewer"); len(r.Copies) != 0 || r.Pin != nil {
		t.Fatalf("reviewer at 0: %+v", r)
	}
	if _, err := f.SetPin("builder", new(2), "owner", "", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "two builders", func() bool { return len(roleInfo(t, f, "builder").Copies) == 2 })
	b := roleInfo(t, f, "builder")
	if b.Pin == nil || b.Pin.N != 2 || b.Pin.By != "owner" {
		t.Fatalf("pin %+v", b.Pin)
	}
	if b.ScaleWhy != "Started Builder-2: Builder is fixed at 2." {
		t.Fatalf("why %q", b.ScaleWhy)
	}
	if l := roleInfo(t, f, "lead"); l.ScaleWhy != "" || l.Pin != nil {
		t.Fatalf("the Lead: %+v", l)
	}
}

// A message from the owner that waits for a free copy can be sent to a
// busy copy at once; it is given once, not again when a copy is free.
func TestAWaitingMessageCanBeSentNow(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	build := pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: build.File, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder at work", func() bool { return f.BusyWith()["builder-1"] == "T-1" && f.Member("builder-1").Busy() })
	if _, err := f.Say("builder", "Check the blue door", ""); err != nil {
		t.Fatal(err)
	}
	var note Event
	waitFor(t, "the waiting note", func() bool {
		for _, e := range f.Since(0) {
			if e.Kind == "note" && e.Member == "builder" && e.ID != "" {
				note = e
				return true
			}
		}
		return false
	})
	if note.Text != "Waiting for a free Builder (1 busy: T-1). Your message goes to the first copy that is free." || note.Raw != "builder-1" {
		t.Fatalf("note %+v", note)
	}
	if w := roleInfo(t, f, "builder").Waits; len(w) != 1 || w[0] != note.ID {
		t.Fatalf("waits %v", w)
	}
	if err := f.SendNow(note.ID, "lead"); err == nil || err.Error() != "There is no copy \"lead\" of Builder." {
		t.Fatalf("to the Lead: %v", err)
	}
	if err := f.SendNow(note.ID, "builder-3"); err == nil {
		t.Fatal("to a copy that is not there")
	}
	if err := f.SendNow("W-99", "builder-1"); err == nil || !strings.Contains(err.Error(), "no longer waiting") {
		t.Fatalf("unknown: %v", err)
	}
	if err := f.SendNow(note.ID, "builder-1"); err != nil {
		t.Fatal(err)
	}
	if err := f.SendNow(note.ID, "builder-1"); err == nil {
		t.Fatal("sent twice")
	}
	if w := roleInfo(t, f, "builder").Waits; len(w) != 0 {
		t.Fatalf("still waiting: %v", w)
	}
	waitFor(t, "the message given", func() bool { return len(sentTo(t, log, "Check the blue door")) == 1 })
	build.Open()
	waitFor(t, "T-1 built", func() bool { return !f.Member("builder-1").Busy() && f.BusyWith()["builder-1"] == "" })
	time.Sleep(4 * deliverPoll)
	// The Lead reads the Builder's reply to it in the hand-over; that is no
	// delivery of the message.
	got := slices.DeleteFunc(sentTo(t, log, "Check the blue door"), func(id string) bool { return id == "test-lead" })
	if len(got) != 1 {
		t.Fatalf("given %d times: %v", len(got), got)
	}
	f.mu.Lock()
	left := f.msgWait["builder"]
	f.mu.Unlock()
	if left != 0 {
		t.Fatalf("msgWait %d", left)
	}
}

// A fixed number the team cap does not let run says why, on the role and in
// Scaling, though no work waits.
func TestAFixedNumberPastTheCapSaysWhy(t *testing.T) {
	dir := project(t, buildOnly, "analyst:spec", "builder:implement:1:3", "reviewer:review")
	pitest.Use(t)
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{TeamCap: new(5)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SetPin("builder", new(4), "owner", "", true); err != nil {
		t.Fatal(err)
	}
	waitLine(t, f, "Held Builder-3: the team is at its cap of 5.")
	b := roleInfo(t, f, "builder")
	if len(b.Copies) != 2 || b.Hold == nil || b.Hold.Wait != "Builder is fixed at 4 but only 2 run: the team is at its cap of 5 copies. Raise the team cap in Settings, Members, under Scaling." {
		t.Fatalf("builder %+v hold %+v", b.Copies, b.Hold)
	}
	if err := f.PatchConfig(ConfigPatch{TeamCap: new(7)}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "four builders", func() bool { return len(roleInfo(t, f, "builder").Copies) == 4 })
	if b := roleInfo(t, f, "builder"); b.Hold != nil {
		t.Fatalf("still held: %+v", b.Hold)
	}
}

package factory

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// Past the number a seat may run, idle copies stop at once, highest first;
// working ones never; within it the idle wait holds.
func TestScalingDownStopsIdleCopiesFirst(t *testing.T) {
	later := t0.Add(10 * time.Minute)
	off := func(in scaleInput) scaleInput { in.off = true; return in }
	for _, tc := range []struct {
		name string
		in   scaleInput
		want string
	}{
		{"a low idle copy goes, the busy ones stay",
			input(t0, sRole("worker", 1, 6, 5, true, false, true, true, true, true, true, true, true, true)),
			"Stopped Worker-2: 6 is Worker's highest now."},
		{"several idle: the highest first, and only as many as are past",
			input(t0, sRole("worker", 1, 6, 0, false, true, false, true, false, true, true, true)),
			"Stopped Worker-5: 6 is Worker's highest now.\nStopped Worker-3: 6 is Worker's highest now."},
		{"past it and all at work: none is stopped",
			input(t0, sRole("worker", 1, 2, 3, true, true, true)), ""},
		{"within it an idle copy waits",
			input(t0, sRole("worker", 1, 6, 0, false, false, false)), ""},
		{"down past it at once, then on by the idle wait",
			input(later, sRole("worker", 1, 2, 0, true, false, false)),
			"Stopped Worker-3: 2 is Worker's highest now.\nStopped Worker-2: idle for 10 minutes."},
		{"with Scaling off an idle extra copy stops at once",
			off(input(t0, sRole("worker", 1, 3, 1, true, false))),
			"Stopped Worker-2: scaling is switched off, so Worker stays at its lowest of 1."},
	} {
		if got := says(scale(tc.in)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// gatedTasks holds the build of each of the tasks T-1..T-n behind a gate of
// its own.
func gatedTasks(t *testing.T, n int) map[string]pitest.Gate {
	gates := map[string]pitest.Gate{}
	var rules []pitest.Rule
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("T-%d", i)
		gates[id] = pitest.NewGate(t)
		rules = append(rules, pitest.Rule{Match: "on the branch rig-roll/" + id + "-", Reply: "Built it.", Until: gates[id].File,
			Write: &pitest.Write{Path: id + ".txt", Text: "new\n"}})
	}
	pitest.Use(t, rules...)
	return gates
}

func newTasks(t *testing.T, f *Factory, n int) {
	t.Helper()
	for range n {
		if _, err := f.CreateTaskIn("lead", "Make it", "Make it.", "", ""); err != nil {
			t.Fatal(err)
		}
	}
}

func atOnce(t *testing.T, f *Factory, v string) {
	t.Helper()
	if err := f.PatchConfig(ConfigPatch{TasksAtOnce: []byte(v)}); err != nil {
		t.Fatal(err)
	}
}

func inLineFor(f *Factory, role string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.roleLine(role)
}

func copyCount(f *Factory, role string) int { return len(strings.Fields(copiesOf(f, role))) }

// finishBuild lets the build of the copy's task end, and waits for the copy to
// be free of it.
func finishBuild(t *testing.T, f *Factory, gates map[string]pitest.Gate, copyName string) string {
	t.Helper()
	id := f.BusyWith()[copyName]
	if id == "" {
		t.Fatalf("%s is not at work: %v", copyName, f.BusyWith())
	}
	gates[id].Open()
	waitFor(t, copyName+" done with "+id, func() bool { return f.BusyWith()[copyName] != id })
	return id
}

// The owner's case: 10 copies, Highest lowered to 6, a low copy idle, the
// rest at work and more in line than there are copies.
func TestLoweringHighestDrainsTheSeat(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:10")
	gates := gatedTasks(t, 23)
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{TeamCap: ptr(12)}); err != nil {
		t.Fatal(err)
	}
	newTasks(t, f, 10)
	waitFor(t, "ten at work", func() bool { return len(f.BusyWith()) == 10 })
	atOnce(t, f, "1") // hold the line, so that a copy can sit idle
	newTasks(t, f, 12)
	cardShown(t, f, finishBuild(t, f, gates, "builder-2"), "merge") // its task has left the build
	if n := copyCount(f, "builder"); n != 10 {
		t.Fatalf("within its highest an idle copy waits: %d copies", n)
	}

	if err := f.SetBounds("builder", 1, 6); err != nil {
		t.Fatal(err)
	}
	waitLine(t, f, "Builder's lowest is now 1 and its highest 6, by you. 4 copies are past it and stop as they finish.")
	waitLine(t, f, "Stopped Builder-2: 6 is Builder's highest now.")
	if got := copiesOf(f, "builder"); got != "builder-1 builder-3 builder-4 builder-5 builder-6 builder-7 builder-8 builder-9 builder-10" {
		t.Fatalf("after the idle one: %q", got)
	}
	if n := len(f.BusyWith()); n != 9 {
		t.Fatalf("a working copy was cut: %v", f.BusyWith())
	}

	// With the owner's own limit off again, the drain itself holds new tasks.
	atOnce(t, f, `""`)
	f.mu.Lock()
	slots := f.slots()
	f.mu.Unlock()
	if slots != 6 || started(item(t, f, "T-11")) {
		t.Fatalf("during the drain %d tasks may run at once", slots)
	}

	atOnce(t, f, "21") // the tasks in line start and wait for a copy
	waitFor(t, "twelve stages in line", func() bool { return len(inLineFor(f, "builder")) == 12 })
	first := inLineFor(f, "builder")[0]
	want := "Waiting for Builder: 9 copies are at work and 6 is Builder's highest now. It goes on when fewer than 6 are."
	waitFor(t, "the drain said on the task", func() bool { return item(t, f, first).Summary == want })
	waitLine(t, f, "Held Builder-7: 6 is Builder's highest.")

	for i, c := range []string{"builder-1", "builder-7", "builder-4"} {
		finishBuild(t, f, gates, c)
		waitLine(t, f, "Stopped B"+c[1:]+": 6 is Builder's highest now.")
		if n := copyCount(f, "builder"); n != 8-i {
			t.Fatalf("after %s: %q", c, copiesOf(f, "builder"))
		}
		if n := len(inLineFor(f, "builder")); n != 12 {
			t.Fatalf("after %s: %d in line, a new stage was given", c, n)
		}
	}
	finishBuild(t, f, gates, "builder-3")
	waitFor(t, "the first in line at a kept copy", func() bool { return slices.Contains([]string{f.BusyWith()["builder-3"]}, first) })
	if got := copiesOf(f, "builder"); got != "builder-3 builder-5 builder-6 builder-8 builder-9 builder-10" || len(inLineFor(f, "builder")) != 11 {
		t.Fatalf("the seat settles at 6: %q, %d in line", got, len(inLineFor(f, "builder")))
	}

	atOnce(t, f, `""`)
	newTasks(t, f, 1)
	if it := item(t, f, "T-23"); started(it) || slices.Contains(active(f), "T-23") {
		t.Fatalf("a new task past the number started: %q", it.Summary)
	}
	if n := len(inLineFor(f, "builder")); n != 11 {
		t.Fatalf("started tasks stay started: %d in line", n)
	}
}

// A seat fixed below what the builders may run no longer sets how many
// tasks run at once.
func TestASeatFixedLowLeavesTheLimitToTheBuilders(t *testing.T) {
	f := heldOpen(t, project(t, buildReview, "builder:implement:1:2", "reviewer:custom:1:5"))
	defer f.Close()
	if _, err := f.SetPin("reviewer", ptr(1), "owner", "", false); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	n, why := f.slots(), f.slotsWhy()
	f.mu.Unlock()
	if n != 2 || why != "2 is Builder's highest" {
		t.Fatalf("%d tasks may run, %q", n, why)
	}
}

// Fixing a lower number and switching Scaling off drain the seat the same
// way, for the choice of a copy and for new tasks.
func TestAFixedNumberAndScalingOffDrainTheSeat(t *testing.T) {
	for name, c := range map[string]struct {
		lower       func(*Factory) error
		why, drains string
	}{
		"fixed": {func(f *Factory) error {
			_, err := f.SetPin("builder", ptr(1), "owner", "", false)
			return err
		}, "Builder is fixed at 1.", "Builder is fixed at 1 by you"},
		"off": {func(f *Factory) error { return f.PatchConfig(ConfigPatch{Scaling: ptr(false)}) },
			"scaling is switched off, so Builder stays at its lowest of 1.", "Builder runs as 1 copy while Scaling is off"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, buildOnly, "builder:implement:1:3")
			gates := gatedTasks(t, 4)
			f := open(t, dir)
			atOnce(t, f, "4")
			newTasks(t, f, 4)
			waitFor(t, "three at work, one in line", func() bool { return len(f.BusyWith()) == 3 && len(inLineFor(f, "builder")) == 1 })
			if err := c.lower(f); err != nil {
				t.Fatal(err)
			}
			want := "Waiting for Builder: 3 copies are at work and " + c.drains + " now. It goes on when none is."
			first := inLineFor(f, "builder")[0]
			waitFor(t, "the drain said on the task", func() bool { return item(t, f, first).Summary == want })
			finishBuild(t, f, gates, "builder-1")
			waitLine(t, f, "Stopped Builder-1: "+c.why)
			if n := len(inLineFor(f, "builder")); n != 1 || copyCount(f, "builder") != 2 {
				t.Fatalf("%d in line, copies %q", n, copiesOf(f, "builder"))
			}
			atOnce(t, f, `""`)
			f.mu.Lock()
			slots := f.slots()
			f.mu.Unlock()
			if slots != 1 {
				t.Fatalf("%d tasks may start at once", slots)
			}
		})
	}
}

// Raising the number during a drain keeps the copies that are left, and a
// copy that waits for the owner's answer is not stopped.
func TestRaisingDuringADrainKeepsTheCopies(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:3")
	gates := gatedTasks(t, 3)
	f := open(t, dir)
	newTasks(t, f, 3)
	waitFor(t, "three at work", func() bool { return len(f.BusyWith()) == 3 })
	asker := f.BusyWith()["builder-3"]
	if _, err := f.AskOwner("builder-3", askWords("Which name?"), nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.SetBounds("builder", 1, 1); err != nil {
		t.Fatal(err)
	}
	waitLine(t, f, "Builder's lowest is now 1 and its highest 1, by you. 2 copies are past it and stop as they finish.")
	gates[asker].Open()
	finishBuild(t, f, gates, "builder-1")
	waitLine(t, f, "Stopped Builder-1: 1 is Builder's highest now.")
	if err := f.SetBounds("builder", 1, 3); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if got := copiesOf(f, "builder"); got != "builder-2 builder-3" || f.BusyWith()["builder-3"] != asker {
		t.Fatalf("copies %q, at work %v", got, f.BusyWith())
	}
}

// A task sent back after its copy has gone runs on another copy, on the
// same branch.
func TestATaskSentBackAfterTheDrainRunsOnAnotherCopy(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:2")
	gates := gatedTasks(t, 2)
	f := open(t, dir)
	newTasks(t, f, 2)
	waitFor(t, "two at work", func() bool { return len(f.BusyWith()) == 2 })
	sent := f.BusyWith()["builder-2"]
	other := f.BusyWith()["builder-1"]
	finishBuild(t, f, gates, "builder-2")
	card := cardShown(t, f, sent, "merge")
	if err := f.SetBounds("builder", 1, 1); err != nil {
		t.Fatal(err)
	}
	waitLine(t, f, "Stopped Builder-2: 1 is Builder's highest now.")
	if err := f.Answer(card.ID, "other", "Again."); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sent back, waiting", func() bool { return slices.Contains(inLineFor(f, "builder"), sent) })
	gates[other].Open()
	cardShown(t, f, other, "merge")
	waitFor(t, "built again on the copy that stayed", func() bool {
		it := item(t, f, sent)
		return it.Summary == "Waiting for the merge of "+other+" first." && it.Run.Members["builder"] == "builder-1"
	})
	if got := git(t, dir, "ls-tree", "--name-only", item(t, f, sent).Branch); !strings.Contains(got, sent+".txt") {
		t.Fatalf("the branch holds %q", got)
	}
}

// A draining seat gives a free copy neither a stage nor a message while as
// many as it may run are at work.
func TestADrainingSeatGivesNothingNew(t *testing.T) {
	f := heldOpen(t, project(t, buildOnly, "builder:implement:1:3"))
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.role("builder")
	f.addCopy(r)
	f.addCopy(r)
	f.members = f.allCopies()
	f.st.Pins = map[string]*Pin{"builder": {N: 1, By: "owner"}}
	it := &Item{ID: "T-9", Run: &Run{Members: map[string]string{"builder": "builder-2"}}}
	f.busy["builder-1"] = "T-1"
	if m := f.freeCopy(it, r); m != nil {
		t.Fatalf("a stage went to %s", m.Copy)
	}
	if m := f.routeCopySkip(r, "", ""); m != nil && m.Copy != "builder-1" {
		t.Fatalf("a message went to %s", m.Copy)
	}
	delete(f.busy, "builder-1")
	if m := f.freeCopy(it, r); m == nil || m.Copy != "builder-2" {
		t.Fatalf("with none at work the stage goes to %v", m)
	}
}

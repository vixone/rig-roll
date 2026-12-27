package factory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// Most tests here are about teams that scale; realDefault undoes this for one.
func init() { scaleNewTeams = true }

// setScaling is the switch in Settings, Members, under Scaling.
func setScaling(t *testing.T, f *Factory, on bool) {
	t.Helper()
	if err := f.PatchConfig(ConfigPatch{Scaling: new(on)}); err != nil {
		t.Fatal(err)
	}
}

// realDefault gives a test the default a new team has outside this package's
// tests.
func realDefault(t *testing.T) {
	t.Helper()
	scaleNewTeams = false
	t.Cleanup(func() { scaleNewTeams = true })
}

func slotsOf(f *Factory) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.slots()
}

// A new team starts with Scaling off and one copy of each member, but for
// the Swarm crew and Lead and workers, which start with it on.
func TestANewTeamStartsWithScalingOff(t *testing.T) {
	realDefault(t)
	on := map[string]int{"swarm": 10, "workers": 2} // the most Workers
	for _, name := range []string{"starter", "debug", "research", "solo", "factory", "swarm", "workers"} {
		t.Run(name, func(t *testing.T) {
			f := heldOpen(t, template(t, name, true))
			if got := !f.Config().NoScale; got != (on[name] > 0) {
				t.Fatalf("Scaling on: %v", got)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			for _, r := range f.roles {
				if len(r.copies) != 1 {
					t.Errorf("%s starts %d copies", r.Name, len(r.copies))
				}
				if r.Name == "worker" && (r.Lowest != 1 || r.Highest != on[name]) {
					t.Errorf("Workers run %d to %d", r.Lowest, r.Highest)
				}
			}
		})
	}
}

// A team that exists keeps its switch, on or off, whatever its factory.yaml
// says: after a restart, a definition that changed, and a move.
func TestATeamThatExistsKeepsItsScaling(t *testing.T) {
	realDefault(t)
	for _, on := range []bool{true, false} {
		dir := project(t, buildReview, "builder:implement:1:6", "reviewer:review:1:2")
		pitest.Use(t)
		f := heldOpen(t, dir)
		setScaling(t, f, on)
		yaml := filepath.Join(DefDir(dir), "factory.yaml")
		for _, line := range []string{"", "x-rig-roll:\n  scaling: " + map[bool]string{true: "false", false: "true"}[on] + "\n"} {
			f.Close()
			b := read(t, yaml)
			os.WriteFile(yaml, []byte(b+line), 0o644)
			if err := Restored(dir, []string{"/elsewhere"}, false); err != nil {
				t.Fatal(err)
			}
			f = heldOpen(t, dir)
			if err := f.Reload(); err != nil {
				t.Fatal(err)
			}
			if got := !f.Config().NoScale; got != on {
				t.Fatalf("on=%v, yaml %q: Scaling on is now %v", on, line, got)
			}
			if r := f.role("builder"); r.Highest != 6 {
				t.Fatalf("highest %d", r.Highest)
			}
		}
	}
}

// With Scaling off only the lowest or fixed numbers make places; on, the
// highest do, with nothing else to set.
func TestScalingOffCountsTheLowestAndFixedNumbers(t *testing.T) {
	realDefault(t)
	dir := project(t, buildReview, "builder:implement:1:3", "reviewer:review:0:2")
	f := heldOpen(t, dir)
	want := func(what string, n int) {
		t.Helper()
		if got := slotsOf(f); got != n {
			t.Fatalf("%s: %d places, want %d", what, got, n)
		}
	}
	want("off", 1)
	setAtOnce(t, f, "5")
	want("off, 5 set", 1)
	setScaling(t, f, true)
	want("on, 5 set", 5)
	setAtOnce(t, f, "null")
	setAtOnce(t, f, `""`)
	want("on", 3)
	setScaling(t, f, false)
	if _, err := f.SetPin("builder", new(2), "owner", "", false); err != nil {
		t.Fatal(err)
	}
	want("off, fixed at 2", 2)
	f.mu.Lock()
	defer f.mu.Unlock()
	if got, w := f.slotsWhy(), "Builder is fixed at 2 by you"; got != w {
		t.Errorf("why %q", got)
	}
	delete(f.st.Pins, "builder")
	if got, w := f.slotsWhy(), "Builder runs as 1 copy while Scaling is off"; got != w {
		t.Errorf("why %q, want %q", got, w)
	}
}

// With Scaling off a member with a lowest of 0 still gets one copy, or its
// tasks would wait for ever.
func TestScalingOffStillRunsOneCopy(t *testing.T) {
	out := scale(scaleInput{off: true, roles: []scaleRole{{Name: "r", Label: "R", Highest: 3, Waiting: 2}}})
	if len(out.starts) != 1 || !strings.HasPrefix(out.starts[0].Reason, "Started R-1:") {
		t.Fatalf("starts %+v", out.starts)
	}
}

// Switched off while two copies work, both finish. A new task then waits
// for Scaling, the sign says so, and switching it on starts the task.
func TestScalingSwitchedOffAndOnWhileCopiesWork(t *testing.T) {
	realDefault(t)
	dir := project(t, buildOnly, "builder:implement:1:3")
	build := heldBuild(t)
	f := open(t, dir)
	setScaling(t, f, true)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waitFor(t, "two builders at work", func() bool { return busyCount(f, "builder") == 2 })
	if s := f.Summary().Scaling; s.Waiting != 0 {
		t.Fatalf("waiting while on: %+v", s)
	}
	setScaling(t, f, false)
	if s := f.Summary().Scaling; s.Waiting != 0 || s.State != "off" {
		t.Fatalf("off with nothing waiting: %+v", s)
	}
	f.Say("lead", "Make gamma", "")
	want := "Queued: 2 tasks are ahead of it, and Builder runs as 1 copy while Scaling is off. It starts when a place is free."
	waitFor(t, "T-3 in line", func() bool { return item(t, f, "T-3").Summary == want })
	if s := f.Summary().Scaling; s.Waiting != 1 || s.Text != "Scaling: off · 1 task waits" {
		t.Fatalf("sign %+v", s)
	}
	if n := busyCount(f, "builder"); n != 2 {
		t.Fatalf("%d builders at work after switching off", n)
	}
	setScaling(t, f, true)
	waitFor(t, "a third builder", func() bool { return busyCount(f, "builder") == 3 })
	build.Open()
	mergeAll(t, f, "T-1", "T-2", "T-3")
}

// The Lead switches Scaling for the owner: the log says so, and its Pi
// starts again with a prompt that says what now holds.
func TestTheLeadLearnsOfTheScalingSwitch(t *testing.T) {
	realDefault(t)
	dir := project(t, buildOnly, "builder:implement:1:3")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	prompt := func() string {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.composePrompt(f.member("lead"), dir)
	}
	line := func() string {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.leadTeamLine()
	}
	if p := prompt(); !strings.Contains(p, "- Scaling is off:") || strings.Contains(p, splitTitle) {
		t.Fatalf("prompt:\n%s", p)
	}
	for _, on := range []bool{true, false} {
		lead := f.Member("lead")
		lead.mu.Lock()
		lead.needRestart = false
		lead.mu.Unlock()
		if err := f.PatchConfig(ConfigPatch{Scaling: new(on), ByLead: true}); err != nil {
			t.Fatal(err)
		}
		word := map[bool]string{true: "on", false: "off"}[on]
		lead.mu.Lock()
		restart := lead.needRestart
		lead.mu.Unlock()
		if !restart {
			t.Errorf("switched %s: the Lead's Pi keeps the old prompt", word)
		}
		if p := prompt(); !strings.Contains(p, "- Scaling is "+word+":") {
			t.Errorf("switched %s, prompt:\n%s", word, p)
		}
		// The principle to split work comes and goes with the switch.
		if got := strings.Contains(prompt(), splitTitle); got != on {
			t.Errorf("switched %s: told to split: %v", word, got)
		}
		if l := line(); !strings.Contains(l, "Scaling is "+word+".") {
			t.Errorf("team line %q", l)
		}
		if got := f.Scale().Entries[0].Text; !strings.Contains(got, "switched "+word+", by the Lead") {
			t.Errorf("log %q", got)
		}
	}
}

// With Scaling off, a task that leaves the Builder's line ends its run while
// another holds the one Builder: the next in line still says why it waits.
func TestATaskHeldByScalingOffSaysWhy(t *testing.T) {
	realDefault(t)
	dir := project(t, buildReview, "builder:implement:1:3", "reviewer:review")
	build, review := pitest.NewGate(t), pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.", Until: review.File},
		pitest.Rule{Match: "on the branch rig-roll/T-2-", Reply: "Built it.", Until: build.File},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waitFor(t, "T-2 at the Builder", func() bool { return slices.Contains(active(f), "T-2") })
	f.Say("lead", "Make gamma", "")
	waitFor(t, "T-3 in line", func() bool { return strings.HasPrefix(item(t, f, "T-3").Summary, "Queued") })
	review.Open()
	waitFor(t, "T-1 at its merge card", func() bool { return !slices.Contains(active(f), "T-1") })
	waitFor(t, "T-3 says why it waits", func() bool { return strings.Contains(item(t, f, "T-3").Summary, "while Scaling is off") })
	time.Sleep(time.Second) // and the engine's next looks do not start it
	if got := item(t, f, "T-3").Summary; !strings.Contains(got, "while Scaling is off") {
		t.Fatalf("T-3 says %q", got)
	}
}

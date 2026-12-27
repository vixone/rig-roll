package factory

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func init() {
	// The loop's slow timer, short so tests see the idle wait end.
	scaleTick = 50 * time.Millisecond
	// A hold must stay away this long before the list says it ended.
	holdSettle = 300 * time.Millisecond
}

var t0 = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// sRole is a scaleRole for the table tests: copies busy or idle since t0.
func sRole(name string, lo, hi, waiting int, busy ...bool) scaleRole {
	label := title(name)
	r := scaleRole{Name: name, Label: label, Lowest: lo, Highest: hi, Waiting: waiting}
	if waiting > 0 {
		r.OldestWait = t0
	}
	for i, b := range busy {
		n := i + 1
		r.Copies = append(r.Copies, scaleCopy{Name: name + "-" + strconv.Itoa(n), Label: label + "-" + strconv.Itoa(n), N: n, Busy: b, IdleSince: t0})
		if b {
			r.Running++
		}
	}
	return r
}

func lead() scaleRole {
	return scaleRole{Name: "lead", Label: "Lead", Lead: true, Lowest: 1, Highest: 1, Copies: []scaleCopy{{Name: "lead", Label: "Lead", N: 1}}}
}

func input(now time.Time, roles ...scaleRole) scaleInput {
	return scaleInput{now: now, teamCap: 6, idleWait: 10 * time.Minute, limit: 10, slowAt: 80, roles: append([]scaleRole{lead()}, roles...)}
}

func says(out scaleOutput) string {
	var lines []string
	for _, u := range out.unpins {
		lines = append(lines, u.reason)
	}
	for _, s := range out.stops {
		lines = append(lines, s.reason)
	}
	for _, s := range out.starts {
		lines = append(lines, s.Reason)
	}
	for _, h := range out.holds {
		lines = append(lines, h.Log+" | "+h.Wait)
	}
	return strings.Join(lines, "\n")
}

func TestTheScalingLoop(t *testing.T) {
	later := t0.Add(10 * time.Minute)
	pinned := func(r scaleRole, n int, by string) scaleRole {
		r.Pin = &scalePin{N: n, By: by, At: t0}
		return r
	}
	failing := func(r scaleRole, n int, at time.Time) scaleRole {
		r.Fails, r.FailAt, r.FailErr = n, at, "no model"
		return r
	}
	spend := func(in scaleInput, v float64) scaleInput { in.spend = v; return in }
	capped := func(in scaleInput, n int) scaleInput { in.teamCap = n; return in }
	tests := []struct {
		name string
		in   scaleInput
		want string
	}{
		{"nothing waits: nothing changes", input(t0, sRole("builder", 1, 2, 0, false)), ""},
		{"a stage waits and the copy is busy: start one",
			input(t0, sRole("builder", 1, 2, 1, true)),
			"Started Builder-2: 1 stage waiting for Builder."},
		{"two waiting, one copy busy: one start per pass",
			input(t0, sRole("builder", 1, 3, 2, true)),
			"Started Builder-2: 2 stages waiting for Builder."},
		{"a free copy takes the waiting stage: no start",
			input(t0, sRole("builder", 1, 2, 1, false)), ""},
		{"at its highest: no start, no hold",
			input(t0, sRole("builder", 1, 2, 1, true, true)), ""},
		{"below its lowest: start without waiting",
			input(t0, sRole("analyst", 2, 2, 0, false)),
			"Started Analyst-2: Analyst's lowest is 2."},
		{"lowest 0 and nothing waits: no copy",
			input(t0, sRole("reviewer", 0, 1, 0)), ""},
		{"lowest 0 and a stage waits: start",
			input(t0, sRole("reviewer", 0, 1, 1)),
			"Started Reviewer-1: 1 stage waiting for Reviewer."},
		{"idle for less than the idle wait: kept",
			input(t0.Add(9*time.Minute), sRole("builder", 1, 2, 0, false, false)), ""},
		{"idle for the idle wait above wanted: the highest number stops",
			input(later, sRole("builder", 1, 3, 0, false, false, false)),
			"Stopped Builder-3: idle for 10 minutes.\nStopped Builder-2: idle for 10 minutes."},
		{"the idle copy stops, never the busy one",
			input(later, sRole("builder", 1, 2, 0, false, true)),
			"Stopped Builder-1: idle for 10 minutes."},
		{"a busy copy is never stopped, even pinned down",
			input(later, pinned(sRole("builder", 1, 2, 0, true, true), 1, "owner")), ""},
		{"fixed down: the idle one stops at once, not after the idle wait",
			input(t0, pinned(sRole("builder", 1, 2, 0, true, false), 1, "owner")),
			"Stopped Builder-2: Builder is fixed at 1."},
		{"fixed down: the busy one is kept, the idle one stops",
			input(t0, pinned(sRole("builder", 1, 3, 0, false, true, true), 1, "owner")),
			"Stopped Builder-1: Builder is fixed at 1."},
		{"fixed up past a full team cap: held, and says why",
			capped(input(t0, sRole("analyst", 1, 1, 0, false), pinned(sRole("builder", 1, 3, 0, false, false, false), 4, "owner")), 5),
			"Held Builder-4: the team is at its cap of 5. | Builder is fixed at 4 but only 3 run: the team is at its cap of 5 copies. Raise the team cap in Settings, Members, under Scaling."},
		{"fixed up at the spend limit: held, and says why",
			spend(input(t0, pinned(sRole("builder", 1, 3, 0, false), 2, "owner")), 10),
			"Held Builder-2: today's spend limit is reached. | Builder is fixed at 2 but only 1 runs: today's spend limit is reached, so no extra copies start. Raise it in Settings, Members, under Limits."},
		{"pinned below what waits: the idle one stops, and says why",
			input(later, pinned(sRole("builder", 1, 3, 1, true, true, false), 2, "owner")),
			"Stopped Builder-3: Builder is fixed at 2."},
		{"pinned up with nothing waiting: starts",
			input(t0, pinned(sRole("builder", 1, 2, 0, false), 2, "owner")),
			"Started Builder-2: Builder is fixed at 2."},
		{"an owner's pin past highest is obeyed",
			input(t0, pinned(sRole("builder", 1, 2, 0, false, false), 3, "owner")),
			"Started Builder-3: Builder is fixed at 3."},
		{"pinned at the count: a waiting stage does not add one",
			input(t0, pinned(sRole("builder", 1, 3, 2, true), 1, "owner")), ""},
		{"the Lead's pin ends after the idle wait with nothing waiting",
			input(later, pinned(sRole("builder", 1, 2, 0, false, false), 2, "lead")),
			"Builder is back to rig-roll decides: the Lead's fixed number ended, as nothing waited for Builder for 10 minutes.\nStopped Builder-2: idle for 10 minutes."},
		{"the Lead's pin stays while work waits",
			input(later, pinned(sRole("builder", 1, 2, 1, true, true), 2, "lead")), ""},
		{"an owner's pin does not end by itself",
			input(later.Add(time.Hour), pinned(sRole("builder", 1, 2, 0, false, false), 2, "owner")), ""},
		{"the team cap holds a start",
			capped(input(t0, sRole("analyst", 1, 1, 0, true), sRole("builder", 1, 2, 1, true)), 3),
			"Held Builder-2: the team is at its cap of 3. | Waiting for Builder: the team is at its cap of 3 copies. Raise it in Settings, Members, under Scaling, or it goes on when a copy is free."},
		{"the cap does not keep a role below its lowest",
			capped(input(t0, sRole("analyst", 1, 1, 0, true), sRole("builder", 2, 2, 0, true)), 3),
			"Started Builder-2: Builder's lowest is 2."},
		{"past the slow-down point: no copy above lowest",
			spend(input(t0, sRole("builder", 1, 2, 1, true)), 8.1),
			"Held Builder-2: today's spend is $8.10 of $10, past the slow-down point of 80%. | Waiting for Builder: today's spend is $8.10 of $10, so no extra copies start. Raise the limit in Settings, Members, under Limits."},
		{"under the slow-down point: starts",
			spend(input(t0, sRole("builder", 1, 2, 1, true)), 7.9),
			"Started Builder-2: 1 stage waiting for Builder."},
		{"at the spend limit: held",
			spend(input(t0, sRole("builder", 1, 2, 1, true)), 10),
			"Held Builder-2: today's spend limit is reached. | Waiting for Builder: today's spend limit is reached, so no extra copies start. Raise it in Settings, Members, under Limits."},
		{"two start failures: tried again at once",
			input(t0, failing(sRole("builder", 1, 2, 1, true), 2, t0)),
			"Started Builder-2: 1 stage waiting for Builder."},
		{"three start failures: waits a minute",
			input(t0.Add(30*time.Second), failing(sRole("builder", 1, 2, 1, true), 3, t0)),
			"Held Builder-2: Builder cannot start: no model. | Waiting for Builder: it cannot start (no model). Fix it in Models; rig-roll tries again in 30 seconds."},
		{"three start failures: after the minute it tries",
			input(t0.Add(time.Minute), failing(sRole("builder", 1, 2, 1, true), 3, t0)),
			"Started Builder-2: 1 stage waiting for Builder."},
		{"five start failures: four minutes",
			input(t0.Add(3*time.Minute), failing(sRole("builder", 1, 2, 1, true), 5, t0)),
			"Held Builder-2: Builder cannot start: no model. | Waiting for Builder: it cannot start (no model). Fix it in Models; rig-roll tries again in 1 minute."},
		{"an idle copy that ended is stopped; started again under lowest",
			input(t0, func() scaleRole { r := sRole("analyst", 1, 1, 0, false); r.Copies[0].Ended = true; return r }()),
			"Stopped Analyst-1: it ended unexpectedly.\nStarted Analyst-1 again: Analyst-1 ended unexpectedly."},
		{"an ended copy above lowest is not started again",
			input(t0, func() scaleRole { r := sRole("builder", 1, 2, 0, false, false); r.Copies[1].Ended = true; return r }()),
			"Stopped Builder-2: it ended unexpectedly."},
		{"the Lead is never scaled",
			input(later, func() scaleRole { l := lead(); l.Waiting = 3; return l }()), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := says(scale(tc.in)); got != tc.want {
				t.Fatalf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// Roles with work waiting take turns by their oldest waiting stage, and the
// cap gives the last place to the one that waited least.
func TestRolesTakeTurnsByTheirOldestWaitingStage(t *testing.T) {
	a := sRole("analyst", 1, 2, 1, true)
	a.OldestWait = t0.Add(time.Minute)
	b := sRole("builder", 1, 2, 1, true)
	b.OldestWait = t0
	in := input(t0.Add(2*time.Minute), a, b)
	in.teamCap = 4
	out := scale(in)
	if len(out.starts) != 1 || out.starts[0].Role != "builder" {
		t.Fatalf("starts %+v", out.starts)
	}
	if len(out.holds) != 1 || out.holds[0].Role != "analyst" || out.holds[0].Kind != "cap" {
		t.Fatalf("holds %+v", out.holds)
	}
}

func TestStartBackoff(t *testing.T) {
	want := map[int]time.Duration{0: 0, 2: 0, 3: time.Minute, 4: 2 * time.Minute, 5: 4 * time.Minute, 6: 8 * time.Minute, 7: 10 * time.Minute, 30: 10 * time.Minute}
	for n, d := range want {
		if got := startBackoff(n); got != d {
			t.Fatalf("%d fails: %s, want %s", n, got, d)
		}
	}
}

// With scaling switched off every role stays at its lowest: no copy starts
// for waiting work, a copy below the lowest still starts, a pin is still
// obeyed, and an idle extra copy stops after the idle wait.
func TestScalingSwitchedOff(t *testing.T) {
	later := t0.Add(10 * time.Minute)
	off := func(in scaleInput) scaleInput { in.off = true; return in }
	pinned := func(r scaleRole, n int) scaleRole {
		r.Pin = &scalePin{N: n, By: "owner", At: t0}
		return r
	}
	tests := []struct {
		name string
		in   scaleInput
		want string
	}{
		{"a stage waits and the copy is busy: no start, no hold",
			off(input(t0, sRole("builder", 1, 3, 1, true))), ""},
		{"below its lowest: still starts",
			off(input(t0, sRole("analyst", 2, 3, 0, false))),
			"Started Analyst-2: Analyst's lowest is 2."},
		{"a pin is still obeyed",
			off(input(t0, pinned(sRole("builder", 1, 3, 0, false), 2))),
			"Started Builder-2: Builder is fixed at 2."},
		{"an idle extra copy stops after the idle wait, and says why",
			off(input(later, sRole("builder", 1, 3, 1, true, false))),
			"Stopped Builder-2: scaling is switched off, so Builder stays at its lowest of 1."},
		{"a busy extra copy is never stopped",
			off(input(later, sRole("builder", 1, 3, 2, true, true))), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := says(scale(tc.in)); got != tc.want {
				t.Fatalf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

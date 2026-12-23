package factory

import (
	"encoding/json"
	"strings"
	"testing"
)

// setAtOnce sets "Tasks started at once" as the page and the Lead do; the
// caller does not hold f.mu.
func setAtOnce(t *testing.T, f *Factory, v string) {
	t.Helper()
	if err := f.PatchConfig(ConfigPatch{TasksAtOnce: json.RawMessage(v)}); err != nil {
		t.Fatalf("%s: %v", v, err)
	}
}

func words(t *testing.T, f *Factory, id string) string {
	t.Helper()
	return item(t, f, id).Summary
}

// Empty, rig-roll counts the places from the Builder's highest as before; a
// number replaces the count, lower or higher; it is kept over a restart.
func TestTasksStartedAtOnceSetting(t *testing.T) {
	dir := project(t, buildReview, limitTeam...)
	f := heldOpen(t, dir)
	slots := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.slots()
	}
	if n := slots(); n != 4 || f.Config().TasksAtOnce != nil || f.Summary().TasksAtOnce != 0 {
		t.Fatalf("empty: %d places", n)
	}
	for v, want := range map[string]int{"2": 2, "7": 7} {
		setAtOnce(t, f, v)
		if n := slots(); n != want || f.Summary().TasksAtOnce != want {
			t.Fatalf("set to %s: %d places", v, n)
		}
	}
	setAtOnce(t, f, "3")
	setAtOnce(t, f, "null") // leaves it
	for _, bad := range []string{"0", "-1", "1.5", `"two"`, `"3"`, "true", "99999999999999999999"} {
		err := f.PatchConfig(ConfigPatch{Name: ptr("Other"), TasksAtOnce: json.RawMessage(bad)})
		if err == nil || err.Error() != "Tasks started at once is a whole number, 1 or more, or empty for rig-roll to decide." {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	if f.Name != "Test" || slots() != 3 {
		t.Fatalf("a refused change set something: %q, %d", f.Name, slots())
	}
	*f.Config().TasksAtOnce = 9 // a copy
	f.Close()
	f = heldOpen(t, dir)
	if n := slots(); n != 3 {
		t.Fatalf("after a restart: %d places", n)
	}
	for _, v := range []string{`""`, `"auto"`} {
		setAtOnce(t, f, "2")
		setAtOnce(t, f, v)
		if n := slots(); n != 4 || f.Config().TasksAtOnce != nil {
			t.Fatalf("cleared with %s: %d places", v, n)
		}
	}
}

// A limit under the tasks already started stops none; new ones wait, say
// the number, and begin once the count is under it.
func TestALimitBelowTheStartedTasksStopsNone(t *testing.T) {
	a, b, c := task71("T-1", "work"), task71("T-2", "work"), task71("T-3", "work")
	f := handMadeAs(t, limitTeam, a, b, c, task71("T-4", "start"), task71("T-5", "start"))
	f.mu.Lock()
	lineUp(f, []string{"T-1", "T-2"}, "T-3", "T-4", "T-5")
	f.mu.Unlock()
	setAtOnce(t, f, "2")
	if id := f.nextRunnable(); id != "T-3" {
		t.Fatalf("started %q, want T-3: it had started before", id)
	}
	if id := f.nextRunnable(); id != "" {
		t.Fatalf("started %q over the limit", id)
	}
	if got := active(f); strings.Join(got, " ") != "T-1 T-2 T-3" {
		t.Fatalf("active %v", got)
	}
	says := func(id, want string) {
		t.Helper()
		if s := words(t, f, id); s != want {
			t.Fatalf("%s says %q\nwant %q", id, s, want)
		}
	}
	says("T-4", `Queued: 3 tasks are ahead of it, and "Tasks started at once" is set to 2 in Settings. It starts when a place is free.`)
	says("T-5", `Queued: 4 tasks are ahead of it, and "Tasks started at once" is set to 2 in Settings. It starts when a place is free.`)
	// The Scaling list does not blame the Builder's highest.
	f.mu.Lock()
	r := f.role("builder")
	r.Highest = 1
	h, ok := f.highestHold(r)
	r.Highest = 4
	f.mu.Unlock()
	if ok {
		t.Fatalf("hold %+v", h)
	}
	done := func(it *Item) {
		f.mu.Lock()
		f.finish(it, EndMerged)
		f.dropActive(it.ID)
		f.items["T-4"].Summary = "Starting." // as drive leaves it
		f.mu.Unlock()
	}
	done(a)
	if id := f.nextRunnable(); id != "" {
		t.Fatalf("started %q with 2 started", id)
	}
	says("T-4", `Queued: 2 tasks are ahead of it, and "Tasks started at once" is set to 2 in Settings. It starts when a place is free.`)
	done(b)
	if id := f.nextRunnable(); id != "T-4" {
		t.Fatalf("started %q, want T-4", id)
	}
	if id := f.nextRunnable(); id != "" {
		t.Fatalf("started %q", id)
	}
	says("T-5", `Queued: 2 tasks are ahead of it, and "Tasks started at once" is set to 2 in Settings. It starts when a place is free.`)
	// Raised, then cleared: the words change at once.
	setAtOnce(t, f, "3")
	says("T-5", "Starting.")
	setAtOnce(t, f, "1")
	setAtOnce(t, f, `""`)
	says("T-5", "Starting.")
	if id := f.nextRunnable(); id != "T-5" {
		t.Fatalf("started %q, want T-5", id)
	}
}

// A task that waits for another reason keeps its words, limit or not.
func TestOtherWaitsKeepTheirWordsUnderALimit(t *testing.T) {
	f := handMadeAs(t, limitTeam,
		taskAt("T-1", "review", "work"), taskAt("T-2", "review", "work"), taskAt("T-3", "review", "work"),
		taskAt("T-4", "review", "work"), taskAt("T-5", "review", "work"), task71("T-6", "start"))
	f.mu.Lock()
	lineUp(f, []string{"T-1", "T-2", "T-3", "T-4", "T-5"}, "T-6")
	before := f.queuedText(f.items["T-6"])
	f.mu.Unlock()
	if before != "Queued: 5 tasks are at the Reviewer, and 2 is Reviewer's highest. It starts when fewer wait there." {
		t.Fatalf("words %q", before)
	}
	setAtOnce(t, f, "3")
	if id := f.nextRunnable(); id != "" {
		t.Fatalf("started %q past the Reviewer", id)
	}
	if s := words(t, f, "T-6"); s != before {
		t.Fatalf("words %q", s)
	}
}

// Without git tasks share one folder: one at a time, whatever the number.
func TestWithoutGitTheLimitStaysOne(t *testing.T) {
	f := heldOpen(t, plainProject(t, buildOnly, "builder:implement:2"))
	setAtOnce(t, f, "5")
	f.mu.Lock()
	n := f.slots()
	f.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d places", n)
	}
	newTask(f, "Make alpha")
	f.nextRunnable()
	if s := words(t, f, newTask(f, "Make beta")); s != "Queued: "+noGitWhy {
		t.Fatalf("words %q", s)
	}
}

// Raising the limit, and clearing it, start waiting tasks at once, with no
// restart and nothing else happening.
func TestRaisingTheLimitStartsWaitingTasks(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:3")
	slowBuild(t, 6000)
	f := open(t, dir)
	setAtOnce(t, f, "1")
	for _, s := range []string{"Make alpha", "Make beta", "Make gamma"} {
		f.Say("lead", s, "")
	}
	waitFor(t, "one builder at work", func() bool { return len(f.BusyWith()) == 1 })
	if a := active(f); len(a) != 1 {
		t.Fatalf("active %v", a)
	}
	if s := words(t, f, "T-2"); !strings.Contains(s, `"Tasks started at once" is set to 1 in Settings`) {
		t.Fatalf("T-2 says %q", s)
	}
	setAtOnce(t, f, "2")
	waitFor(t, "two tasks started", func() bool { return len(active(f)) == 2 })
	setAtOnce(t, f, `""`)
	waitFor(t, "three tasks started", func() bool { return len(active(f)) == 3 })
}

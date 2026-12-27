package factory

import (
	"os"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// clock sets the schedules' clock to a time in a zone.
func clock(t *testing.T, zone, at string) {
	t.Helper()
	z, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	when, err := time.ParseInLocation("2006-01-02 15:04", at, z)
	if err != nil {
		t.Fatal(err)
	}
	scheduleNow = func() time.Time { return when }
	t.Cleanup(func() { scheduleNow = time.Now })
}

func daily(t *testing.T, f *Factory) string {
	t.Helper()
	v, err := f.AddSchedule(ScheduleChange{Text: ptr("Find the top 3 offers"), Kind: ptr(EveryDay), At: ptr("08:00"), Zone: ptr("Europe/Berlin")})
	if err != nil {
		t.Fatal(err)
	}
	return v.ID
}

func tick(f *Factory) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tickSchedules()
}

// tasksOf are the ids of the schedule's tasks.
func tasksOf(f *Factory, id string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, it := range f.items {
		if it.Schedule == id {
			out = append(out, it.ID)
		}
	}
	return out
}

func finish(f *Factory, id, lane, ended string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.park(f.items[id], lane, ended)
	f.saveItem(f.items[id])
}

func theSchedule(t *testing.T, f *Factory, id string) ScheduleView {
	t.Helper()
	for _, v := range f.Schedules() {
		if v.ID == id {
			return v
		}
	}
	t.Fatalf("no schedule %s", id)
	return ScheduleView{}
}

// The kept zone counts, not the computer's, also when the clocks change.
func TestAScheduleRunsAtTheOwnersTime(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	clock(t, "Europe/Berlin", "2026-03-28 07:00")
	id := daily(t, f)
	for _, c := range []struct {
		at   string
		next string
	}{
		{"2026-03-28 08:00", "2026-03-29T06:00:00Z"}, // summer time from the 29th
		{"2026-03-29 08:00", "2026-03-30T06:00:00Z"},
		{"2026-10-24 08:00", "2026-10-25T07:00:00Z"}, // winter time again
	} {
		clock(t, "Europe/Berlin", c.at)
		tick(f)
		tick(f)
		s := theSchedule(t, f, id)
		if s.Next != c.next {
			t.Fatalf("at %s the next run is %s, want %s", c.at, s.Next, c.next)
		}
		finish(f, s.Last, LaneDone, EndMerged)
	}
	if n := len(tasksOf(f, id)); n != 3 {
		t.Fatalf("%d tasks, want 3", n)
	}
	it := item(t, f, theSchedule(t, f, id).Last)
	if it.Schedule != id || it.Blocks[0].Text != "Find the top 3 offers" || it.Due != "2026-03-30T06:00:00Z" {
		t.Fatalf("the task: %+v", it)
	}
}

// Times missed while rig-roll was off give one task; a restart at the set
// time gives neither two nor none.
func TestAMissedTimeRunsOnce(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	clock(t, "Europe/Berlin", "2026-05-01 07:00")
	id := daily(t, f)
	f.Close()
	before, _ := os.ReadFile(schedulePath(StateDir(dir)))

	clock(t, "Europe/Berlin", "2026-05-09 11:30")
	f = heldOpen(t, dir)
	if got := tasksOf(f, id); len(got) != 1 {
		t.Fatalf("after eight missed mornings: %v", got)
	}
	if next := theSchedule(t, f, id).Next; next != "2026-05-10T06:00:00Z" {
		t.Fatalf("next %s", next)
	}
	f.Close()
	// A stop between the task's file and the schedules' file.
	os.WriteFile(schedulePath(StateDir(dir)), before, 0o644)
	f = heldOpen(t, dir)
	tick(f)
	if got := tasksOf(f, id); len(got) != 1 || theSchedule(t, f, id).Last != got[0] {
		t.Fatalf("after a restart: %v", got)
	}
}

func TestNoSecondTaskWhileOneIsOpen(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	clock(t, "Europe/Berlin", "2026-05-01 07:00")
	id := daily(t, f)
	clock(t, "Europe/Berlin", "2026-05-01 08:00")
	tick(f)
	first := theSchedule(t, f, id).Last
	clock(t, "Europe/Berlin", "2026-05-02 08:00")
	tick(f)
	s := theSchedule(t, f, id)
	if len(tasksOf(f, id)) != 1 || s.Skipped != "2026-05-02T06:00:00Z" || !strings.Contains(s.Note, first+" is still open") {
		t.Fatalf("while %s is open: %+v", first, s)
	}
	if _, err := f.RunSchedule(id); err == nil || !strings.Contains(err.Error(), "still open") {
		t.Fatalf("run now: %v", err)
	}
	finish(f, first, LaneDone, EndMerged)
	if _, err := f.RunSchedule(id); err != nil {
		t.Fatal(err)
	}
	if s := theSchedule(t, f, id); len(tasksOf(f, id)) != 2 || s.Skipped != "" {
		t.Fatalf("run now after it ended: %+v", s)
	}
}

func setLimit(f *Factory, v float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Config.SpendLimit = &v
}

func TestAllTheTimeNeedsASpendLimit(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	always := ScheduleChange{Text: ptr("Look for offers"), Kind: ptr(AllTheTime), Pause: ptr(30)}
	setLimit(f, 0)
	if _, err := f.AddSchedule(always); err == nil || !strings.Contains(err.Error(), "daily spend limit") {
		t.Fatalf("with no limit: %v", err)
	}
	off := always
	off.Enabled = ptr(false)
	v, err := f.AddSchedule(off)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ChangeSchedule(v.ID, ScheduleChange{Enabled: ptr(true)}); err == nil {
		t.Fatal("switched on with no limit")
	}
	setLimit(f, 5)
	if _, err := f.ChangeSchedule(v.ID, ScheduleChange{Enabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	tick(f)
	tick(f)
	first := theSchedule(t, f, v.ID).Last
	if first == "" || len(tasksOf(f, v.ID)) != 1 {
		t.Fatalf("at switch on: %v", tasksOf(f, v.ID))
	}
	finish(f, first, LaneDone, EndNothingBuilt)
	ended := time.Now()
	later := func(d time.Duration) { scheduleNow = func() time.Time { return ended.Add(d) } }
	t.Cleanup(func() { scheduleNow = time.Now })
	later(29 * time.Minute)
	tick(f)
	if len(tasksOf(f, v.ID)) != 1 {
		t.Fatal("started before the pause ended")
	}
	later(31 * time.Minute)
	f.AddSpend(5)
	tick(f)
	if s := theSchedule(t, f, v.ID); len(tasksOf(f, v.ID)) != 1 || !strings.Contains(s.Note, "limit is reached") {
		t.Fatalf("at the limit: %+v", s)
	}
	setLimit(f, 0)
	tick(f)
	if s := theSchedule(t, f, v.ID); len(tasksOf(f, v.ID)) != 1 || !strings.Contains(s.Note, "no daily spend limit") {
		t.Fatalf("with the limit removed: %+v", s)
	}
	setLimit(f, 50)
	tick(f)
	if len(tasksOf(f, v.ID)) != 2 {
		t.Fatal("did not go on after the pause")
	}
}

// Three failed runs in a row switch a schedule off with a card. A stop by
// hand does not count, and a run that ends well starts the count again.
func TestThreeFailedRunsSwitchAScheduleOff(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "understand"`, Fail: "boom"})
	f := heldOpen(t, dir)
	run(f)
	id := daily(t, f)
	fail := func() string {
		t.Helper()
		task, err := f.RunSchedule(id)
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, task+" to fail", func() bool {
			it := item(t, f, task)
			return it.Failed && it.Lane == LaneStopped
		})
		tick(f)
		return task
	}
	fail()
	fail()
	// A good run in between: the count starts again.
	task, err := f.RunSchedule(id)
	if err != nil {
		t.Fatal(err)
	}
	finish(f, task, LaneDone, EndNothingBuilt)
	tick(f)
	fail()
	fail()
	if s := theSchedule(t, f, id); !s.Enabled || len(s.Failed) != 2 {
		t.Fatalf("after two failed: %+v", s)
	}
	last := fail()
	s := theSchedule(t, f, id)
	if s.Enabled || s.Next != "" || !strings.Contains(s.Note, "3 runs in a row failed") || s.Run.Task != last || s.Run.How != "failed" {
		t.Fatalf("after three: %+v", s)
	}
	var card Waiting
	for _, w := range f.Summary().Waiting {
		if w.Kind == "Schedule switched off" {
			card = w
		}
	}
	if card.Decision == "" || !strings.Contains(card.Question, "on again?") || !strings.Contains(pending(item(t, f, card.Item)).Why, "failed 3 times in a row") {
		t.Fatalf("no card: %+v", f.Summary().Waiting)
	}
	if err := f.Answer(card.Decision, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if s := theSchedule(t, f, id); !s.Enabled || len(s.Failed) != 0 {
		t.Fatalf("after Yes: %+v", s)
	}
}

func TestAScheduleRefusesWhatItCannotRead(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	for want, in := range map[string]ScheduleChange{
		"what the task is":   {Kind: ptr(EveryDay), At: ptr("08:00")},
		"not a time of day":  {Text: ptr("x"), Kind: ptr(EveryDay), At: ptr("25:00")},
		"cannot be read":     {Text: ptr("x"), Kind: ptr(CronTime), Cron: ptr("sometimes")},
		"how many hours":     {Text: ptr("x"), Kind: ptr(EveryHours)},
		"no time zone":       {Text: ptr("x"), Kind: ptr(EveryDay), At: ptr("08:00"), Zone: ptr("Mars/Olympus")},
		"runs daily, weekda": {Text: ptr("x")},
	} {
		if _, err := f.AddSchedule(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	// With no zone named it is the owner's browser's, on any computer.
	f.SeenZone("Asia/Tokyo")
	v, err := f.AddSchedule(ScheduleChange{Text: ptr("x"), Kind: ptr(Weekdays), At: ptr("08:00")})
	if err != nil || v.Zone != "Asia/Tokyo" {
		t.Fatalf("%v %+v", err, v)
	}
}

func TestAScheduledTaskIsEditedLikeTheOwnersOwn(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	clock(t, "Europe/Berlin", "2026-05-01 07:00")
	task, err := f.RunSchedule(daily(t, f))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.EditTaskByOwner(task, "", "Find the top 5 offers"); err != nil {
		t.Fatal(err)
	}
	if it := item(t, f, task); it.Blocks[0].Text != "Find the top 5 offers" || it.Run.Request != it.Blocks[0].Text {
		t.Fatalf("the page shows %q, the members get %q", it.Blocks[0].Text, it.Run.Request)
	}
}

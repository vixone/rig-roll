package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func queueOf(f *Factory) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(idsOf(f.line()), " ")
}

func movedLines(it *Item) []string {
	var out []string
	for _, b := range it.Blocks {
		if b.Who == "rig-roll" && strings.Contains(b.Text, "moved this") {
			out = append(out, b.Text)
		}
	}
	return out
}

// heldQueue opens a factory with one builder whose place T-1 holds, and
// T-2 to T-5 waiting in line. Nothing is driven: the engine finds no free
// place. T-6 is finished.
func heldQueue(t *testing.T) (*Factory, string) {
	t.Helper()
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := heldOpen(t, dir)
	f.mu.Lock()
	for _, id := range []string{"T-1", "T-2", "T-3", "T-4", "T-5", "T-6"} {
		it := &Item{ID: id, Kind: "conversation", Member: "lead", Title: "Task " + id, State: "open", Summary: "Queued. Another task is running.",
			Run: &Run{Step: "start", Visits: map[string]int{}}}
		if id == "T-6" {
			it.State, it.Run.Step = "done", "done"
		}
		f.items[id] = it
		f.saveItem(it)
	}
	lineUp(f, []string{"T-1"}, "T-2", "T-3", "T-4", "T-5")
	f.saveState()
	f.mu.Unlock()
	t.Cleanup(func() {
		f.mu.Lock()
		f.active = nil
		f.mu.Unlock()
	})
	return f, dir
}

func TestMoveTaskBeforeAfterFirstLast(t *testing.T) {
	f, _ := heldQueue(t)
	steps := []struct{ id, where, ref, want string }{
		{"T-5", "first", "", "T-5 T-2 T-3 T-4"},
		{"T-5", "last", "", "T-2 T-3 T-4 T-5"},
		{"T-4", "before", "T-2", "T-4 T-2 T-3 T-5"},
		{"T-4", "after", "T-3", "T-2 T-3 T-4 T-5"},
		{"T-2", "after", "T-5", "T-3 T-4 T-5 T-2"},
	}
	for _, s := range steps {
		out, err := f.MoveTask("lead", s.id, s.where, s.ref)
		if err != nil {
			t.Fatalf("%v: %v", s, err)
		}
		if got := queueOf(f); got != s.want {
			t.Fatalf("%v: queue %s", s, got)
		}
		if !strings.Contains(out, "In line, not started yet:") || !strings.Contains(out, `T-1 "Task T-1"`) {
			t.Fatalf("answer without the line:\n%s", out)
		}
	}
	// The answer lists the line in its new order.
	out, _ := f.MoveTask("lead", "T-2", "first", "")
	if !strings.Contains(out, "Running: T-1 \"Task T-1\" (starting)") || !strings.Contains(out, "1. T-2 \"Task T-2\" (waiting)\n2. T-3") {
		t.Fatalf("answer:\n%s", out)
	}
	if got := movedLines(item(t, f, "T-2")); len(got) != 2 || got[1] != "The Lead moved this to the front of the queue." {
		t.Fatalf("T-2 lines %q", got)
	}
	if got := movedLines(item(t, f, "T-4")); len(got) != 2 || got[0] != "The Lead moved this to just before T-2." || got[1] != "The Lead moved this to just after T-3." {
		t.Fatalf("T-4 lines %q", got)
	}
	if got := movedLines(item(t, f, "T-3")); len(got) != 0 {
		t.Fatalf("T-3 was not moved, lines %q", got)
	}
	// Moving a task where it already is changes nothing and adds no line.
	n := len(item(t, f, "T-2").Blocks)
	if out, err := f.MoveTask("lead", "T-2", "first", ""); err != nil || !strings.HasPrefix(out, "T-2 is already there.") {
		t.Fatalf("%q %v", out, err)
	}
	if len(item(t, f, "T-2").Blocks) != n {
		t.Fatal("a line was added for no move")
	}
	// The owner's move says You.
	if _, err := f.MoveTaskByOwner("T-5", "first", ""); err != nil {
		t.Fatal(err)
	}
	if got := movedLines(item(t, f, "T-5")); got[len(got)-1] != "You moved this to the front of the queue." {
		t.Fatalf("T-5 lines %q", got)
	}
	// The page sees each task's place in line.
	places := map[string]int{}
	for _, s := range f.Items() {
		places[s.ID] = s.Queue
	}
	if places["T-5"] != 1 || places["T-2"] != 2 || places["T-1"] != 0 || places["T-6"] != 0 {
		t.Fatalf("places %v", places)
	}
}

func TestMoveTaskRefusesAndChangesNothing(t *testing.T) {
	f, _ := heldQueue(t)
	before := queueOf(f)
	cases := []struct{ who, id, where, ref, want string }{
		{"builder", "T-3", "first", "", "Only the Lead can move tasks."},
		{"lead", "T-9", "first", "", "There is no task T-9."},
		{"lead", "T-1", "last", "", "T-1 is running now. Only waiting tasks can be moved."},
		{"lead", "T-6", "first", "", "T-6 is finished, so it cannot be moved."},
		{"lead", "T-3", "sideways", "", "Say first, last, before or after."},
		{"lead", "T-3", "before", "", "Say which task it goes before."},
		{"lead", "T-3", "before", "T-9", "There is no task T-9."},
		{"lead", "T-3", "after", "T-1", "Put it after a task that is waiting in line."},
		{"lead", "T-3", "before", "T-3", "A task cannot go before itself."},
		{"lead", "T-3", "after", "T-3", "A task cannot go after itself."},
	}
	for _, c := range cases {
		_, err := f.MoveTask(c.who, c.id, c.where, c.ref)
		if err == nil || err.Error() != c.want {
			t.Fatalf("%v: got %v", c, err)
		}
		if got := queueOf(f); got != before {
			t.Fatalf("%v changed the queue to %s", c, got)
		}
	}
	for _, id := range []string{"T-1", "T-2", "T-3", "T-4", "T-5"} {
		if got := movedLines(item(t, f, id)); len(got) != 0 {
			t.Fatalf("%s has lines %q", id, got)
		}
	}
	if !strings.Contains(f.QueueList(), "1. T-2") {
		t.Fatalf("list:\n%s", f.QueueList())
	}
}

func TestMovedOrderIsKeptAfterARestart(t *testing.T) {
	f, dir := held(t, buildOnly, "builder:implement")
	for _, s := range []string{"Alpha", "Beta", "Gamma", "Delta"} {
		newTask(f, s)
	}
	if _, err := f.MoveTask("lead", "T-3", "first", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.MoveTask("lead", "T-1", "after", "T-4"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	b, err := os.ReadFile(filepath.Join(dir, ".rig-roll", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	json.Unmarshal(b, &state)
	for _, k := range []string{"queue", "active", "running"} {
		if _, ok := state[k]; ok {
			t.Errorf("state.json has %q", k)
		}
	}
	g := heldOpen(t, dir)
	if got := queueOf(g); got != "T-3 T-2 T-4 T-1" {
		t.Fatalf("after a restart the queue is %s", got)
	}
	if got := movedLines(item(t, g, "T-3")); len(got) != 1 {
		t.Fatalf("T-3 lines %q", got)
	}
}

// A move writes the moved task alone, until no number is left between two
// neighbours: then every rank is written anew, and the order holds.
func TestAMoveWritesOneTaskAndNeverRunsOutOfRoom(t *testing.T) {
	f, _ := held(t, buildOnly, "builder:implement")
	for _, s := range []string{"Alpha", "Beta", "Gamma"} {
		newTask(f, s)
	}
	ranks := func() map[string]float64 {
		out := map[string]float64{}
		for _, id := range []string{"T-1", "T-2", "T-3"} {
			out[id] = item(t, f, id).Rank
		}
		return out
	}
	old := ranks()
	if _, err := f.MoveTask("lead", "T-3", "before", "T-2"); err != nil {
		t.Fatal(err)
	}
	if now := ranks(); now["T-1"] != old["T-1"] || now["T-2"] != old["T-2"] || now["T-3"] == old["T-3"] {
		t.Fatalf("ranks %v, were %v", now, old)
	}
	want := []string{"T-1", "T-3", "T-2"}
	for i := 0; i < 200; i++ {
		// The last one goes between the first two, each time in a gap half
		// as wide.
		if _, err := f.MoveTask("lead", want[2], "after", want[0]); err != nil {
			t.Fatal(err)
		}
		want[1], want[2] = want[2], want[1]
		if got := queueOf(f); got != strings.Join(want, " ") {
			t.Fatalf("move %d: line %s, want %v", i, got, want)
		}
	}
}

func TestMovingAWaitingTaskToTheFrontMakesItStartNext(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	build := heldBuild(t)
	f := open(t, dir)
	for _, s := range []string{"Make alpha", "Make beta", "Make gamma", "Make delta"} {
		f.Say("lead", s, "")
	}
	waitFor(t, "T-1 running", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	if got := queueOf(f); got != "T-2 T-3 T-4" {
		t.Fatalf("queue %s", got)
	}
	if _, err := f.MoveTask("lead", "T-4", "first", ""); err != nil {
		t.Fatal(err)
	}
	if s := item(t, f, "T-2").Summary; s == "Starting." {
		t.Fatalf("T-2 still says %q", s)
	}
	build.Next() // T-1's; the next one's build stays at the gate
	waitFor(t, "the next task to start", func() bool {
		a := active(f)
		return len(a) == 1 && a[0] != "T-1"
	})
	if a := active(f); a[0] != "T-4" {
		t.Fatalf("%s started, want T-4", a[0])
	}
	if got := movedLines(item(t, f, "T-4")); len(got) != 1 || got[0] != "The Lead moved this to the front of the queue." {
		t.Fatalf("T-4 lines %q", got)
	}
	if _, err := f.MoveTask("lead", "T-4", "last", ""); err == nil || err.Error() != "T-4 is running now. Only waiting tasks can be moved." {
		t.Fatalf("moving a running task: %v", err)
	}
}

func TestWithTwoBuildersTheOrderPicksWhatStarts(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:2")
	build := heldBuild(t)
	f := open(t, dir)
	for _, s := range []string{"Make alpha", "Make beta", "Make gamma", "Make delta", "Make epsilon"} {
		f.Say("lead", s, "")
	}
	waitFor(t, "both builders at work", func() bool { return len(f.BusyWith()) == 2 })
	if _, err := f.MoveTask("lead", "T-5", "first", ""); err != nil {
		t.Fatal(err)
	}
	build.Next() // one of the two ends
	var a []string
	waitFor(t, "a waiting task to start", func() bool {
		a = active(f)
		return inList(a, "T-3") || inList(a, "T-4") || inList(a, "T-5")
	})
	if !inList(a, "T-5") || inList(a, "T-4") {
		t.Fatalf("active %v, want T-5 first", a)
	}
}

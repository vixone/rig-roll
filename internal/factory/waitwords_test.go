package factory

import (
	"strings"
	"testing"
)

// The owner's Dec 21 case: four Builders busy and one new task waiting.
// The seat that holds new tasks back is the seat work waits for, so the
// text is one plain sentence (T-93).
func TestOneNewTaskWaitsForAFreeBuilder(t *testing.T) {
	a, b, c, d := task71("T-1", "work"), task71("T-2", "work"), task71("T-3", "work"), task71("T-4", "work")
	e := task71("T-5", "start")
	f := handMadeAs(t, []string{"builder:implement:4:4", "reviewer:review"}, a, b, c, d, e)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Active = []string{"T-1", "T-2", "T-3", "T-4"}
	f.st.Queue = []string{"T-5"}
	f.st.Pins = nil
	r := f.role("builder")
	if len(r.copies) != 4 {
		t.Fatalf("%d builders", len(r.copies))
	}
	for i, m := range r.copies {
		f.busy[m.Copy] = f.st.Active[i]
	}
	h, ok := f.highestHold(r)
	if !ok {
		t.Fatal("no hold")
	}
	want := "1 new task waits for a free Builder: all 4 are busy, and 4 is Builder's highest."
	if h.Wait != want {
		t.Fatalf("hold %q\nwant %q", h.Wait, want)
	}
}

// Work waits for the Lead: a second sentence says so, the Lead runs as one.
func TestTasksWaitForTheLead(t *testing.T) {
	a, b := task71("T-1", "work"), task71("T-2", "work")
	c := task71("T-3", "start")
	f := handMade(t, a, b, c)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Active = []string{"T-1", "T-2"}
	f.st.Queue = []string{"T-3"}
	f.st.Pins = nil
	saved := f.st.LeadQueue
	defer func() { f.st.LeadQueue = saved }()
	f.st.LeadQueue = []*LeadTurn{
		{ID: "L-1", Task: "T-9", Kind: "card", Running: true},
		{ID: "L-2", Task: "T-1", Kind: "card"},
		{ID: "L-3", Task: "T-2", Kind: "member"},
		{ID: "L-4", Task: "T-2", Kind: "card"},
	}
	r := f.role("builder")
	r.Highest = 1
	defer func() { r.Highest = 2 }()
	h, ok := f.highestHold(r)
	if !ok {
		t.Fatal("no hold")
	}
	want := "1 new task waits in line: 2 tasks have not got past the Builder yet, and 1 is Builder's highest. 2 tasks wait for the Lead, who runs as one."
	if h.Wait != want {
		t.Fatalf("hold %q\nwant %q", h.Wait, want)
	}
}

// New tasks and started ones are counted apart: two new tasks, and the
// stages of two started tasks as "tasks".
func TestNewTasksAndStartedTasksAreCountedApart(t *testing.T) {
	a, b := task71("T-1", "work"), task71("T-2", "work")
	c, d := task71("T-3", "start"), task71("T-4", "start")
	f := handMade(t, a, b, c, d)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Active = []string{"T-1", "T-2"}
	f.st.Queue = []string{"T-3", "T-4"}
	f.st.Pins = nil
	f.lines["reviewer"] = []string{"T-1", "T-2"}
	r := f.role("builder")
	r.Highest = 1
	defer func() { r.Highest = 2 }()
	for _, m := range f.role("reviewer").copies {
		f.busy[m.Copy] = "T-9"
	}
	got := f.openLimitText()
	want := "2 new tasks wait in line: 2 tasks have not got past the Builder yet, and 1 is Builder's highest. 2 tasks wait for the Reviewer: 1 is Reviewer's highest."
	if got != want {
		t.Fatalf("text %q\nwant %q", got, want)
	}
}

// "narrow point" is never in a text the owner or the Lead reads.
func TestNoNarrowPointInTheWords(t *testing.T) {
	a := task71("T-1", "work")
	c := task71("T-3", "start")
	f := handMade(t, a, c)
	f.mu.Lock()
	f.st.Active = []string{"T-1"}
	f.st.Queue = []string{"T-3"}
	f.lines["reviewer"] = []string{"T-1"}
	r := f.role("builder")
	r.Highest = 1
	text := f.openLimitText()
	r.Highest = 2
	f.mu.Unlock()
	if strings.Contains(strings.ToLower(text), "narrow") {
		t.Fatalf("text %q", text)
	}
}

// Builder's highest is full: the words name the Builder (T-111).
func TestTheBuilderFullHoldsTheLine(t *testing.T) {
	f := handMadeAs(t, []string{"builder:implement:2:2", "reviewer:review:1:2"},
		taskAt("T-1", "build", "work"), taskAt("T-2", "build", "work"), taskAt("T-3", "review", "merge"),
		task71("T-4", "start"), task71("T-5", "start"))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Active = []string{"T-1", "T-2", "T-3"}
	f.st.Queue = []string{"T-4", "T-5"}
	f.st.Pins = nil
	f.busy[f.role("builder").copies[0].Copy] = "T-1"
	h, ok := f.highestHold(f.role("builder"))
	if !ok {
		t.Fatal("no hold")
	}
	if want := "2 new tasks wait in line: 2 tasks have not got past the Builder yet, and 2 is Builder's highest."; h.Wait != want {
		t.Fatalf("hold %q\nwant %q", h.Wait, want)
	}
	if want := "Held Builder-3: 2 is Builder's highest, so new tasks wait in line."; h.Log != want {
		t.Fatalf("log %q\nwant %q", h.Log, want)
	}
}

// Five tasks at the Reviewer hold the line though a Builder is idle: the
// words name the Reviewer, not the Builder.
func TestTheReviewerFullHoldsTheLine(t *testing.T) {
	f := handMadeAs(t, []string{"builder:implement:2:2", "reviewer:review:1:2"},
		taskAt("T-1", "build", "work"), taskAt("T-2", "review", "work"), taskAt("T-3", "review", "work"),
		taskAt("T-4", "review", "work"), taskAt("T-5", "review", "work"), taskAt("T-6", "review", "work"),
		task71("T-7", "start"), task71("T-8", "start"))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Active = []string{"T-1", "T-2", "T-3", "T-4", "T-5", "T-6"}
	f.st.Queue = []string{"T-7", "T-8"}
	f.st.Pins = nil
	f.busy[f.role("builder").copies[0].Copy] = "T-1"
	h, ok := f.highestHold(f.role("builder"))
	if !ok {
		t.Fatal("no hold")
	}
	if want := "2 new tasks wait in line: 5 tasks are at the Reviewer, and 2 is Reviewer's highest."; h.Wait != want {
		t.Fatalf("hold %q\nwant %q", h.Wait, want)
	}
	if want := "Held Builder-3: 5 tasks are at the Reviewer, so new tasks wait in line."; h.Log != want {
		t.Fatalf("log %q\nwant %q", h.Log, want)
	}
	// Below its highest the Builder is not "at its highest", but the
	// Reviewer still holds the line, and the words say so.
	r := f.role("builder")
	r.Highest = 4
	defer func() { r.Highest = 2 }()
	h, ok = f.highestHold(r)
	if !ok || !strings.Contains(h.Wait, "5 tasks are at the Reviewer") || h.Log != "New tasks wait in line: 5 tasks are at the Reviewer, and 2 is Reviewer's highest." {
		t.Fatalf("hold %v %+v", ok, h)
	}
}

// A Builder is idle and no later seat is over its number: nothing holds
// new tasks back, so there is no hold text.
func TestNoHoldWhileABuilderIsIdle(t *testing.T) {
	f := handMadeAs(t, []string{"builder:implement:2:2", "reviewer:review:1:2"},
		taskAt("T-1", "build", "work"), taskAt("T-2", "review", "work"), taskAt("T-3", "review", "work"),
		taskAt("T-4", "review", "work"), taskAt("T-5", "review", "merge"), task71("T-6", "start"))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Active = []string{"T-1", "T-2", "T-3", "T-4", "T-5"}
	f.st.Queue = []string{"T-6"}
	f.st.Pins = nil
	f.busy[f.role("builder").copies[0].Copy] = "T-1"
	if h, ok := f.highestHold(f.role("builder")); ok {
		t.Fatalf("hold %+v", h)
	}
	if s := f.openLimitText(); s != "" {
		t.Fatalf("text %q", s)
	}
	f.st.Queue = nil // a new task's words are made before it joins the line
	if s := f.queuedText(); s != "" {
		t.Fatalf("queued %q", s)
	}
}

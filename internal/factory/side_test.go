package factory

import (
	"path/filepath"
	"regexp"
	"testing"

	"rigroll/internal/pirun/pitest"
)

const buildOnly = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: end
`

const buildReview = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: review
    review:
      worker: reviewer
      prompt: Review it.
      to: end
`

func active(f *Factory) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.st.Active...)
}

func slowBuild(t *testing.T, ms int, more ...pitest.Rule) {
	pitest.Use(t, append(more, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: ms, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})...)
}

// otherMerge waits until one of two tasks has its merge card and the other
// waits for it, and returns them in that order.
func otherMerge(t *testing.T, f *Factory, a, b string) (string, string) {
	t.Helper()
	first, second := "", ""
	waitFor(t, "one merge card and one task waiting for it", func() bool {
		for _, p := range [][2]string{{a, b}, {b, a}} {
			d := pending(item(t, f, p[0]))
			if d != nil && d.Kind == "merge" && item(t, f, p[1]).Summary == "Waiting for the merge of "+p[0]+" first." {
				first, second = p[0], p[1]
				return true
			}
		}
		return false
	})
	return first, second
}

func TestTwoBuildersBuildTwoTasksAtOnce(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement", "builder2:implement")
	slowBuild(t, 1500)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waitFor(t, "both builders at work", func() bool {
		b := f.BusyWith()
		return len(b) == 2 && b["builder"] != "" && b["builder2"] != "" && b["builder"] != b["builder2"]
	})
	busy := f.BusyWith()
	if a := active(f); len(a) != 2 {
		t.Fatalf("active %v", a)
	}
	if s := f.Summary(); s.Pill != "Working · 2 tasks" {
		t.Fatalf("pill %q", s.Pill)
	}
	first, second := otherMerge(t, f, "T-1", "T-2")
	// Each builder worked its task in the task's own folder.
	for who, task := range busy {
		folder := real(t, filepath.Join(dir, ".rig-roll", "tasks", task))
		if got := cwdOf(t, dir, "test-"+who+"-"+task); got != folder {
			t.Fatalf("%s ran %s in %s, want %s", who, task, got, folder)
		}
	}
	// The second merge card comes once the first is answered.
	f.Answer(pending(item(t, f, first)).ID, "yes", "")
	waitFor(t, "first merged", func() bool { return item(t, f, first).State == "done" })
	mergeCard(t, f, second)
}

func TestOneBuilderTakesTasksOneAfterAnother(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	slowBuild(t, 1000)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder"] == "T-1" })
	f.Say("lead", "Make beta", "")
	if s := item(t, f, "T-2").Summary; s != "Queued. Another task is running." {
		t.Fatalf("T-2 summary %q", s)
	}
	if a := active(f); len(a) != 1 || a[0] != "T-1" {
		t.Fatalf("active %v", a)
	}
	mergeCard(t, f, "T-1")
	// T-1 waits for the owner; T-2 has the place now.
	waitFor(t, "the builder on T-2", func() bool { return f.BusyWith()["builder"] == "T-2" })
	if s := item(t, f, "T-1"); pending(s) == nil {
		t.Fatal("T-1's card went")
	}
}

var waitsForReviewer = regexp.MustCompile(`^Waiting for Reviewer \(busy with (T-[12])\)\.$`)

func reviewWait(t *testing.T, f *Factory) (waiting, busy string) {
	t.Helper()
	waitFor(t, "a task waiting for the Reviewer", func() bool {
		for _, id := range []string{"T-1", "T-2"} {
			if m := waitsForReviewer.FindStringSubmatch(item(t, f, id).Summary); m != nil && m[1] != id {
				waiting, busy = id, m[1]
				return true
			}
		}
		return false
	})
	return
}

func TestATaskWaitsForABusyReviewerAndSaysSo(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "builder2:implement", "reviewer:review")
	slowBuild(t, 300, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right.", DelayMs: 1500})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waiting, busy := reviewWait(t, f)
	if f.BusyWith()["reviewer"] != busy {
		t.Fatalf("the reviewer is on %q, want %s", f.BusyWith()["reviewer"], busy)
	}
	// When the Reviewer is free, the waiting task gets it.
	waitFor(t, "the reviewer on "+waiting, func() bool { return f.BusyWith()["reviewer"] == waiting })
	otherMerge(t, f, "T-1", "T-2")
}

func TestClosingAWaitingTaskLetsGoOfItsPlace(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "builder2:implement", "reviewer:review")
	slowBuild(t, 300, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right.", DelayMs: 1500})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waiting, busy := reviewWait(t, f)
	if err := f.SetItemState(waiting, "done"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, waiting+" out of line", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.lines) == 0 && !f.isActive(waiting)
	})
	mergeCard(t, f, busy)
	for who, task := range f.BusyWith() {
		t.Fatalf("%s is still held by %s", who, task)
	}
	if s := item(t, f, waiting).Summary; s != "Closed by you." {
		t.Fatalf("summary %q", s)
	}
}

func TestAnOldRunningTaskGoesBackToTheFront(t *testing.T) {
	f := &Factory{wake: make(chan struct{}, 1), items: map[string]*Item{}}
	for _, id := range []string{"T-1", "T-2", "T-3"} {
		f.items[id] = &Item{ID: id, Kind: "conversation", State: "open", Run: &Run{Step: "work", Visits: map[string]int{}}}
	}
	f.st = State{Running: "T-2", Active: []string{"T-3"}, Queue: []string{"T-1"}}
	f.resumeRuns()
	if f.st.Running != "" || len(f.st.Active) != 0 {
		t.Fatalf("running %q active %v", f.st.Running, f.st.Active)
	}
	if got := f.st.Queue; len(got) != 3 || got[0] != "T-2" || got[1] != "T-3" || got[2] != "T-1" {
		t.Fatalf("queue %v", got)
	}
}

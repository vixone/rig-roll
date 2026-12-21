package factory

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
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

// A role at lowest 2 runs two copies; two tasks use one each, each in its
// own folder.
func TestTwoBuildersBuildTwoTasksAtOnce(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:2")
	slowBuild(t, 1500)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waitFor(t, "both builders at work", func() bool {
		b := f.BusyWith()
		return len(b) == 2 && b["builder-1"] != "" && b["builder-2"] != "" && b["builder-1"] != b["builder-2"]
	})
	busy := f.BusyWith()
	if a := active(f); len(a) != 2 {
		t.Fatalf("active %v", a)
	}
	if s := f.Summary(); s.Pill != "2 working: T-1 build, T-2 build" {
		t.Fatalf("pill %q", s.Pill)
	}
	first, second := otherMerge(t, f, "T-1", "T-2")
	// Each copy worked its task in the task's own folder, in the role's
	// session for that task.
	for who, task := range busy {
		folder := real(t, filepath.Join(dir, ".rig-roll", "tasks", task))
		if got := cwdOf(t, dir, "test-builder-"+task); got != folder {
			t.Fatalf("%s ran %s in %s, want %s", who, task, got, folder)
		}
	}
	for _, task := range []string{"T-1", "T-2"} {
		log := item(t, f, task).Run.Log
		if len(log) != 1 || log[0].Member != "builder" || log[0].Copy != "builder-"+map[string]string{busy["builder-1"]: "1", busy["builder-2"]: "2"}[task] {
			t.Fatalf("%s's stage log %+v (busy %v)", task, log, busy)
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
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.Say("lead", "Make beta", "")
	if s := item(t, f, "T-2").Summary; s != "Queued: 1 task is ahead of it, and 1 is Builder's highest. It starts when a place is free." {
		t.Fatalf("T-2 summary %q", s)
	}
	if a := active(f); len(a) != 1 || a[0] != "T-1" {
		t.Fatalf("active %v", a)
	}
	mergeCard(t, f, "T-1")
	// T-1 waits for the owner; T-2 has the place now.
	waitFor(t, "the builder on T-2", func() bool { return f.BusyWith()["builder-1"] == "T-2" })
	if s := item(t, f, "T-1"); pending(s) == nil {
		t.Fatal("T-1's card went")
	}
}

var waitsForReviewer = regexp.MustCompile(`^Waiting for Reviewer: its only copy is busy \((T-[12])\), and 1 is Reviewer's highest\. It goes on when one is free\.$`)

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
	dir := project(t, buildReview, "builder:implement:2", "reviewer:review")
	slowBuild(t, 300, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right.", DelayMs: 1500})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waiting, busy := reviewWait(t, f)
	if f.BusyWith()["reviewer-1"] != busy {
		t.Fatalf("the reviewer is on %q, want %s", f.BusyWith()["reviewer-1"], busy)
	}
	// When the Reviewer is free, the waiting task gets it.
	waitFor(t, "the reviewer on "+waiting, func() bool { return f.BusyWith()["reviewer-1"] == waiting })
	otherMerge(t, f, "T-1", "T-2")
	// The stage log says how long the review waited for the Reviewer.
	log := item(t, f, waiting).Run.Log
	if len(log) != 2 || log[1].Stage != "review" || log[1].Waited < 1 || log[0].Waited != 0 {
		t.Fatalf("%s's stage log %+v", waiting, log)
	}
}

func TestClosingAWaitingTaskLetsGoOfItsPlace(t *testing.T) {
	dir := project(t, buildReview, "builder:implement:2", "reviewer:review")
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
	if s := item(t, f, waiting).Summary; s != "Stopped by you." {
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

// plainProject is a project that is not a git repository: every task works
// in the project folder itself.
func plainProject(t *testing.T, blueprint string, workers ...string) string {
	t.Helper()
	dir := project(t, blueprint, workers...)
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestWithoutGitTasksRunOneAfterAnother(t *testing.T) {
	dir := plainProject(t, buildOnly, "builder:implement:2")
	slowBuild(t, 1000)
	f := open(t, dir)
	if f.Git() {
		t.Fatal("the project is a git repository")
	}
	f.Say("lead", "Make alpha", "")
	waitFor(t, "a builder on T-1", func() bool { b := f.BusyWith(); return b["builder-1"] == "T-1" || b["builder-2"] == "T-1" })
	f.Say("lead", "Make beta", "")
	if s := item(t, f, "T-2").Summary; s != "Queued: this folder has no git, so tasks cannot run side by side." {
		t.Fatalf("T-2 summary %q", s)
	}
	if a := active(f); len(a) != 1 {
		t.Fatalf("active %v", a)
	}
	waitFor(t, "T-1 done", func() bool { return item(t, f, "T-1").State == "done" })
	waitFor(t, "T-2 done", func() bool { return item(t, f, "T-2").State == "done" })
}

// A task from before worktrees per task works in the shared worktree: it
// runs alone.
func TestATaskInTheSharedWorktreeRunsAlone(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:2")
	pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	old := &Item{ID: "T-1", Kind: "conversation", State: "open", Run: &Run{Step: "work", Stage: "build", Visits: map[string]int{}}}
	fresh := &Item{ID: "T-2", Kind: "conversation", State: "open", Run: &Run{Step: "start", Visits: map[string]int{}}}
	newer := &Item{ID: "T-3", Kind: "conversation", State: "open", Work: taskWork("T-3"), Run: &Run{Step: "work", Stage: "build", Visits: map[string]int{}}}
	f.items["T-1"], f.items["T-2"], f.items["T-3"] = old, fresh, newer
	f.st.Active = []string{"T-1"}
	f.st.Queue = []string{"T-2", "T-3"}
	got := f.nextRunnable
	f.mu.Unlock()
	if id := got(); id != "" {
		t.Fatalf("%s started beside a task in the shared worktree", id)
	}
	f.mu.Lock()
	f.st.Active = []string{"T-3"}
	f.st.Queue = []string{"T-1", "T-2"}
	f.mu.Unlock()
	if id := got(); id != "T-2" {
		t.Fatalf("started %q, want T-2: the shared-worktree task waits until it is alone", id)
	}
	f.mu.Lock()
	f.st.Active, f.st.Queue = nil, nil
	delete(f.items, "T-1")
	delete(f.items, "T-2")
	delete(f.items, "T-3")
	f.mu.Unlock()
}

// A merge card left open by an earlier run keeps its turn: after a restart
// another finished task still waits for it.
func TestAnOpenMergeCardKeepsItsTurnAfterARestart(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	defer f.mu.Unlock()
	card := &Item{ID: "T-5", Kind: "conversation", State: "waiting", Work: taskWork("T-5"),
		Run:       &Run{Step: "merge", Paused: "decision", Visits: map[string]int{}},
		Decisions: []*Decision{{ID: "D-1", Kind: "merge", Question: "Merge?"}}}
	next := &Item{ID: "T-2", Kind: "conversation", State: "open", Work: taskWork("T-2"), Run: &Run{Step: "merge", Visits: map[string]int{}}}
	f.items["T-5"], f.items["T-2"] = card, next
	f.merges = nil // as after a restart: the line is not saved
	if got := f.mergeAhead(next); got != "T-5" {
		t.Fatalf("T-2 waits for %q, want T-5", got)
	}
	if got := f.mergeAhead(card); got != "" {
		t.Fatalf("T-5 waits for %q", got)
	}
	// Once T-5's card is answered and it is done, T-2 has its turn.
	card.Decisions[0].Answer, card.State, card.Run.Step = "no", "done", "done"
	if got := f.mergeAhead(next); got != "" {
		t.Fatalf("T-2 still waits for %q", got)
	}
	delete(f.items, "T-5")
	delete(f.items, "T-2")
}

// A task that stops on a card goes back in line by its number, so a task
// opened while it was stopping does not take its turn.
func TestAStoppedTaskKeepsItsPlaceInLine(t *testing.T) {
	f := &Factory{items: map[string]*Item{}}
	f.st.Queue = []string{"T-2", "T-4"}
	f.requeue("T-3")
	f.requeue("T-1")
	f.requeue("T-2") // already in line: stays where it is
	if got := strings.Join(f.st.Queue, " "); got != "T-1 T-2 T-3 T-4" {
		t.Fatalf("queue %s", got)
	}
}

// A try that failed is given again to the copy the task already has.
func TestATryAgainStaysWithTheTasksBuilder(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:2")
	log := pitest.Use(t,
		pitest.Rule{Match: "# T-2: Make beta\n\nStage \"build\"", Reply: "", Once: true},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 800, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.Say("lead", "Make beta", "")
	otherMerge(t, f, "T-1", "T-2")
	if n := prompts(t, log, `# T-2: Make beta\n\nStage \"build\"`); n != 2 {
		t.Fatalf("T-2's brief was sent %d times, want 2", n)
	}
	if w := workItems(f, "T-2", "builder"); len(w) != 1 || w[0].State != "done" {
		t.Fatalf("Builder's work on T-2: %+v", w)
	}
	if log := item(t, f, "T-2").Run.Log; len(log) != 1 || log[0].Copy != "builder-2" {
		t.Fatalf("T-2's stage ran on %+v, want builder-2 for both tries", log)
	}
}

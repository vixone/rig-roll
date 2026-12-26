package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// These drive the real scaling loop (scaleLoop with scalePass = Scale) and
// the fake Pi: tasks in line make copies start, each task in its own
// worktree, and idle copies stop again. Every reason for not scaling is in
// the task's line and the Scaling list.

// hasLinePrefix says whether a Scaling line starts with prefix.
func hasLinePrefix(f *Factory, prefix string) bool {
	for _, l := range sizeLog(f) {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}

// mergeAll answers yes on every merge card until the tasks are done.
func mergeAll(t *testing.T, f *Factory, ids ...string) {
	t.Helper()
	waitFor(t, "every task merged", func() bool {
		done := 0
		for _, id := range ids {
			it := item(t, f, id)
			if it.State == "done" && it.Result != nil {
				done++
				continue
			}
			if d := pending(it); d != nil && d.Kind == "merge" {
				f.Answer(d.ID, "yes", "")
			}
		}
		return done == len(ids)
	})
}

func busyCount(f *Factory, role string) int {
	n := 0
	for c, task := range f.BusyWith() {
		if strings.HasPrefix(c, role+"-") && task != "" {
			n++
		}
	}
	return n
}

// Builder 1..3 and four tasks: three run side by side, each on its own
// copy in its own worktree; the fourth says why it waits. Once the line
// drains, Builder goes back to one copy (whichever sat idle longest goes
// first, so the one left may be any of them).
func TestFourTasksRunThreeAtOnceAndTheCopiesStopAfter(t *testing.T) {
	scalePass = Scale
	dir := project(t, buildOnly, "builder:implement:1:3")
	build := heldBuild(t)
	f := open(t, dir)
	quickIdle(t, f)
	for _, s := range []string{"Make alpha", "Make beta", "Make gamma", "Make delta"} {
		f.Say("lead", s, "")
	}
	waitFor(t, "three builders at work", func() bool { return busyCount(f, "builder") == 3 })
	busy := f.BusyWith()
	tasks, works := map[string]bool{}, map[string]bool{}
	for _, c := range []string{"builder-1", "builder-2", "builder-3"} {
		id := busy[c]
		if id == "" || tasks[id] {
			t.Fatalf("copies on %v", busy)
		}
		tasks[id] = true
		w := item(t, f, id).Work
		if w == "" || works[w] {
			t.Fatalf("%s works in %q (%v)", id, w, works)
		}
		works[w] = true
	}
	if tasks["T-4"] {
		t.Fatal("T-4 runs before the others")
	}
	want := "Queued: 3 tasks are ahead of it, and 3 is Builder's highest. It starts when a place is free."
	if s := item(t, f, "T-4").Summary; s != want {
		t.Fatalf("T-4 summary %q", s)
	}
	if !hasLinePrefix(f, "Started Builder-2: ") || !hasLinePrefix(f, "Started Builder-3: ") {
		t.Fatalf("the Scaling list: %v", sizeLog(f))
	}
	waitLine(t, f, "Held Builder-4: 3 is Builder's highest, so new tasks wait in line.")
	if line := f.QueueList(); !strings.HasSuffix(line, "Team: Builder ×3 (1 to 3). Scaling is on. Held: Builder (at its highest).") {
		t.Fatalf("task_list %q", line)
	}
	build.Open()
	mergeAll(t, f, "T-1", "T-2", "T-3", "T-4")
	waitFor(t, "one builder after the idle wait", func() bool { return strings.Count(copiesOf(f, "builder"), "builder-") == 1 })
	waitLine(t, f, "Builder is no longer held.")
}

// A role other than Builder scales the same way once its highest is
// raised: two reviews waiting bring up a second Reviewer.
func TestTwoReviewsBringUpASecondReviewer(t *testing.T) {
	scalePass = Scale
	dir := project(t, buildReview, "builder:implement:2", "reviewer:review:1:2")
	review := pitest.NewGate(t)
	slowBuild(t, 200, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right.", Until: review.File})
	f := open(t, dir)
	quickIdle(t, f)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waitFor(t, "two reviewers at work", func() bool { return busyCount(f, "reviewer") == 2 })
	waitLine(t, f, "Started Reviewer-2: 1 stage waiting for Reviewer.")
	review.Open()
	mergeAll(t, f, "T-1", "T-2")
	waitFor(t, "one reviewer after the idle wait", func() bool { return strings.Count(copiesOf(f, "reviewer"), "reviewer-") == 1 })
}

// At its highest a role says so, in the task's line and the Scaling
// list; the task goes on when the copy is free.
func TestAtItsHighestAWaitingStageSaysSo(t *testing.T) {
	scalePass = Scale
	dir := project(t, buildReview, "builder:implement:2", "reviewer:review")
	review := pitest.NewGate(t)
	slowBuild(t, 200, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right.", Until: review.File})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waiting, busy := reviewWait(t, f)
	want := "Waiting for Reviewer: its only copy is busy (" + busy + "), and 1 is Reviewer's highest. It goes on when one is free."
	if s := item(t, f, waiting).Summary; s != want {
		t.Fatalf("summary %q", s)
	}
	waitLine(t, f, "Held Reviewer-2: 1 is Reviewer's highest.")
	if v := f.Scale(); len(v.Holds) != 1 || v.Holds[0].Kind != "highest" || v.Holds[0].Wait != want {
		t.Fatalf("holds %+v", v.Holds)
	}
	if s := f.Summary().Scaling; s.State == "held" {
		t.Fatalf("the sign says held: %+v", s)
	}
	review.Next()
	waitFor(t, "the reviewer on "+waiting, func() bool { return f.BusyWith()["reviewer-1"] == waiting })
	waitLine(t, f, "Reviewer is no longer held.")
	review.Open()
	otherMerge(t, f, "T-1", "T-2")
}

// Builder 1..1: the second task waits in line and says it is Builder's
// highest; it starts when the first one ends.
func TestAtBuildersHighestTheSecondTaskWaitsAndSaysWhy(t *testing.T) {
	scalePass = Scale
	dir := project(t, buildOnly, "builder:implement:1:1")
	build := heldBuild(t)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.Say("lead", "Make beta", "")
	want := "Queued: 1 task is ahead of it, and 1 is Builder's highest. It starts when a place is free."
	if s := item(t, f, "T-2").Summary; s != want {
		t.Fatalf("T-2 summary %q", s)
	}
	waitLine(t, f, "Held Builder-2: 1 is Builder's highest, so new tasks wait in line.")
	build.Next() // T-1's; T-2's build stays at the gate
	cardShown(t, f, "T-1", "merge")
	waitFor(t, "the builder on T-2", func() bool { return f.BusyWith()["builder-1"] == "T-2" })
}

// The owner's pin past the highest gives as many places and copies.
func TestAPinPastTheHighestRunsTwo(t *testing.T) {
	scalePass = Scale
	dir := project(t, buildOnly, "builder:implement:1:1")
	build := heldBuild(t)
	f := open(t, dir)
	if _, err := f.SetPin("builder", ptr(2), "owner", "", true); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waitFor(t, "two builders at work", func() bool { return busyCount(f, "builder") == 2 })
	f.Say("lead", "Make gamma", "")
	want := "Queued: 2 tasks are ahead of it, and Builder is fixed at 2 by you. It starts when a place is free."
	if s := item(t, f, "T-3").Summary; s != want {
		t.Fatalf("T-3 summary %q", s)
	}
	build.Open()
	mergeAll(t, f, "T-1", "T-2", "T-3")
}

// Scaling switched off: no second copy starts, and the waiting stage says
// so.
func TestScalingOffStartsNoSecondCopy(t *testing.T) {
	scalePass = Scale
	dir := project(t, buildReview, "builder:implement:2", "reviewer:review:1:2")
	review := pitest.NewGate(t)
	slowBuild(t, 200, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right.", Until: review.File})
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{Scaling: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	var waiting string
	waitFor(t, "a task waiting for the Reviewer", func() bool {
		for _, id := range []string{"T-1", "T-2"} {
			if strings.HasSuffix(item(t, f, id).Summary, "and scaling is switched off in Settings, Scaling. It goes on when one is free.") {
				waiting = id
				return true
			}
		}
		return false
	})
	if got := copiesOf(f, "reviewer"); got != "reviewer-1" {
		t.Fatalf("reviewer runs %q", got)
	}
	review.Next()
	waitFor(t, "the reviewer on "+waiting, func() bool { return f.BusyWith()["reviewer-1"] == waiting })
	if hasLinePrefix(f, "Started Reviewer-2") {
		t.Fatalf("a copy started with scaling off: %v", sizeLog(f))
	}
	review.Open()
	otherMerge(t, f, "T-1", "T-2")
}

// Without git the Scaling list says once why tasks run one at a time.
func TestWithoutGitTheTeamSizeListSaysWhy(t *testing.T) {
	scalePass = Scale
	dir := plainProject(t, buildOnly, "builder:implement:1:3")
	pitest.Use(t)
	f := open(t, dir)
	v := f.Scale()
	if len(v.Notes) != 1 || v.Notes[0] != noGitNote {
		t.Fatalf("notes %q", v.Notes)
	}
}

// A Builder2 seat beside Builder copies is a member of its own: tasks run
// on Builder copies, and nothing breaks.
func TestABuilder2SeatBesideBuilderCopies(t *testing.T) {
	scalePass = Scale
	dir := project(t, buildOnly, "builder:implement:1:2", "builder2:implement")
	build := heldBuild(t)
	f := open(t, dir)
	quickIdle(t, f)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waitFor(t, "two builders at work", func() bool { return busyCount(f, "builder") == 2 })
	build.Open()
	mergeAll(t, f, "T-1", "T-2")
	if line := f.QueueList(); !strings.Contains(line, "Builder2 ×1 (1 to 1)") {
		t.Fatalf("task_list %q", line)
	}
}

// A fixed number below the running copies stops an idle copy at once, not
// after the idle wait (T-60).
func TestAFixedNumberBelowTheCopiesStopsTheIdleOneAtOnce(t *testing.T) {
	scalePass = Scale
	dir := project(t, buildOnly, "builder:implement:1:3")
	pitest.Use(t)
	f := open(t, dir)
	if _, err := f.SetPin("builder", ptr(2), "owner", "", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "two builders", func() bool { return copiesOf(f, "builder") == "builder-1 builder-2" })
	out, err := f.SetPin("builder", ptr(1), "owner", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Idle copies over that stop at once; a copy that is working finishes its stage first, then stops.") {
		t.Fatalf("the answer: %q", out)
	}
	// The idle wait is the default ten minutes; the copy goes in one pass.
	waitLine(t, f, "Stopped Builder-2: Builder is fixed at 1.")
	if got := copiesOf(f, "builder"); got != "builder-1" {
		t.Fatalf("builder runs %q", got)
	}
}

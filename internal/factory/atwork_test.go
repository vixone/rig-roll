package factory

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// heldCheck is a check that runs while the file held is there.
func heldCheck(t *testing.T) (command, held string) {
	t.Helper()
	held = filepath.Join(t.TempDir(), "held")
	if err := os.WriteFile(held, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return "while [ -f '" + held + "' ]; do sleep 0.05; done", held
}

// atWorkOn is what the task's line says about who is at work, or an empty
// one when nobody is.
func atWorkOn(f *Factory, id string) AtWork {
	for _, s := range f.Items() {
		if s.ID == id && s.AtWork != nil {
			a := *s.AtWork
			a.role = ""
			return a
		}
	}
	return AtWork{}
}

func boardSays(f *Factory, id string) string {
	for _, c := range f.Board().Tasks {
		if c.ID == id {
			return c.Owner
		}
	}
	return ""
}

// checking waits for the task's check to run and returns when it began.
func checking(t *testing.T, f *Factory, id string) string {
	t.Helper()
	waitFor(t, "the check of "+id, func() bool { a := atWorkOn(f, id); return a.Kind == "check" && a.Since != "" })
	since := atWorkOn(f, id).Since
	if _, err := time.Parse(time.RFC3339, since); err != nil {
		t.Fatalf("since %q: %v", since, err)
	}
	return since
}

// told says whether the page was sent the task's line with this kind.
func told(f *Factory, id, kind string) bool {
	for _, e := range f.log.since(0) {
		if e.Item != nil && e.Item.ID == id && e.Item.AtWork != nil && e.Item.AtWork.Kind == kind {
			return true
		}
	}
	return false
}

// nextSecond waits for the clock's next second: times are kept to the
// second.
func nextSecond() {
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)))
}

// The check before the review is rig-roll's work, on the task's line and on
// the board, from its wait for the check folder on; a restart starts its
// time again.
func TestTheCheckBeforeTheReviewIsWhoIsAtWork(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "SIZE: normal"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: ready", DelayMs: 60000},
	)
	f := open(t, dir)
	command, held := heldCheck(t)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.checkMu.Lock(true) // another task's check has the folder
	f.Say("lead", "Add a file", "")
	waitFor(t, "the check to wait", func() bool { return atWorkOn(f, "T-1") == AtWork{Kind: "check"} })
	f.checkMu.Unlock()
	checking(t, f, "T-1")
	if got := boardSays(f, "T-1"); got != "rig-roll" {
		t.Fatalf("the board names %q during the check", got)
	}
	f.Close()
	nextSecond()
	again := now()
	f = open(t, dir)
	if since := checking(t, f, "T-1"); since < again {
		t.Fatalf("after the restart the check counts from %s, before %s", since, again)
	}
	os.Remove(held)
	waitFor(t, "the Reviewer", func() bool { return atWorkOn(f, "T-1") == AtWork{Kind: "member", Name: "Reviewer", Stage: "review"} })
	if got := boardSays(f, "T-1"); got != "Reviewer" {
		t.Fatalf("the board names %q during the review", got)
	}
}

// The check before the merge card, one run again by hand on the card, and
// that one run again after a restart.
func TestTheCheckBeforeTheMergeAndByHandIsWhoIsAtWork(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	f := open(t, dir)
	command, held := heldCheck(t)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Add a file", "")
	checking(t, f, "T-1")
	os.Remove(held)
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	waitFor(t, "nobody at work", func() bool { return atWorkOn(f, "T-1") == AtWork{} })

	os.WriteFile(held, nil, 0o644)
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	since := checking(t, f, "T-1")
	if a := atWorkOn(f, "T-1"); !a.Over {
		t.Fatalf("a check run again by hand does not go before the waiting card: %+v", a)
	}
	if got := boardSays(f, "T-1"); got != "rig-roll" {
		t.Fatalf("the board names %q during the check", got)
	}
	// With a second card open the task waits on that, check or not.
	f.mu.Lock()
	it := f.items["T-1"]
	it.Decisions = append(it.Decisions, &Decision{ID: "D-99", Kind: "ask"})
	two := f.atWorkOf(it)
	it.Decisions = it.Decisions[:len(it.Decisions)-1]
	f.mu.Unlock()
	if two != nil {
		t.Fatalf("with two cards open: %+v", two)
	}

	f.Close()
	nextSecond()
	again := now()
	f = open(t, dir)
	waitFor(t, "the check after the restart", func() bool { a := atWorkOn(f, "T-1"); return a.Over && a.Since >= again })
	if again <= since {
		t.Fatalf("the clock did not move: %s, %s", since, again)
	}
	os.Remove(held)
	waitFor(t, "the result", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Check != nil })
	waitFor(t, "nobody at work", func() bool { return atWorkOn(f, "T-1") == AtWork{} })
}

// A shared check is the check of every task it holds.
func TestASharedCheckIsWhoIsAtWorkOnEachTask(t *testing.T) {
	f, _ := waitingMerges(t, four, fourFiles())
	command, held := heldCheck(t)
	startChecks(t, f, command, false)
	since := checking(t, f, "T-2")
	for _, id := range []string{"T-3", "T-4", "T-5"} {
		if a := atWorkOn(f, id); a != (AtWork{Kind: "check", Since: since}) {
			t.Fatalf("%s: %+v", id, a)
		}
	}
	os.Remove(held)
	waitFor(t, "nobody at work", func() bool {
		return atWorkOn(f, "T-3") == AtWork{} && atWorkOn(f, "T-5") == AtWork{}
	})
}

// The Lead's turn is the Lead's, a copy on its stage is named as in its
// chat, a member that waits for an answer is not at work, and the merge is
// rig-roll's.
func TestTheLeadTheCopiesAndTheMergeAreWhoIsAtWork(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement:2", "reviewer:review")
	// T-2's build does not end, so T-1 is the first at the merge.
	size, build, never := pitest.NewGate(t), pitest.NewGate(t), pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "SIZE: small", Until: size.File},
		pitest.Rule{Match: "Make beta", Reply: "Built it.", Until: never.File},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: build.File, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	git(t, dir, "checkout", "-q", "-b", "work")
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the Lead", func() bool { return atWorkOn(f, "T-1") == AtWork{Kind: "lead", Name: "Lead"} })
	if got := boardSays(f, "T-1"); got != "Lead" {
		t.Fatalf("the board names %q during the Lead's turn", got)
	}
	f.Say("lead", "Make beta", "")
	size.Open()
	names := map[string]bool{}
	waitFor(t, "both copies at work", func() bool {
		a, b := atWorkOn(f, "T-1"), atWorkOn(f, "T-2")
		names = map[string]bool{a.Name: true, b.Name: true}
		return a.Kind == "member" && b.Kind == "member" && a.Stage == "build" && b.Stage == "build"
	})
	if !names["Builder-1"] || !names["Builder-2"] {
		t.Fatalf("copies named %v", names)
	}
	if got := boardSays(f, "T-1"); got != atWorkOn(f, "T-1").Name {
		t.Fatalf("the board names %q, the task's line %q", got, atWorkOn(f, "T-1").Name)
	}

	f.mu.Lock()
	it := f.items["T-1"]
	it.Run.Asking, it.Run.Fresh = true, false
	it.Decisions = append(it.Decisions, &Decision{ID: "D-99", Kind: "ask", Stage: "build", To: "lead"})
	asking := f.atWorkOf(it)
	it.Run.Asking = false
	it.Decisions = it.Decisions[:len(it.Decisions)-1]
	f.mu.Unlock()
	if asking != nil {
		t.Fatalf("a member that waits for an answer: %+v", asking)
	}
	build.Open()

	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	if a := atWorkOn(f, "T-1"); a != (AtWork{}) {
		t.Fatalf("a task that waits on its card: %+v", a)
	}
	if err := f.Answer(pending(item(t, f, "T-1")).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "merged", func() bool { return item(t, f, "T-1").State == "done" })
	if !told(f, "T-1", "merge") {
		t.Fatal("the page was not told of the merge")
	}
}

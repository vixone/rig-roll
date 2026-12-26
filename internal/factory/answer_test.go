package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// lastBlock is the newest block in a conversation.
func lastBlock(it *Item) Block {
	if len(it.Blocks) == 0 {
		return Block{}
	}
	return it.Blocks[len(it.Blocks)-1]
}

func TestOwnWordsOnAMergeCardGoBackToTheTeamNow(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	// The second pass through understand is held, so the summary can be read.
	plan := pitest.NewGate(t)
	plan.Next() // the first pass
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Once: true, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: `Stage "understand"`, Reply: "Planned again.", Until: plan.File},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	if err := f.AnswerWith(pending(item(t, f, "T-1")).ID, "other", "checks are still failing, fix them", false); err != nil {
		t.Fatal(err)
	}
	it := item(t, f, "T-1")
	if it.Summary != "Going back to the team now." && !strings.Contains(it.Summary, "Analyst is planning.") {
		t.Fatalf("summary %q", it.Summary)
	}
	if it.State == "done" {
		t.Fatal("the task was closed")
	}
	found := false
	for _, b := range it.Blocks {
		if b.Who == "rig-roll" && b.To == "you" && b.Text == "Going back to the team now." {
			found = true
		}
	}
	if !found {
		t.Fatalf("no note from rig-roll in the thread: %+v", it.Blocks)
	}
	waitFor(t, "the team at work again", func() bool { return strings.Contains(item(t, f, "T-1").Summary, "Analyst is planning.") })
}

func TestOwnWordsOnAMergeCardSendTheTaskBackAtOnce(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	other := pitest.NewGate(t) // never opened: T-2 stays at work
	pitest.Use(t,
		pitest.Rule{Match: "# T-2", Reply: "slow", Until: other.File},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	f.Say("lead", "Something else", "")
	waitFor(t, "T-2 running", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.isActive("T-2") })
	if err := f.AnswerWith(pending(item(t, f, "T-1")).ID, "other", "checks are still failing, fix them", false); err != nil {
		t.Fatal(err)
	}
	// T-1 has started, so it goes back to the team at once, beside T-2: a
	// started task never queues behind a newer one (T-71).
	it := item(t, f, "T-1")
	want := "Going back to the team now."
	if it.Summary != want && !strings.HasSuffix(it.Summary, " is planning.") {
		t.Fatalf("summary %q, want %q", it.Summary, want)
	}
	if b := findBlock(it, want); b == nil {
		t.Fatalf("no line %q", want)
	}
	waitFor(t, "T-1 at work again while T-2 runs", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.isActive("T-1") && f.isActive("T-2")
	})
}

func findBlock(it *Item, text string) *Block {
	for i := range it.Blocks {
		if it.Blocks[i].Who == "rig-roll" && it.Blocks[i].Text == text {
			return &it.Blocks[i]
		}
	}
	return nil
}

func TestYesAndNoStillSayTheAnswer(t *testing.T) {
	for _, c := range []struct{ answer, want string }{{"no", "You answered: No"}} {
		f, _ := checked(t, "true")
		if err := f.Answer(pending(item(t, f, "T-1")).ID, c.answer, ""); err != nil {
			t.Fatal(err)
		}
		if s := item(t, f, "T-1").Summary; s != c.want && !strings.HasPrefix(s, "Not merged") {
			t.Fatalf("%s: summary %q", c.answer, s)
		}
	}
	f, _ := checked(t, "true")
	if err := f.Answer(pending(item(t, f, "T-1")).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if s := item(t, f, "T-1").Summary; s != "You answered: Yes" && !strings.HasPrefix(s, "Merged") {
		t.Fatalf("yes: summary %q", s)
	}
	waitFor(t, "merged", func() bool { return item(t, f, "T-1").State == "done" })
}

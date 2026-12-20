package factory

import (
	"path/filepath"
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
	// The second pass through build is slow, so the summary can be read.
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Once: true, Write: &pitest.Write{Path: filepath.Join(dir, ".rig-roll", "work", "new.txt"), Text: "new\n"}},
		pitest.Rule{Match: `Stage "understand"`, Reply: "Planned again.", DelayMs: 400},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	if err := f.AnswerWith(pending(item(t, f, "T-1")).ID, "other", "checks are still failing, fix them", false); err != nil {
		t.Fatal(err)
	}
	it := item(t, f, "T-1")
	if it.Summary != "Going back to the team now." && !strings.Contains(it.Summary, " is on F-") {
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
	waitFor(t, "the team at work again", func() bool { return strings.Contains(item(t, f, "T-1").Summary, " is on F-") })
}

func TestOwnWordsOnAMergeCardSayWhatTheTaskIsQueuedBehind(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t,
		pitest.Rule{Match: "# T-2", Reply: "slow", DelayMs: 1500},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: filepath.Join(dir, ".rig-roll", "work", "new.txt"), Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	f.Say("lead", "Something else", "")
	waitFor(t, "T-2 running", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.st.Running == "T-2" })
	if err := f.AnswerWith(pending(item(t, f, "T-1")).ID, "other", "checks are still failing, fix them", false); err != nil {
		t.Fatal(err)
	}
	it := item(t, f, "T-1")
	want := "Queued behind T-2. Going back to the team with your answer."
	if it.Summary != want {
		t.Fatalf("summary %q, want %q", it.Summary, want)
	}
	if b := lastBlock(it); b.Who != "rig-roll" || b.Text != want {
		t.Fatalf("last block %+v", b)
	}
	f.mu.Lock()
	queued := false
	for _, q := range f.st.Queue {
		queued = queued || q == "T-1"
	}
	f.mu.Unlock()
	if !queued {
		t.Fatal("T-1 is not in the queue")
	}
	// When T-2 is done, T-1 starts again and the summary moves on.
	waitFor(t, "T-1 at work again", func() bool {
		s := item(t, f, "T-1").Summary
		return s == "Starting." || strings.Contains(s, " is on F-")
	})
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

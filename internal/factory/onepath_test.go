package factory

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// Stop, reopen and card answers have one path each (onepath): the owner and
// the Lead read the same words as before.

func TestOnePathReopenLines(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	id := newTask(f, "First")
	for _, c := range []struct {
		reopen     func() error
		line, open string
	}{
		{func() error { return f.SetItemState(id, "open") }, "Reopened by you.", "you"},
		{func() error { return f.SetItemStateBy(id, "open", "the Lead", " now wanted. ") }, "Reopened by the Lead: now wanted.", "the Lead"},
		{func() error { return f.SetItemStateBy(id, "open", "the Lead", "") }, "Reopened by the Lead.", "the Lead"},
	} {
		if err := f.SetItemState(id, "done"); err != nil {
			t.Fatal(err)
		}
		if err := c.reopen(); err != nil {
			t.Fatal(err)
		}
		want := c.line + " " + id + " is back in the queue and goes on at the start."
		if got := lastBlock(item(t, f, id)).Text; got != want {
			t.Errorf("line %q, want %q", got, want)
		}
		if got := item(t, f, id).Summary; got != c.line+" Back in the queue." {
			t.Errorf("summary %q", got)
		}
		if err := f.SetItemStateBy(id, "open", c.open, ""); err == nil || err.Error() != id+" is open already." {
			t.Errorf("a second reopen by %s: %v", c.open, err)
		}
	}
}

func TestOnePathMemberStopNotes(t *testing.T) {
	for note, stop := range map[string]func(*Factory) error{
		"You stopped this member.":      func(f *Factory) error { return f.Stop("analyst") },
		"The Lead stopped this member.": func(f *Factory) error { return f.StopBy("analyst", "the Lead") },
	} {
		t.Run(note, func(t *testing.T) {
			dir := project(t, linear, "analyst:spec", "builder:implement")
			pitest.Use(t, pitest.Rule{Match: `Stage "understand"`, Reply: "never", DelayMs: 60000, Once: true})
			f := open(t, dir)
			f.Say("lead", "Long job", "")
			waitFor(t, "analyst working", func() bool { return f.Member("analyst").Busy() })
			if err := stop(f); err != nil {
				t.Fatal(err)
			}
			if !hasNote(f, "analyst", note) {
				t.Errorf("no note %q", note)
			}
			waitFor(t, "analyst stopped", func() bool { return !f.Member("analyst").Busy() })
		})
	}
}

func TestOnePathRetroFailureText(t *testing.T) {
	f, _, _ := retroRig(t, retroReply("", proposal(ruleChange)))
	f.RetroNow()
	retroEntries(t, f, 1)
	card := retroCards(f)[0]
	prompt := f.workerPath("builder")
	if err := os.Rename(prompt, prompt+".away"); err != nil {
		t.Fatal(err)
	}
	err := f.Answer(card.ID, "yes", "")
	if err == nil || !strings.HasSuffix(err.Error(), ". The card stays open.") {
		t.Fatalf("a rule that could not be kept: %v", err)
	}
	f.mu.Lock()
	it, d := f.findDecision(card.ID)
	got, answer := it.Blocks[len(it.Blocks)-1].Text, d.Answer
	f.mu.Unlock()
	if got != "This did not work: "+err.Error() || answer != "" {
		t.Errorf("line %q, answer %q, error %q", got, answer, err)
	}
}

func TestOnePathDivergedFailureText(t *testing.T) {
	s := sending(t, false, live)
	s.diverge(t, "README.md", "from the owner\n")
	d, _ := s.card()
	err := s.f.Answer(d.ID, "yes", "")
	const want = "Could not merge work from the git address into main because both branches change the same lines in README.md. Nothing was changed. Git said: Auto-merging README.md\nCONFLICT (content): Merge conflict in README.md\nAutomatic merge failed; fix conflicts and then commit the result. The card stays open."
	if err == nil || err.Error() != want {
		t.Fatalf("a clash: %v", err)
	}
	s.f.mu.Lock()
	it, _ := s.f.findDecision(d.ID)
	got := it.Blocks[len(it.Blocks)-1].Text
	s.f.mu.Unlock()
	if got != "This did not work: "+want {
		t.Errorf("line %q", got)
	}
}

// A branches card that fails says why and adds no line, and a card being
// carried out takes no second answer.
func TestOnePathBranchesFailureText(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	it := conv("T-1", "done", "Merged.", &Run{Step: "done"})
	it.Decisions = []*Decision{{ID: "D-1", Kind: "branches", Branches: []CardBranch{{Task: "T-1", Name: "rig-roll/T-1-x"}}}}
	f = stage(t, dir, f, it)
	err := f.Answer("D-1", "other", "keep T-9")
	const want = `"T-9" is not a task or a branch on this card. Write keep and the tasks or branches to keep, for example: keep T-1. The others are then deleted. Nothing was deleted, and the card stays open.`
	if err == nil || err.Error() != want {
		t.Fatalf("keep T-9: %v", err)
	}
	if n := len(item(t, f, "T-1").Blocks); n != 0 {
		t.Errorf("%d lines added", n)
	}
	f.mu.Lock()
	_, d := f.findDecision("D-1")
	answer, doing := d.Answer, d.doing
	d.doing = true
	f.mu.Unlock()
	if answer != "" || doing {
		t.Errorf("answer %q, doing %v", answer, doing)
	}
	if err := f.Answer("D-1", "yes", ""); err == nil || err.Error() != "Your answer to this card is being carried out now." {
		t.Errorf("a second answer: %v", err)
	}
}

// Run with -race: the Lead's close of a done task reads it only under f.mu.
func TestOnePathLeadCloseHasNoRace(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	f = stage(t, dir, f, conv("T-1", "done", "Merged.", &Run{Step: "done"}))
	stopped := make(chan struct{})
	quit := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-quit:
				return
			default:
			}
			f.mu.Lock()
			f.items["T-1"].Run.Step = "done"
			f.mu.Unlock()
		}
	}()
	for range 200 {
		if err := f.SetItemStateBy("T-1", "done", "the Lead", ""); err != nil {
			t.Error(err)
			break
		}
	}
	close(quit)
	<-stopped
}

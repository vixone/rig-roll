package factory

// Where the pause (T-331) meets what hub changed meanwhile: linked teams'
// messages, the one path that stops a member, and the goal pieces' shared check.

import (
	"os"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func TestALinkedTeamsMessageWaitsForResume(t *testing.T) {
	gate := pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: "are you there", Reply: "Yes.", Until: gate.File})
	f := open(t, project(t, buildOnly, "builder:implement"))
	f.mu.Lock()
	f.items["T-9"] = &Item{ID: "T-9", Title: "A thing", Lane: LaneBacklog}
	f.mu.Unlock()
	f.Pause("you", "", "")
	f.queueLeadNote("", "owner", "are you there", "", true, nil)
	waitFor(t, "the Lead on the owner's message", func() bool { return sentWith(t, log, "are you there") == 1 })
	if err := f.TakeTeamWord("T-9", "T-1", "Use tabs.", true, TeamWord{Key: "k", From: "A", To: "B"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	f.SteerTeamWords()
	if n := len(sentAs(log, "steer", "Use tabs.")) + len(sentAs(log, "prompt", "Use tabs.")); n != 0 {
		t.Fatalf("given to the Lead while paused: %d", n)
	}
	gate.Open()
	waitFor(t, "the owner's turn over", func() bool { return len(f.Summary().LeadQueue) == 1 && !f.Member("lead").Busy() })
	f.Resume()
	waitFor(t, "the Lead to have read it", func() bool {
		return len(sentAs(log, "prompt", "Use tabs.")) == 1 && len(f.Summary().LeadQueue) == 0
	})
}

func TestAMemberTheLeadStopsInAPauseIsNotToldToCarryOn(t *testing.T) {
	gate := pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: "CHAT-A", Reply: "Done.", Until: gate.File})
	f := open(t, project(t, buildOnly, "builder:implement"))
	f.Say("builder", "CHAT-A", "")
	waitFor(t, "the chat", func() bool { return sentWith(t, log, "CHAT-A") == 1 })
	f.Pause("you", "", "")
	f.Hold("builder-1")
	if err := f.StopBy("builder-1", "the Lead"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "its turn over", func() bool { return !f.Member("builder").Busy() })
	f.Resume()
	time.Sleep(500 * time.Millisecond)
	if n := sentWith(t, log, carryOnAfterPause); n != 0 {
		t.Fatalf("told to carry on %d times", n)
	}
}

func TestNoPieceGoesOnItsGoalWhileASharedCheckEndsInAPause(t *testing.T) {
	build, gate := pitest.NewGate(t), pitest.NewGate(t)
	over, ending := noting(t, "")
	file, check := pieceLog(t, heldBy(gate.File+".open")+"; "+ending)
	r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(2, build.File)...), pc(1), pc(2))
	together(t, r, build, 2)
	waitFor(t, "the shared check", func() bool { b, _ := os.ReadFile(file); return len(b) > 0 })
	r.f.Pause("you", "", "")
	gate.Open()
	waitFor(t, "the check over", func() bool { b, _ := os.ReadFile(over); return len(b) > 0 })
	time.Sleep(500 * time.Millisecond)
	for _, p := range pieceTasks(t, r.f, "T-1") {
		if p.Ended != "" || p.MergeCommit != "" {
			t.Fatalf("%s went on while paused: %q %q", p.ID, p.Ended, p.Summary)
		}
	}
	if r.has(r.goal().Branch, "p1.txt") {
		t.Fatal("the goal's branch moved while paused")
	}
	r.f.Resume()
	r.onGoal(2)
	r.card("merge")
	// The result was kept: one run for both pieces, one for the goal's end.
	if got := ran(file); len(got) != 2 || !strings.Contains(got[0], "p1.txt p2.txt") {
		t.Errorf("check runs: %q", got)
	}
}

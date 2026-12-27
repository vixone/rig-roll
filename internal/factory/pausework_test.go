package factory

import (
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A turn that the pause held and a restart cut is still work at Resume.
func TestATeamWithAChatCutByARestartHasWork(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	gate := pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: "CHAT-A", Reply: "Done.", Until: gate.File})
	f := open(t, dir)
	if f.HasWork() {
		t.Fatal("an idle team has work")
	}
	f.Say("builder", "CHAT-A", "")
	waitFor(t, "the chat", func() bool { return sentWith(t, log, "CHAT-A") == 1 })
	f.Pause("you", "", "")
	f.Hold("builder-1")
	f.Close()

	f = open(t, dir)
	if !f.HasWork() {
		t.Fatal("the cut chat is not counted")
	}
}

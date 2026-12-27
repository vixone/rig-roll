package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A stage that passes the team's limit in the middle of its turn writes a
// handover note there and goes on in a fresh session; the stage's hand-over
// is what the fresh session ends with.
func TestAStagePastTheLimitGoesOnInAFreshSession(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	build := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: "you are in a fresh session now", Reply: "Built all of it."},
		pitest.Rule{Match: midStageMark, Reply: "NOTE: half of it is built."},
		pitest.Rule{Match: `Stage "build"`, Reply: "An answer from before the note.", Context: defaultHandoverAt + 1, Until: build.File})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the note asked for", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), midStageMark)
	})
	build.Open()
	waitFor(t, "the fresh session's hand-over", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		it := f.items["T-1"]
		return it != nil && it.Run != nil && strings.Contains(it.Run.Handover, "Built all of it.")
	})
	if !hasNote(f, "builder", "in the middle of its work") {
		t.Fatal("the chat does not say why the session changed")
	}
	if got := strings.Join(promptedSessions(t, log), " "); !strings.Contains(got, "test-builder-T-1 ") || !strings.Contains(got, "test-builder-T-1.1") {
		t.Fatalf("sessions prompted: %s", got)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".rig-roll", "run", "builder-1.prompt.md"))
	if !strings.Contains(string(b), "NOTE: half of it is built.") {
		t.Fatalf("the note is not in the fresh session's prompt:\n%s", ClipRunes(string(b), 2000))
	}
	// The stage's request goes along again, and the note asked for is a
	// steer: nothing the member was doing is cut off.
	cmds, _ := os.ReadFile(log)
	steer, again := false, false
	for line := range strings.SplitSeq(string(cmds), "\n") {
		id, rest, _ := strings.Cut(line, " ")
		steer = steer || id == "test-builder-T-1" && strings.Contains(rest, `"type":"steer"`) && strings.Contains(rest, midStageMark)
		again = again || id == "test-builder-T-1.1" && strings.Contains(rest, `"type":"prompt"`) && strings.Contains(rest, "you are in a fresh session now") && strings.Contains(rest, `Stage \"build\"`)
	}
	if !steer || !again {
		t.Fatalf("steer %v, the request again %v:\n%s", steer, again, ClipRunes(string(cmds), 3000))
	}
	for _, e := range f.Since(0) {
		if e.Kind == "error" {
			t.Fatalf("an error: %s", e.Text)
		}
	}
}

// Under the limit a turn ends as it always did.
func TestNoNoteIsAskedUnderTheLimit(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Context: defaultHandoverAt - 1, DelayMs: 200},
		pitest.Rule{Match: "Make alpha", Reply: "On it.", Context: defaultHandoverAt - 1, DelayMs: 200})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the hand-over", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		it := f.items["T-1"]
		return it != nil && it.Run != nil && strings.Contains(it.Run.Handover, "Built it.")
	})
	if cmds, _ := os.ReadFile(log); strings.Contains(string(cmds), midStageMark) {
		t.Fatal("a note was asked for")
	}
}

package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A queued message reaches its task's session exactly once (reserve.go).

// The turn on the task's session ends as the message is on its way to it: Pi
// refuses the steer and takes the same words as a prompt.
func TestAQueuedMessageAtATurnsEndIsTakenOnce(t *testing.T) {
	const first, words = "Start on gamma.", "Gamma waits for you."
	gate := pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: first, Reply: "Done.", Until: gate.File})
	old := toPiStep
	t.Cleanup(func() { toPiStep = old })
	ended, settled := false, make(chan struct{})
	toPiStep = func(m *Member, step, text string) {
		if step == "left" {
			close(settled) // Pi's turn is over; rig-roll waits for the send
		}
		if step == "checked" && strings.HasPrefix(text, words) && !ended {
			ended = true
			gate.Open()
			meetWithin(t, "the turn settled", settled)
		}
	}
	f := open(t, project(t, buildOnly, "builder:implement"))
	if _, err := f.deliver("builder", "T-3", first, "", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the turn at its gate", gate.Reached)
	if _, err := f.deliver("builder", "T-3", words, "", nil); err != nil {
		t.Fatal(err)
	}
	if got := listedIn(log, words); len(got) != 2 {
		t.Fatalf("sent %v, want a steer and then a prompt", got)
	}
	if got := listedIn(log+".refused", words); len(got) != 1 {
		t.Fatalf("refused %v", got)
	}
	if got := sentTo(t, log, words); len(got) != 1 || got[0] != "test-builder-T-3" {
		t.Fatalf("taken by %v, want T-3's session once", got)
	}
}

// Both copies are busy and a message about T-3 waits. builder-1 is free, gets
// it, and is held before its Pi has it: before the send, or behind the copy's
// idle time.
func TestACopyWithAQueuedMessageOnItsWayIsNotTaken(t *testing.T) {
	const words, other = "Gamma waits for you.", "Delta waits for you."
	for _, at := range []string{"before the send", "behind idle time"} {
		t.Run(at, func(t *testing.T) {
			var held chan struct{}
			var release func()
			if at == "before the send" {
				held, release = holdSend(t, "start", words)
			}
			log := pitest.Use(t)
			f := open(t, project(t, buildOnly, "builder:implement:2:2"))
			f.mu.Lock()
			b1 := f.copyNamed("builder-1")
			f.busy["builder-1"], f.busy["builder-2"] = "T-9", "T-8"
			f.mu.Unlock()
			if at == "behind idle time" {
				b1.idleMu.Lock()
				release = b1.idleMu.Unlock
			}
			if wait, err := f.deliver("builder", "T-3", words, "", nil); err != nil || wait == "" {
				t.Fatalf("not queued: %q %v", wait, err)
			}
			f.mu.Lock()
			f.releaseMember("builder-1", "T-9")
			f.mu.Unlock()
			if held != nil {
				meetWithin(t, "message on its way", held)
			} else {
				waitFor(t, "the message given to a copy", func() bool {
					f.mu.Lock()
					defer f.mu.Unlock()
					return len(f.waitsFor("builder")) == 0
				})
			}

			// Another task's message waits.
			if wait, err := f.deliver("builder", "T-4", other, "", nil); err != nil || wait == "" {
				t.Errorf("T-4's message did not wait: %q %v", wait, err)
			}
			// The owner's words to the copy about another task leave it where it is.
			b1.useSession(f.conversationSession("builder", "T-4"), "", "Back in the session for T-4.")
			// The copy is not stopped.
			f.mu.Lock()
			if !f.copyBusy(b1) {
				t.Error("builder-1 may be stopped")
			}
			f.mu.Unlock()
			// Neither another task's stage takes it, nor T-3's stage another
			// copy, which would take the session from it: builder-2 is T-3's
			// copy from before and free again.
			f.mu.Lock()
			delete(f.busy, "builder-2")
			r := f.role("builder")
			stage := func(id, before string) string {
				it := &Item{ID: id, Run: &Run{Members: map[string]string{"builder": before}}}
				if m := f.freeCopy(it, r); m != nil {
					return m.Copy
				}
				return ""
			}
			if got := stage("T-4", "builder-1"); got != "builder-2" {
				t.Errorf("T-4's stage got %q, want builder-2", got)
			}
			if got := stage("T-3", "builder-2"); got != "builder-1" {
				t.Errorf("T-3's stage got %q, want builder-1", got)
			}
			f.busy["builder-2"] = "T-8"
			f.mu.Unlock()

			release()
			for text, want := range map[string]string{words: "test-builder-T-3", other: "test-builder-T-4"} {
				waitFor(t, "a message given", func() bool { return len(sentTo(t, log, text)) > 0 })
				if got := sentTo(t, log, text); strings.Join(got, " ") != want {
					t.Errorf("%q went to %v, want %s once", text, got, want)
				}
			}
		})
	}
}

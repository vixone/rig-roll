package factory

import (
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// A message that arrives as a turn ends waits for the fresh start or the
// compaction asked for in it (T-302).

const waitingWords = "What did you build?"

// endingTurn is a builder whose turn has ended, with a fresh start or a
// compaction asked for in it, and that has not yet let go of it (T-302).
// say gives it a message and returns once that found it so; release lets go.
func endingTurn(t *testing.T, press string, rules ...pitest.Rule) (f *Factory, log string, say, release func()) {
	t.Helper()
	g := pitest.NewGate(t)
	log = pitest.Use(t, append(rules, pitest.Rule{Match: "long words", Reply: "Done.", Until: g.File})...)
	var armed atomic.Bool
	ending, found, let := make(chan struct{}), make(chan struct{}, 1), make(chan struct{})
	oldRelease, oldTaken := beforeAskRelease, askTaken
	beforeAskRelease = func(m *Member) {
		if m.Name == "builder" && armed.CompareAndSwap(true, false) {
			close(ending)
			<-let
		}
	}
	askTaken = func(*Member) {
		select {
		case found <- struct{}{}:
		default:
		}
	}
	t.Cleanup(func() { beforeAskRelease, askTaken = oldRelease, oldTaken }) // after Close
	f = open(t, project(t, buildOnly, "builder:implement"))
	release = sync.OnceFunc(func() { close(let) })
	t.Cleanup(release)
	send := func(words string) {
		if _, err := f.SayWithMarks("builder", words, "", nil, nil, false); err != nil {
			t.Fatal(err)
		}
	}
	send("long words")
	waitFor(t, "the turn under way", g.Reached)
	do := f.FreshStart
	if press == "compact" {
		do = func(name string) error { return f.Compact(name, "") }
	}
	if err := do("builder"); err != nil {
		t.Fatal(err)
	}
	armed.Store(true)
	g.Open()
	<-ending
	say = func() {
		send(waitingWords)
		select {
		case <-found:
		case <-time.After(10 * time.Second):
			t.Fatal("the message did not find the turn ending")
		}
	}
	return f, log, say, release
}

// given waits until words reached the builder's Pi and it is not working,
// and returns the lines that carried them.
func given(t *testing.T, f *Factory, log, words string) []string {
	t.Helper()
	lines := func() []string {
		return append(sentAs(log, "prompt", words), sentAs(log, "steer", words)...)
	}
	waitFor(t, words, func() bool { return len(lines()) > 0 && !f.Member("builder").Busy() })
	return lines()
}

// after says whether the message was sent once, on session, after the line
// that holds first.
func after(t *testing.T, log, first, session string, got []string) {
	t.Helper()
	b, _ := os.ReadFile(log)
	at := strings.Index(string(b), first)
	if !on(got, session) || at < 0 || strings.Index(string(b), got[0]) < at {
		t.Fatalf("the message, to come once on %s after %q: %v", session, first, got)
	}
}

func TestAMessageAsATurnEndsComesAfterTheFreshStart(t *testing.T) {
	f, log, say, release := endingTurn(t, "fresh")
	say()
	release()
	after(t, log, noteWords, "test-builder.1", given(t, f, log, waitingWords))
	noErrors(t, f)
}

func TestAMessageAsATurnEndsComesAfterTheCompaction(t *testing.T) {
	for name, rules := range map[string][]pitest.Rule{
		"compacted":            nil,
		"the compaction fails": {{Match: "/compact", Fail: "no summary today"}},
	} {
		t.Run(name, func(t *testing.T) {
			f, log, say, release := endingTurn(t, "compact", rules...)
			say()
			release()
			after(t, log, `"type":"compact"`, "test-builder", given(t, f, log, waitingWords))
			noErrors(t, f)
		})
	}
}

func TestAWaitingMessageHoldsNothingUp(t *testing.T) {
	t.Run("Stop", func(t *testing.T) {
		f, log, say, release := endingTurn(t, "fresh")
		say()
		if err := f.Stop("builder"); err != nil {
			t.Fatal(err)
		}
		release()
		after(t, log, noteWords, "test-builder.1", given(t, f, log, waitingWords))
		noErrors(t, f)
	})
	t.Run("Close", func(t *testing.T) {
		f, _, say, _ := endingTurn(t, "fresh")
		say()
		f.Close() // while the turn still holds the member
	})
	t.Run("the next turn", func(t *testing.T) {
		g := pitest.NewGate(t)
		f, log, say, release := endingTurn(t, "fresh", pitest.Rule{Match: "The next turn.", Reply: "Next.", Until: g.File})
		say()
		next := make(chan error, 1)
		go func() {
			_, _, err := f.Member("builder").ask("The next turn.")
			next <- err
		}()
		time.Sleep(20 * time.Millisecond) // for it to queue; it passes either way
		release()
		// The next turn is held, so that a message it goes before joins it.
		waitFor(t, "the message", func() bool {
			return len(sentAs(log, "prompt", waitingWords))+len(sentAs(log, "steer", waitingWords)) > 0
		})
		g.Open()
		select {
		case err := <-next:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the next turn is locked up")
		}
		for _, words := range []string{waitingWords, "The next turn."} {
			if got := given(t, f, log, words); !on(got, "test-builder.1") {
				t.Fatalf("%q, to come once on the fresh session: %v", words, got)
			}
		}
		noErrors(t, f)
	})
}

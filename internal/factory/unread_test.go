package factory

import (
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// Words sent as a turn ends are read all the same (unread.go).

const unreadTurn, unreadWords = "Count the geese.", "Count the ducks too."

// settling starts a turn and holds it between its last model call and its
// end, when Pi takes a steer that no run reads.
func settling(t *testing.T, fail string) (f *Factory, log string, gate pitest.Gate, turn chan turnEnd) {
	t.Helper()
	gate = pitest.NewGate(t)
	log = pitest.Use(t, pitest.Rule{Match: unreadTurn, Reply: "Seven geese.", Fail: fail, SettleUntil: gate.File})
	f = open(t, project(t, buildOnly, "builder:implement"))
	turn = make(chan turnEnd, 1)
	go func() {
		reply, stopped, err := f.Member("builder").ask(unreadTurn)
		turn <- turnEnd{reply, stopped, err}
	}()
	waitFor(t, "the turn settling", gate.Reached)
	return f, log, gate, turn
}

func TestWordsSentAsATurnEndsAreRead(t *testing.T) {
	f, log, gate, turn := settling(t, "")
	picture := []image{{Type: "image", Data: "aGVyb24=", MimeType: "image/png"}}
	if err := f.Member("builder").sayWith(unreadWords, "", picture); err != nil {
		t.Fatal(err)
	}
	sentOnce(t, log, "steer", unreadWords)
	gate.Open()
	got := meetWithin(t, "turn's end", turn)
	// The stage's hand-over keeps what was said before the words came.
	if got.err != nil || got.stopped || !strings.HasPrefix(got.reply, "Seven geese.\n\n"+lateLine) || !strings.Contains(got.reply, "Done: "+unreadWords) {
		t.Fatalf("the turn: %q, stopped %v: %v", got.reply, got.stopped, got.err)
	}
	prompts := sentAs(log, "prompt", unreadWords)
	if len(prompts) != 1 || !strings.Contains(prompts[0], "aGVyb24=") {
		t.Fatalf("prompted %v, want the words and their picture once", prompts)
	}
	if ids := listedIn(log, unreadWords); len(ids) != 2 || ids[0] != ids[1] {
		t.Fatalf("sent to %v, want one session", ids)
	}
	if f.Member("builder").Busy() {
		t.Fatal("still working")
	}
	noErrors(t, f)
}

func TestWordsStoppedAsATurnEndsStayDropped(t *testing.T) {
	const newer = "Count the swans."
	// Stop reaches Pi, or is only counted when rig-roll looks for words left.
	for _, at := range []string{"at Pi", "counted only", "with words after it"} {
		t.Run(at, func(t *testing.T) {
			f, log, gate, turn := settling(t, "")
			m := f.Member("builder")
			if err := m.say(unreadWords, ""); err != nil {
				t.Fatal(err)
			}
			if at == "counted only" {
				m.mu.Lock()
				m.stops++
				m.mu.Unlock()
			} else if err := m.stop(); err != nil {
				t.Fatal(err)
			}
			if at == "with words after it" {
				if err := m.say(newer, ""); err != nil {
					t.Fatal(err)
				}
			}
			gate.Open()
			if got := meetWithin(t, "turn's end", turn); got.err != nil {
				t.Fatal(got.err)
			}
			if got := sentAs(log, "prompt", unreadWords); len(got) != 0 {
				t.Fatalf("the stopped words were sent again: %v", got)
			}
			if at == "with words after it" && len(sentAs(log, "prompt", newer)) != 1 {
				t.Fatal("the words after the Stop were not read")
			}
			noErrors(t, f)
		})
	}
}

// What clear_queue gives back is the last steers Pi was given: rig-roll's own
// notes are left behind, and each text keeps its picture and its Stop.
func TestStillSaid(t *testing.T) {
	a, b := image{Data: "a"}, image{Data: "b"}
	given := []*steeredWords{{0, []image{a}}, {1, nil}, {1, []image{b}}}
	words, images := stillSaid([]string{midStageMark + " x", "expanded", checkNoteMark + " y", "last"}, given, 1)
	if !slices.Equal(words, []string{"expanded", "last"}) || !slices.Equal(images, []image{b}) {
		t.Fatal(words, images)
	}
	words, images = stillSaid([]string{"first", "second", "third"}, given, 1)
	if !slices.Equal(words, []string{"second", "third"}) || !slices.Equal(images, []image{b}) {
		t.Fatal(words, images)
	}
}

// The Lead's word about a long stage, read after the hand-over was written,
// must not take its place.
func TestALeadsWordReadLateKeepsTheHandOver(t *testing.T) {
	f, _, gate, turn := settling(t, "")
	if err := f.Member("builder").say(lookSteerMark+"\n\n"+unreadWords, ""); err != nil {
		t.Fatal(err)
	}
	gate.Open()
	got := meetWithin(t, "turn's end", turn)
	if got.err != nil || !strings.HasPrefix(got.reply, "Seven geese.\n\n"+lateLine) {
		t.Fatalf("the turn: %q: %v", got.reply, got.err)
	}
}

// Words read after a turn settled are answered, and the turn still failed: its
// stage does not pass, and a refused model is still tried on the one before.
func TestWordsReadAfterAFailedTurnDoNotPassIt(t *testing.T) {
	const fail = "the provider fell over"
	for _, refused := range []bool{false, true} {
		t.Run(map[bool]string{false: "failed", true: "model refused"}[refused], func(t *testing.T) {
			f, log, gate, turn := settling(t, fail)
			m := f.Member("builder")
			if err := m.say(unreadWords, ""); err != nil {
				t.Fatal(err)
			}
			if refused {
				m.mu.Lock()
				m.moved = true // as modelRefused leaves it (latest.go)
				m.mu.Unlock()
			}
			gate.Open()
			got := meetWithin(t, "turn's end", turn)
			if len(sentAs(log, "prompt", unreadWords)) != 1 {
				t.Fatal("the words were not read once")
			}
			if !refused && (got.err == nil || !strings.Contains(got.err.Error(), fail)) {
				t.Fatalf("the turn: %q: %v", got.reply, got.err)
			}
			if refused && (got.err != nil || len(sentAs(log, "prompt", RefusedGoOn[:20])) != 1) {
				t.Fatalf("not tried again: %q: %v", got.reply, got.err)
			}
		})
	}
}

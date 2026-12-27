package factory

import (
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// A stop that comes while a turn is on its way to Pi (earlystop.go).

var toPiSteps = []string{"start", "send", "checked"}

// pressAt presses a stop as the builder's turn with these words passes a step,
// once. Call it before the factory opens. The count says whether it pressed.
func pressAt(t *testing.T, step, words string, press func()) *atomic.Int32 {
	t.Helper()
	n := new(atomic.Int32)
	old := toPiStep
	t.Cleanup(func() { toPiStep = old })
	toPiStep = func(m *Member, at, text string) {
		if m.Name != "builder" || at != step || !strings.Contains(text, words) || !n.CompareAndSwap(0, 1) {
			return
		}
		if at != "checked" {
			press()
			return
		}
		// After the last look the stop waits for the words to be sent, so it
		// runs beside the turn, which goes on once the stop is counted.
		before := m.stopCount()
		go press()
		for m.stopCount() == before {
			time.Sleep(time.Millisecond)
		}
		// Time for an abort that does not wait to overtake the words.
		time.Sleep(50 * time.Millisecond)
	}
	return n
}

// sentTurns are the prompts Pi got with these words.
func sentTurns(log, words string) int { return len(sentAs(log, "prompt", words)) }

// endedAfter checks what reached Pi of the stopped turn: nothing, or after
// the last look the prompt with an abort behind it.
func endedAfter(t *testing.T, log, step, words string) {
	t.Helper()
	want := 0
	if step == "checked" {
		want = 1
	}
	if got := sentTurns(log, words); got != want {
		t.Fatalf("%d prompts sent, want %d", got, want)
	}
	if want == 1 {
		b, _ := os.ReadFile(log)
		if all := string(b); !strings.Contains(all[strings.LastIndex(all, words):], `"type":"abort"`) {
			t.Fatal("no abort after the prompt")
		}
	}
}

func stoodStopped(t *testing.T, f *Factory, id string) {
	t.Helper()
	waitFor(t, id+" to stand stopped", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		it := f.items[id]
		return it != nil && it.Lane == LaneStopped && !f.isActive(id)
	})
}

const buildWords = `Stage \"build\"`

func TestAStopBeforeAStageReachesPiEndsIt(t *testing.T) {
	for name, stop := range map[string]func(f *Factory){
		"chat Stop": func(f *Factory) { f.Stop("builder") },
		"task Stop": func(f *Factory) { f.SetItemState("T-1", "done") },
	} {
		for _, step := range toPiSteps {
			t.Run(name+" at "+step, func(t *testing.T) {
				dir := project(t, buildOnly, "builder:implement")
				g := pitest.NewGate(t)
				rule := pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: g.File}
				log := pitest.Use(t, rule)
				var f *Factory
				pressed := pressAt(t, step, `Stage "build"`, func() { stop(f) })
				f = open(t, dir)
				f.tidyQuiet = true
				f.Say("lead", "Make alpha", "")
				stoodStopped(t, f, "T-1")
				settled(t, f, "builder")
				if pressed.Load() != 1 {
					t.Fatal("no stop was pressed")
				}
				endedAfter(t, log, step, buildWords)
				noErrors(t, f)
				if got := itemText(t, f, "T-1"); strings.Contains(got, "did not answer") {
					t.Fatalf("taken for a failed try: %s", got)
				}
				pitest.Use(t, rule) // a stopped task's next Pi is a new one
				g.Open()
				if err := f.Continue("T-1"); err != nil {
					t.Fatal(err)
				}
				handedOver(t, f, "Built it.")
			})
		}
	}
}

func TestAStopBeforeTheOwnersMessageReachesPiEndsIt(t *testing.T) {
	for _, step := range toPiSteps {
		t.Run(step, func(t *testing.T) {
			dir := project(t, buildOnly, "builder:implement")
			g := pitest.NewGate(t)
			log := pitest.Use(t,
				pitest.Rule{Match: "long words", Reply: "A long answer.", Until: g.File},
				pitest.Rule{Match: "next words", Reply: "Heard the next."})
			var f *Factory
			pressed := pressAt(t, step, "long words", func() { f.Stop("builder") })
			f = open(t, dir)
			if err := f.Member("builder").say("long words", ""); err != nil {
				t.Fatal(err)
			}
			settled(t, f, "builder")
			if pressed.Load() != 1 || !hasNote(f, "builder", "You stopped this member.") {
				t.Fatal("no stop was pressed")
			}
			endedAfter(t, log, step, "long words")
			if err := f.Member("builder").say("next words", ""); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the next answer", func() bool { return strings.Contains(feed(f), "Heard the next.") })
			noErrors(t, f)
		})
	}
}

// A turn rig-roll sends again by itself after a fresh start in its middle, for
// a stage (askLocked) and for the owner's message (sayTurn).
func TestAStopBeforeTheWorkGoesOnInAFreshSession(t *testing.T) {
	for _, what := range []string{"a stage", "the owner's message"} {
		t.Run(what, func(t *testing.T) {
			dir := project(t, buildOnly, "builder:implement")
			g := pitest.NewGate(t)
			log := pitest.Use(t,
				pitest.Rule{Match: freshWords, Reply: "Built all of it."},
				pitest.Rule{Match: midStageMark, Reply: "NOTE: half."},
				stepRule("long words", g),
				stepRule(`Stage "build"`, g))
			var f *Factory
			pressed := pressAt(t, "send", freshWords, func() { f.Stop("builder") })
			f = open(t, dir)
			if what == "a stage" {
				f.Say("lead", "Make alpha", "")
			} else {
				f.Say("builder", "long words", "")
			}
			inTool(t, f, "builder")
			f.FreshStart("builder")
			steered(t, log)
			g.Open()
			waitFor(t, "the stop", func() bool { return pressed.Load() == 1 })
			settled(t, f, "builder")
			if what == "a stage" {
				stoodStopped(t, f, "T-1")
			}
			if got := sentTurns(log, freshWords); got != 0 {
				t.Fatalf("it went on: %d", got)
			}
			noErrors(t, f)
		})
	}
}

func TestAStopBeforeTheTurnGoesOnOnTheFallback(t *testing.T) {
	const again = "usage limit and was not answered"
	var f *Factory
	pressed := pressAt(t, "send", again, func() { f.Stop("builder") })
	f, log := fallbackTeam(t, pitest.Rule{Match: `Stage "build"`, Fail: fable429, Model: fable})
	setClock(t, time.Now())
	f.Say("lead", "Add a file", "")
	waitFor(t, "the stop", func() bool { return pressed.Load() == 1 })
	stoodStopped(t, f, "T-1")
	settled(t, f, "builder")
	if got := sentTurns(log, again); got != 0 {
		t.Fatalf("it went on: %d", got)
	}
}

func TestAStopBeforeARefusedSayGoesOn(t *testing.T) {
	again := strings.Split(RefusedGoOn, "\n")[0][:30]
	var f *Factory
	pressed := pressAt(t, "send", again, func() { f.Stop("builder") })
	list := &piList{list: refs("anthropic: claude-opus-5-5 claude-sonnet-5-5 claude-sonnet-5-6")}
	f = openLatest(t, list, pitest.Rule{Model: "anthropic/claude-sonnet-5-6", Fail: "model_not_found: claude-sonnet-5-6"})
	if err := f.Member("builder").say("Hello", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the stop", func() bool { return pressed.Load() == 1 })
	settled(t, f, "builder")
	if strings.Contains(feed(f), "Done: "+again) {
		t.Fatal("it went on")
	}
}

// An extension cut the owner's turn off (ownext.go): rig-roll does not give
// it again after a Stop of that turn, or one before the words reach Pi.
func TestAStopBeforeACutTurnIsGivenAgain(t *testing.T) {
	const again = "cut off by an extension"
	for name, at := range map[string]struct{ step, words string }{
		"a Stop of the cut turn":          {"checked", "hello"},
		"a Stop before it is given again": {"send", again},
	} {
		t.Run(name, func(t *testing.T) {
			ids := ownerExts(t, "compacts")
			dir := webTeam(t)
			log := pitest.Use(t)
			var f *Factory
			pressed := pressAt(t, at.step, at.words, func() { f.Stop("builder") })
			f = openTeam(t, dir)
			t.Cleanup(f.Close)
			// A turn first: Pi compacts nothing in a new session.
			if _, err := f.SayWithMarks("builder", "hi", "", nil, nil, false); err != nil {
				t.Fatal(err)
			}
			turnsOver(t, f, "builder")
			switchOn(t, f, "builder", ids...)
			if _, err := f.SayWithMarks("builder", "hello", "", nil, nil, false); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the extension to be switched off", func() bool { return !ownRow(t, f, "builder", "compacts").On })
			waitFor(t, "the stop", func() bool { return pressed.Load() == 1 })
			// Time for a turn given again to reach Pi.
			time.Sleep(200 * time.Millisecond)
			settled(t, f, "builder")
			if got := sentTurns(log, again); got != 0 {
				t.Fatalf("it went on: %d", got)
			}
		})
	}
}

// A stage that waits behind a chat turn: a chat Stop is that turn's alone, a
// task Stop is the stage's too.
func TestAStopOfAChatTurnDoesNotEndTheStageBehindIt(t *testing.T) {
	for name, stop := range map[string]func(f *Factory){
		"chat Stop": func(f *Factory) { f.Stop("builder") },
		"task Stop": func(f *Factory) { f.SetItemState("T-1", "done") },
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, buildOnly, "builder:implement")
			g := pitest.NewGate(t)
			log := pitest.Use(t,
				pitest.Rule{Match: "long words", Reply: "A long answer.", Until: g.File},
				pitest.Rule{Match: `Stage "build"`, Reply: "Built it."})
			f := open(t, dir)
			f.tidyQuiet = true
			if err := f.Member("builder").say("long words", ""); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the chat turn", func() bool { return sentTurns(log, "long words") == 1 })
			f.Say("lead", "Make alpha", "")
			waitFor(t, "the stage behind it", func() bool {
				m := f.Member("builder")
				m.mu.Lock()
				defer m.mu.Unlock()
				return m.stageTask == "T-1"
			})
			stop(f)
			if name == "chat Stop" {
				handedOver(t, f, "Built it.")
				return
			}
			stoodStopped(t, f, "T-1")
			settled(t, f, "builder")
			if got := sentTurns(log, buildWords); got != 0 {
				t.Fatalf("the stopped stage was sent: %d", got)
			}
		})
	}
}

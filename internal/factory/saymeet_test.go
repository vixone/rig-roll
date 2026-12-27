package factory

import (
	"strings"
	"sync"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// A message and a turn that start together (saymeet.go).

const meetTurn, meetMessage = "Build the thing.", "How far are you?"

// holdAt holds the builder's words at a step until release is called. held is
// closed once they wait there. Call it before the factory opens.
func holdSend(t *testing.T, step, words string) (held chan struct{}, release func()) {
	t.Helper()
	held, let := make(chan struct{}), make(chan struct{})
	once := sync.OnceFunc(func() { close(held) })
	old := toPiStep
	t.Cleanup(func() { toPiStep = old })
	toPiStep = func(m *Member, at, text string) {
		old(m, at, text)
		if m.Name == "builder" && at == step && strings.HasPrefix(text, words) { // a message ends in its mark
			once()
			<-let
		}
	}
	release = sync.OnceFunc(func() { close(let) })
	t.Cleanup(release)
	return held, release
}

// waitingMessage is closed once a message waits for another's prompt.
func waitingMessage(t *testing.T) chan struct{} {
	t.Helper()
	c := make(chan struct{})
	once := sync.OnceFunc(func() { close(c) })
	old := sayWaits
	t.Cleanup(func() { sayWaits = old })
	sayWaits = func(*Member) { once() }
	return c
}

func meetWithin[T any](t *testing.T, what string, c <-chan T) (v T) {
	t.Helper()
	select {
	case v = <-c:
	case <-time.After(10 * time.Second):
		t.Fatal("no " + what)
	}
	return v
}

type turnEnd struct {
	reply   string
	stopped bool
	err     error
}

func meet(t *testing.T) (f *Factory, log string, turnGate, messageGate pitest.Gate) {
	t.Helper()
	turnGate, messageGate = pitest.NewGate(t), pitest.NewGate(t)
	log = pitest.Use(t,
		pitest.Rule{Match: meetTurn, Reply: "The turn's answer.", Until: turnGate.File},
		pitest.Rule{Match: meetMessage, Reply: "The message's answer.", Until: messageGate.File})
	f = open(t, project(t, buildOnly, "builder:implement"))
	return f, log, turnGate, messageGate
}

func startTurn(f *Factory) chan turnEnd {
	c := make(chan turnEnd, 1)
	go func() {
		reply, stopped, err := f.Member("builder").ask(meetTurn)
		c <- turnEnd{reply, stopped, err}
	}()
	return c
}

func tellBuilder(f *Factory, replyTo string) chan error {
	c := make(chan error, 1)
	go func() { c <- f.Member("builder").say(meetMessage, replyTo) }()
	return c
}

func sentOnce(t *testing.T, log, typ, words string) {
	t.Helper()
	p, s := len(sentAs(log, "prompt", words)), len(sentAs(log, "steer", words))
	if p+s != 1 || typ == "prompt" && p != 1 || typ == "steer" && s != 1 {
		t.Fatalf("%q sent as %d prompts and %d steers, want one %s", words, p, s, typ)
	}
}

func TestSayMeetTurnFirst(t *testing.T) {
	held, release := holdSend(t, "send", meetTurn)
	waiting := waitingMessage(t)
	f, log, turnGate, messageGate := meet(t)
	turn := startTurn(f)
	meetWithin(t, "turn on its way", held)
	said := tellBuilder(f, "")
	early := false
	select {
	case <-waiting:
	case err := <-said: // it did not wait: its run holds the turn's prompt up
		if err != nil {
			t.Fatal(err)
		}
		early = true
	case <-time.After(10 * time.Second):
		t.Fatal("the message neither waits nor is sent")
	}
	release()
	if !early {
		if err := meetWithin(t, "message given", said); err != nil {
			t.Fatal(err)
		}
		turnGate.Open()
		waitFor(t, "the message's run", messageGate.Reached)
		if !f.Member("builder").Busy() || len(turn) != 0 {
			t.Fatal("not working while its Pi answers the message")
		}
		messageGate.Open()
	}
	got := meetWithin(t, "turn's end", turn)
	if got.err != nil || got.stopped || !strings.HasPrefix(got.reply, "The turn's answer.") {
		t.Fatalf("the turn: %q, stopped %v: %v", got.reply, got.stopped, got.err)
	}
	sentOnce(t, log, "prompt", meetTurn)
	sentOnce(t, log, "steer", meetMessage)
	noErrors(t, f)
}

func TestSayMeetMessageFirst(t *testing.T) {
	turnHeld, releaseTurn := holdSend(t, "start", meetTurn)
	messageHeld, releaseMessage := holdSend(t, "send", meetMessage)
	f, log, turnGate, messageGate := meet(t)
	turnGate.Open()
	messageGate.Open()
	var ids []string
	for _, words := range []string{"the turn's task", "the message's task"} {
		id, err := f.SayForLater(words, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	turn := make(chan turnEnd, 1)
	go func() {
		reply, stopped, err := f.Member("builder").askTurn(meetTurn, nil, ids[0], "", "", "")
		turn <- turnEnd{reply, stopped, err}
	}()
	meetWithin(t, "turn on its way", turnHeld)
	said := tellBuilder(f, ids[1])
	meetWithin(t, "message on its way", messageHeld)
	releaseTurn()
	releaseMessage()
	if err := meetWithin(t, "message given", said); err != nil {
		t.Fatal(err)
	}
	got := meetWithin(t, "turn's end", turn)
	if got.err != nil || got.stopped || got.reply != "The turn's answer." {
		t.Fatalf("the turn: %q, stopped %v: %v", got.reply, got.stopped, got.err)
	}
	sentOnce(t, log, "prompt", meetTurn)
	sentOnce(t, log, "prompt", meetMessage)
	for i, want := range []string{"The turn's answer.", "The message's answer."} {
		if said := itemText(t, f, ids[i]); !strings.Contains(said, want) {
			t.Fatalf("%s has no %q: %s", ids[i], want, said)
		}
	}
	noErrors(t, f)
}

func TestSayMeetStopAndClose(t *testing.T) {
	for name, press := range map[string]func(f *Factory){
		"Stop":  func(f *Factory) { f.Stop("builder") },
		"Close": func(f *Factory) { f.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			held, release := holdSend(t, "send", meetTurn)
			waiting := waitingMessage(t)
			f, log, _, _ := meet(t)
			turn := startTurn(f)
			meetWithin(t, "turn on its way", held)
			said := tellBuilder(f, "")
			meetWithin(t, "message waiting", waiting)
			pressed := make(chan struct{})
			go func() { press(f); close(pressed) }()
			meetWithin(t, name+" before the release", pressed)
			if name == "Close" {
				if err := meetWithin(t, "message let go before the release", said); err != errClosed {
					t.Fatal(err)
				}
				release()
				meetWithin(t, "turn's end", turn)
				return
			}
			release()
			if got := meetWithin(t, "turn's end", turn); got.err != nil || !got.stopped {
				t.Fatalf("the turn, to be stopped and not failed: %v %v", got.stopped, got.err)
			}
			if err := meetWithin(t, "message dropped", said); err != nil {
				t.Fatal(err)
			}
			settled(t, f, "builder")
			if n := len(sentAs(log, "prompt", "")) + len(sentAs(log, "steer", "")); n != 0 {
				t.Fatalf("%d sends after the stop", n)
			}
			noErrors(t, f)
		})
	}
}

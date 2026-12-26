package chat_test

import (
	"strings"
	"testing"
	"time"

	"rigroll/internal/chat/telegram/standin"
)

// answers waits for n messages of the bot and checks each holds every one of
// words and no name of a team or person.
func (r *rig) answers(n int, words ...string) {
	r.t.Helper()
	got := r.sent(n)
	if len(got) != n {
		r.t.Fatalf("sent: %q", got)
	}
	for _, w := range words {
		if !strings.Contains(got[n-1], w) {
			r.t.Fatalf("%q is not in %q", w, got[n-1])
		}
	}
	for _, name := range []string{"Alpha", "Ann"} {
		if strings.Contains(got[n-1], name) {
			r.t.Fatalf("names %s: %q", name, got[n-1])
		}
	}
}

func wrongCode(code string) string {
	if code == "000000" {
		return "111111"
	}
	return "000000"
}

var notPaired = []string{"not paired", "did not reach any team", "All factories > Phone > Show a code", "six digits", "send your message again"}

var badCode = []string{"That code did not work", "Show a new code"}

func TestAnUnpairedBotSaysHowToPair(t *testing.T) {
	r := newRig(t, "Alpha")
	r.code()
	// A group and a button press get nothing: had either been answered, it
	// would come before the first answer.
	r.tg.Say(standin.From{Text: "hello", Group: true, Chat: -5})
	r.tg.Say(standin.From{Text: "123456", Group: true, Chat: -5})
	r.tg.Press(standin.From{User: 9}, 1, "yes")
	for i, m := range []standin.From{{Text: "/start", User: 1}, {Text: "how are my rigs?", User: 2}, {Photo: true, User: 3}} {
		r.tg.Say(m)
		r.answers(i+1, notPaired...)
		if to := r.tg.Sent()[i].Chat; to != m.User {
			t.Fatalf("answered %d, not %d", to, m.User)
		}
	}
	if said := r.hub.got(); len(said) != 0 {
		t.Fatalf("a Lead was told: %q", said)
	}
}

func TestABadCodeIsAnsweredAndARightOneAlwaysPairs(t *testing.T) {
	r := newRig(t, "Alpha")
	code := r.code()
	n := 0
	bad := func(text string) {
		t.Helper()
		n++
		r.tg.Say(standin.From{Text: text})
		r.answers(n, badCode...)
		if got := r.sent(n); got[n-1] != got[0] {
			t.Fatalf("two answers to a bad code: %q and %q", got[0], got[n-1])
		}
		r.forward(time.Minute) // past the limit
	}
	bad(wrongCode(code))
	bad("/start nonsense")

	// Tried too often: two tries are spent.
	for range 3 {
		r.tg.Say(standin.From{Text: wrongCode(code), User: 2})
	}
	waitFor(t, "the code to end", func() bool { return r.b.Status().Spent == "wrong" })
	n++
	r.answers(n, badCode...)
	bad("/start " + code)

	// Too old.
	if err := r.b.NewCode(); err != nil {
		t.Fatal(err)
	}
	old := r.b.Status().Code
	r.forward(10 * time.Minute)
	bad(old)

	// A right code, just after both answers.
	if err := r.b.NewCode(); err != nil {
		t.Fatal(err)
	}
	code = r.b.Status().Code
	r.tg.Say(standin.From{Text: "hello"})
	r.answers(n+1, notPaired...)
	r.tg.Say(standin.From{Text: wrongCode(code)})
	r.answers(n+2, badCode...)
	r.tg.Say(standin.From{Text: code})
	if got := r.sent(n + 3); !strings.Contains(got[n+2], "is paired") {
		t.Fatalf("sent: %q", got)
	}

	// Used.
	if err := r.b.Unpair(); err != nil {
		t.Fatal(err)
	}
	r.tg.Say(standin.From{Text: code, User: 3})
	r.answers(n+4, badCode...)
}

func TestFourWrongTriesAndNineMinutesStillPair(t *testing.T) {
	r := newRig(t, "Alpha")
	code := r.code()
	for i := range 4 {
		r.tg.Say(standin.From{Text: wrongCode(code), User: int64(i + 2)})
		r.answers(i+1, badCode...) // read before the clock moves
	}
	r.forward(9 * time.Minute)
	r.tg.Say(standin.From{Text: code})
	if got := r.sent(5); !strings.Contains(got[4], "is paired") {
		t.Fatalf("sent: %q", got)
	}
}

func TestAChatIsAnsweredOnceAMinute(t *testing.T) {
	r := newRig(t, "Alpha")
	code := r.code()
	for range 20 {
		r.tg.Say(standin.From{Text: "hello"})
	}
	for range 5 {
		r.tg.Say(standin.From{Text: wrongCode(code)})
	}
	waitFor(t, "all to be read", func() bool { return r.b.Status().Spent == "wrong" })
	r.sent(2)
	r.forward(time.Minute)
	r.tg.Say(standin.From{Text: "hello again"})
	r.answers(3, notPaired...)

	// Many chats: rig-roll counts 100 at most, and answers no more than it
	// counts.
	r.forward(time.Minute)
	if err := r.b.NewCode(); err != nil {
		t.Fatal(err)
	}
	for i := range 150 {
		r.tg.Say(standin.From{Text: "hello", User: int64(i + 1)})
	}
	for range 5 {
		r.tg.Say(standin.From{Text: wrongCode(r.b.Status().Code), User: 1})
	}
	waitFor(t, "all to be read", func() bool { return r.b.Status().Spent == "wrong" })
	r.sent(103)
	r.forward(time.Minute)
	r.tg.Say(standin.From{Text: "hello", User: 500})
	r.answers(104, notPaired...)
	if to := r.tg.Sent()[103].Chat; to != 500 {
		t.Fatalf("answered %d last", to)
	}
}

// An answer that could not be sent is not tried again, and is no problem in
// the owner's window: a stranger could make one.
func TestAnAnswerToAStrangerIsTriedOnce(t *testing.T) {
	r := newRig(t, "Alpha")
	r.code()
	r.tg.Fail("sendMessage", 400)
	r.tg.Say(standin.From{Text: "hello", User: 1})
	r.tg.Fail("sendMessage", 500)
	r.tg.Say(standin.From{Text: "hello", User: 2})
	r.tg.Say(standin.From{Text: "hello", User: 3})
	r.answers(1, notPaired...)
	if to := r.tg.Sent()[0].Chat; to != 3 {
		t.Fatalf("answered %d", to)
	}
	if p := r.b.Status().Problem; p != "" {
		t.Fatalf("problem: %q", p)
	}
}

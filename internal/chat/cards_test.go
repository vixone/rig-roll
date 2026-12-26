package chat_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram/standin"
)

// cardStub is the teams' cards: open ones, and what became of the others.
type cardStub struct {
	cards    []chat.Card
	ends     map[string]string // by card id
	was      map[string]string // the questions of closed cards
	answered []string          // "id answer text confirm"
	refuse   map[string]error  // by card id
	onAnswer func()
}

func (s *hubStub) OpenCards() []chat.Card {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.before("cards")
	return slices.Clone(s.cards)
}

func (s *hubStub) CardEnd(team, item, id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.cards {
		if c.Team == team && c.ID == id {
			return "", true
		}
	}
	return s.ends[id], false
}

func (s *hubStub) CardQuestion(team, item, id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.was[id]
}

func (s *hubStub) AnswerCard(team, id, answer, text string, confirm bool) error {
	if s.onAnswer != nil {
		s.onAnswer()
	}
	s.mu.Lock()
	err := s.refuse[id]
	if errors.Is(err, chat.ErrCheckFailed) && (confirm || answer != "yes") {
		err = nil
	}
	if err == nil {
		how := id + " " + answer
		if text != "" {
			how += " " + text
		}
		if confirm {
			how += " (confirmed)"
		}
		s.answered = append(s.answered, how)
	}
	s.mu.Unlock()
	if err == nil {
		s.close(id, "You answered: "+answer+".")
	}
	return err
}

func (s *hubStub) raise(c chat.Card) {
	s.mu.Lock()
	if c.Team == "" {
		c.Team, c.TeamName = "alpha", "Alpha"
	}
	if c.Question == "" {
		c.Question = "Go on with " + c.ID + "?"
		c.Words = true
	}
	s.cards = append(s.cards, c)
	s.mu.Unlock()
	s.Changed()
}

func (s *hubStub) close(id, end string) {
	s.mu.Lock()
	if s.ends == nil {
		s.ends = map[string]string{}
	}
	s.ends[id] = end
	if s.was == nil {
		s.was = map[string]string{}
	}
	for _, c := range s.cards {
		if c.ID == id {
			s.was[id] = c.Question
		}
	}
	s.cards = slices.DeleteFunc(s.cards, func(c chat.Card) bool { return c.ID == id })
	s.mu.Unlock()
	s.Changed()
}

func (s *hubStub) answers() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.answered)
}

// card waits for the message with buttons of the card that asks question.
func (r *rig) card(question string) standin.Sent {
	r.t.Helper()
	var got standin.Sent
	waitFor(r.t, "the card "+question, func() bool {
		for _, m := range r.tg.Sent() {
			if strings.Contains(m.Text, question) && len(m.Buttons) > 0 {
				got = m
				return true
			}
		}
		return false
	})
	return got
}

// shows waits until the message with this id has the text part and these
// buttons.
func (r *rig) shows(id int64, part string, buttons ...string) standin.Sent {
	r.t.Helper()
	var got standin.Sent
	waitFor(r.t, "message to show "+part, func() bool {
		for _, m := range r.tg.Sent() {
			if m.ID == id {
				got = m
			}
		}
		return strings.Contains(got.Text, part) && slices.Equal(got.Buttons, buttons)
	})
	return got
}

func (r *rig) count(part string) (n int) {
	for _, m := range r.tg.Sent() {
		if strings.Contains(m.Text, part) {
			n++
		}
	}
	return n
}

func (r *rig) acked(n int) []string {
	r.t.Helper()
	waitFor(r.t, "the presses to be answered", func() bool { return len(r.tg.Acks()) >= n })
	return r.tg.Acks()
}

func TestEveryOpenCardReachesThePhoneWhole(t *testing.T) {
	r := newRig(t, "Alpha")
	r.hub.raise(chat.Card{ID: "D-1", Task: "T-3 Add a parser", Kind: "Question from Builder", Question: "Which library?", Facts: []string{"Two fit.", "One is old."}, Words: true})
	long := strings.TrimSpace(strings.Repeat("A very long fact of the card. ", 400))
	r.hub.raise(chat.Card{ID: "D-2", Task: "T-3 Add a parser", Kind: "Retro proposal", Question: "Adopt the rule?", Facts: []string{long}})
	r.pair() // cards open already are sent once the phone is paired

	one := r.card("Which library?")
	want := "Alpha: T-3 Add a parser\nQuestion from Builder\n\nWhich library?\n\n- Two fit.\n- One is old.\n\nPress Yes or No, or reply to this message with your own words."
	if one.Text != want || !slices.Equal(one.Buttons, []string{"yes", "no"}) || !slices.Equal(one.Labels, []string{"Yes", "No"}) {
		t.Fatalf("card: %+v", one)
	}
	r.card("Press Yes or No.")
	var whole strings.Builder
	pieces := 0
	for _, m := range r.tg.Sent()[2:] {
		if len(utf16.Encode([]rune(m.Text))) > 4096 {
			t.Fatal("a piece is too long")
		}
		pieces++
		whole.WriteString(m.Text)
	}
	if pieces < 3 || !strings.Contains(whole.String(), "- "+long) || !strings.Contains(whole.String(), "Adopt the rule?") {
		t.Fatalf("%d pieces: %.200s", pieces, whole.String())
	}
	if n := r.count("Which library?"); n != 1 {
		t.Fatalf("sent %d times", n)
	}
}

func TestAPressAndAReplyAnswerACard(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	for _, id := range []string{"D-1", "D-2", "D-3"} {
		r.hub.raise(chat.Card{ID: id})
	}
	one, two, three := r.card("D-1"), r.card("D-2"), r.card("D-3")

	// A stranger's press and reply do nothing.
	r.tg.Press(standin.From{User: 7}, one.ID, "yes")
	r.tg.Say(standin.From{Text: "no", User: 7, ReplyTo: one.ID})
	r.read()
	if got := r.hub.answers(); len(got) != 0 || len(r.tg.Acks()) != 0 {
		t.Fatalf("answered by a stranger: %q", got)
	}

	r.tg.Press(standin.From{}, one.ID, "yes")
	r.shows(one.ID, "You answered: yes.")
	r.tg.Press(standin.From{}, two.ID, "no")
	r.shows(two.ID, "You answered: no.")
	r.tg.Say(standin.From{Text: "Use the old one", ReplyTo: three.ID})
	r.shows(three.ID, "You answered: other.")
	if got := r.hub.answers(); !slices.Equal(got, []string{"D-1 yes", "D-2 no", "D-3 other Use the old one"}) {
		t.Fatalf("answers: %q", got)
	}

	// A second press and a late reply change nothing: the press says why,
	// the reply's words go to the Lead (quote_test.go).
	r.tg.Press(standin.From{}, one.ID, "no")
	if acks := r.acked(3); acks[2] != "You answered: yes." {
		t.Fatalf("acks: %q", acks)
	}
	n := len(r.tg.Sent())
	r.tg.Say(standin.From{Text: "changed my mind", ReplyTo: two.ID})
	if got := r.sent(n + 1)[n]; got != "That card was already settled, so nothing was changed.\nYou answered: no.\nYour words went to the Lead." {
		t.Fatalf("a late reply: %q", got)
	}
	r.read()
	if got := r.hub.answers(); len(got) != 3 {
		t.Fatalf("answers: %q", got)
	}
	if said := r.hub.got(); !slices.Equal(said, []string{"alpha: changed my mind"}) {
		t.Fatalf("only the late reply reaches the Lead: %q", said)
	}
	// A reply to anything else does too.
	r.tg.Say(standin.From{Text: "hello", ReplyTo: r.tg.Sent()[0].ID})
	waitFor(t, "hello", func() bool { return len(r.hub.got()) == 2 })
}

func TestACardSettledElsewhereLosesItsButtons(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.hub.raise(chat.Card{ID: "D-1"})
	one := r.card("D-1")
	r.hub.close("D-1", "Closed, not answered: the task was stopped.")
	got := r.shows(one.ID, "Closed, not answered: the task was stopped.")
	if !strings.HasPrefix(got.Text, one.Text) {
		t.Fatalf("the card's words are gone: %q", got.Text)
	}
	r.tg.Press(standin.From{}, one.ID, "yes")
	if acks := r.acked(1); acks[0] != "Closed, not answered: the task was stopped." {
		t.Fatalf("acks: %q", acks)
	}
	if got := r.hub.answers(); len(got) != 0 {
		t.Fatalf("answers: %q", got)
	}
}

func TestAMergeWithAFailedCheckAsksAgain(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.hub.refuse = map[string]error{"D-1": chat.ErrCheckFailed}
	r.hub.raise(chat.Card{ID: "D-1"})
	one := r.card("D-1")
	r.tg.Press(standin.From{}, one.ID, "yes")
	asked := r.shows(one.ID, "The check failed. Merge anyway?", "merge", "cancel")
	if !slices.Equal(asked.Labels, []string{"Merge anyway", "Cancel"}) {
		t.Fatalf("%+v", asked)
	}
	r.tg.Press(standin.From{}, one.ID, "cancel")
	r.shows(one.ID, one.Text, "yes", "no")
	// A stale Merge anyway asks again.
	r.tg.Press(standin.From{}, one.ID, "merge")
	r.shows(one.ID, "The check failed. Merge anyway?", "merge", "cancel")
	if got := r.hub.answers(); len(got) != 0 {
		t.Fatalf("answers: %q", got)
	}
	r.tg.Press(standin.From{}, one.ID, "merge")
	r.shows(one.ID, "You answered: yes.")
	if got := r.hub.answers(); !slices.Equal(got, []string{"D-1 yes (confirmed)"}) {
		t.Fatalf("answers: %q", got)
	}
}

func TestARefusedAnswerSaysWhyAndLeavesTheCardOpen(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.hub.refuse = map[string]error{"D-1": errors.New("The check is still running. Wait for its result, then answer.")}
	r.hub.raise(chat.Card{ID: "D-1"})
	one := r.card("D-1")
	n := len(r.tg.Sent())
	r.tg.Press(standin.From{}, one.ID, "yes")
	if got := r.sent(n + 1)[n]; got != "The check is still running. Wait for its result, then answer." {
		t.Fatalf("said %q", got)
	}
	r.shows(one.ID, one.Text, "yes", "no")
}

func TestARestartSendsNoCardTwiceAndLosesNone(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	file := filepath.Join(r.home, "chat.json")

	// Stopped before the card was sent: Telegram is out of reach.
	for range 50 {
		r.tg.Fail("sendMessage", 0)
	}
	r.hub.raise(chat.Card{ID: "D-1"})
	waitFor(t, "the card to be saved", func() bool { b, _ := os.ReadFile(file); return strings.Contains(string(b), "D-1") })
	r.b.Close()
	r.tg.Recover()
	r.start()
	one := r.card("D-1")

	// Stopped after it was sent.
	r.b.Close()
	r.start()
	r.hub.raise(chat.Card{ID: "D-2"})
	r.card("D-2")
	if n := r.count("Go on with D-1?"); n != 1 {
		t.Fatalf("sent %d times", n)
	}

	// Stopped between a press and its answer: chat.json as it was at that
	// moment is put back before the next start.
	var then []byte
	r.hub.onAnswer = func() { then, _ = os.ReadFile(file) }
	r.tg.Press(standin.From{}, one.ID, "yes")
	r.shows(one.ID, "You answered: yes.")
	r.b.Close()
	r.hub.onAnswer = nil
	if !strings.Contains(string(then), `"press"`) {
		t.Fatalf("not saved before it was answered: %s", then)
	}
	// Not yet answered: the card is open still.
	r.hub.mu.Lock()
	r.hub.answered = nil
	r.hub.mu.Unlock()
	r.hub.raise(chat.Card{ID: "D-1"})
	os.WriteFile(file, then, 0o600)
	r.start()
	waitFor(t, "the answer", func() bool { return len(r.hub.answers()) == 1 })
	r.shows(one.ID, "You answered: yes.")
	// Answered already, and not yet crossed out: not answered again.
	r.b.Close()
	os.WriteFile(file, then, 0o600)
	r.start()
	r.read()
	r.shows(one.ID, "You answered: yes.")
	if got := r.hub.answers(); len(got) != 1 {
		t.Fatalf("answers: %q", got)
	}
	if n := r.count("Go on with D-1?"); n != 1 {
		t.Fatalf("sent %d times", n)
	}
}

func TestTheSwitchTurnsCardsOff(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	if !r.b.Status().Cards {
		t.Fatal("off by default")
	}
	r.hub.raise(chat.Card{ID: "D-1"})
	one := r.card("D-1")
	if err := r.b.SetCards(false); err != nil {
		t.Fatal(err)
	}
	r.b.Close()
	r.start() // kept over a restart
	if r.b.Status().Cards {
		t.Fatal("on again after a restart")
	}
	r.hub.raise(chat.Card{ID: "D-2"})
	r.read()
	if r.count("D-2") != 0 {
		t.Fatal("a card was sent while off")
	}
	// A card already on the phone is still answered and settled.
	r.tg.Press(standin.From{}, one.ID, "yes")
	r.shows(one.ID, "You answered: yes.")

	if err := r.b.SetCards(true); err != nil {
		t.Fatal(err)
	}
	r.card("D-2")
	r.read()
	if r.count("Go on with D-2?") != 1 || r.count("Go on with D-1?") != 1 {
		t.Fatalf("sent: %+v", r.tg.Sent())
	}

	// A new pairing gets the open cards again.
	if err := r.b.Unpair(); err != nil {
		t.Fatal(err)
	}
	if err := r.b.NewCode(); err != nil {
		t.Fatal(err)
	}
	r.tg.Say(standin.From{Text: r.b.Status().Code})
	waitFor(t, "the card again", func() bool { return r.count("Go on with D-2?") == 2 })
}

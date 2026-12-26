package chat_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram/standin"
)

func (s *hubStub) quoted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.quotes)
}

// words writes to a Lead, as a reply to the message to, and gives the quote
// that went with the words.
func (r *rig) words(to int64, text string) string {
	r.t.Helper()
	n := len(r.hub.quoted())
	r.tg.Say(standin.From{Text: text, ReplyTo: to})
	waitFor(r.t, text, func() bool { return len(r.hub.quoted()) > n })
	return r.hub.quoted()[n]
}

func TestAReplyGoesToTheLeadWithWhatItAnswers(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	paired := r.tg.Sent()[0]
	if got := r.words(paired.ID, "why this?"); got != paired.Text {
		t.Fatalf("quote: %q, want %q", got, paired.Text)
	}
	// A file is quoted by its caption, and a long one by its start.
	r.hub.show("alpha", "f1", "notes.txt", "The notes. "+strings.Repeat("x", 500), []byte("x"))
	waitFor(t, "the file", func() bool { return len(r.files()) == 1 })
	file := r.tg.Sent()[len(r.tg.Sent())-1]
	got := r.words(file.ID, "and this?")
	if !strings.HasPrefix(got, "Alpha") || !strings.Contains(got, "The notes. ") || !strings.HasSuffix(got, "x…") || len([]rune(got)) != 300 {
		t.Fatalf("quote: %d %q", len([]rune(got)), got)
	}
	// His own earlier message is not quoted, nor is anything without a reply.
	own := r.tg.Say(standin.From{Text: "first"})
	waitFor(t, "first", func() bool { return len(r.hub.quoted()) == 3 })
	if got := r.words(own, "again"); got != "" {
		t.Fatalf("his own message is quoted: %q", got)
	}
	if got := r.words(0, "plain"); got != "" {
		t.Fatalf("quote: %q", got)
	}
}

func TestAQuoteStaysWhileTheTeamIsAsked(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.pair()
	paired := r.tg.Sent()[0]
	q := r.reply(paired.ID, "which one is this?")
	has(t, q, "Which team?")
	r.tap(r.last(), "Books")
	r.said("books: which one is this?")
	if got := r.hub.quoted(); !slices.Equal(got, []string{paired.Text}) {
		t.Fatalf("quotes: %q", got)
	}
}

func TestAPictureSentAsAReplyCarriesTheQuote(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	paired := r.tg.Sent()[0]
	m := photo(jpeg, "look")
	m.ReplyTo = paired.ID
	r.tg.Say(m)
	waitFor(t, "the picture", func() bool { return len(r.hub.quoted()) == 1 })
	if got := r.hub.quoted(); got[0] != paired.Text {
		t.Fatalf("quotes: %q", got)
	}
}

func TestAReplyToASettledCardGoesToTheLead(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.pair()
	r.hub.raise(chat.Card{Team: "books", TeamName: "Books", ID: "D-1", Item: "T-1", Question: "Which one?", Words: true})
	card := r.card("Which one?")
	r.hub.close("D-1", "You answered: yes.")
	r.shows(card.ID, "You answered: yes.")

	got := r.reply(card.ID, "no, the other")
	if want := "That card was already settled, so nothing was changed.\nYou answered: yes.\nYour words went to the Lead of Books."; got != want {
		t.Fatalf("the phone: %q", got)
	}
	r.said("books: no, the other")
	want := "Card D-1, already settled.\nWhich one?\nWhat became of it: You answered: yes."
	if q := r.hub.quoted(); !slices.Equal(q, []string{want}) {
		t.Fatalf("quotes: %q", q)
	}
	r.read()
	if a := r.hub.answers(); len(a) != 0 {
		t.Fatalf("the card was answered: %q", a)
	}
}

func TestAReplyToACardSettledJustNowGoesToTheLead(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.hub.raise(chat.Card{Team: "alpha", ID: "D-1", Question: "Merge?"})
	card := r.card("Merge?")
	// It is settled while the answer is on its way.
	r.hub.refuse = map[string]error{"D-1": errors.New("This was already answered.")}
	r.hub.onAnswer = func() { r.hub.close("D-1", "Auto mode answered: Yes") }
	got := r.reply(card.ID, "wait")
	for _, part := range []string{"already settled", "Auto mode answered: Yes", "went to the Lead."} {
		has(t, got, part)
	}
	r.said("alpha: wait")
}

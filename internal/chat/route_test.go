package chat_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram/standin"
)

// last is the newest message on the phone.
func (r *rig) last() standin.Sent { s := r.tg.Sent(); return s[len(s)-1] }

// ask writes words and gives the "Which team?" question back.
func (r *rig) ask(text string) standin.Sent {
	r.t.Helper()
	has(r.t, r.say(text), "Which team?")
	return r.last()
}

// tap presses the button of the team on a question and waits until the
// question says what became of the message.
func (r *rig) tap(q standin.Sent, team string) string {
	r.t.Helper()
	i := slices.Index(q.Labels, team)
	if i < 0 {
		r.t.Fatalf("no button %q: %q", team, q.Labels)
	}
	r.tg.Press(standin.From{}, q.ID, q.Buttons[i])
	var out string
	waitFor(r.t, "the question to be rewritten", func() bool {
		for _, s := range r.tg.Sent() {
			if s.ID == q.ID && len(s.Buttons) == 0 {
				out = s.Text
				return true
			}
		}
		return false
	})
	return out
}

// reply writes words as a reply to a message and gives the answer.
func (r *rig) reply(to int64, text string) string {
	r.t.Helper()
	n := len(r.tg.Sent())
	r.tg.Say(standin.From{Text: text, ReplyTo: to})
	return r.sent(n + 1)[n]
}

// said checks what the Leads got since the last call.
func (r *rig) said(want ...string) {
	r.t.Helper()
	got := r.hub.got()
	if !slices.Equal(got, want) {
		r.t.Fatalf("the Leads got %q, want %q", got, want)
	}
	r.hub.mu.Lock()
	r.hub.said = nil
	r.hub.mu.Unlock()
}

func (s *hubStub) set(teams ...chat.Team) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.teams = teams
}

var (
	shop  = chat.Team{ID: "shop", Name: "Shop"}
	books = chat.Team{ID: "books", Name: "Books"}
)

func TestTheFirstWayThatFitsFindsTheTeam(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.pair()

	// 5: none fits, so the bot asks, and nobody is told before the tap.
	q := r.ask("hello")
	if !slices.Equal(q.Labels, []string{"Shop", "Books"}) || !strings.Contains(q.Text, "hello") {
		t.Fatalf("question: %+v", q)
	}
	r.said()
	has(t, r.tap(q, "Books"), "Sent to Books.", "hello")
	r.said("books: hello")

	// 4: the team he is talking with, for 30 minutes.
	r.forward(29 * time.Minute)
	if got := r.say("again"); got != "Sent to Books." {
		t.Fatalf("got %q", got)
	}
	r.said("books: again")
	r.forward(31 * time.Minute)
	r.ask("later")
	r.said()

	// 2: the name before a colon or a comma, in any case.
	if got := r.say("sHoP: fix the login"); got != "Sent to Shop." {
		t.Fatalf("got %q", got)
	}
	r.say("BOOKS , count them: all")
	r.said("shop: fix the login", "books: count them: all")
	has(t, r.say("shop:"), "after the name")
	r.said()

	// 3: the pinned team wins over the one he is talking with.
	has(t, r.say("/team shop"), "Pinned Shop", "/unpin")
	r.forward(31 * time.Minute)
	r.say("pinned words")
	r.said("shop: pinned words")
	r.say("Books: named")
	r.said("books: named")
	r.say("back to the pin")
	r.said("shop: back to the pin")
	has(t, r.say("/team"), "1. Shop (pinned)", "2. Books")

	// 1: a reply wins over the name and the pin.
	var confirmation int64
	for _, s := range r.tg.Sent() {
		if strings.HasPrefix(s.Text, "Sent to Books.") {
			confirmation = s.ID
		}
	}
	if got := r.reply(confirmation, "Shop: as written"); got != "Sent to Books." {
		t.Fatalf("got %q", got)
	}
	r.said("books: Shop: as written")

	// Unpinned, the team he talked with is next.
	has(t, r.say("/unpin"), "Unpinned")
	has(t, r.say("/unpin"), "No team is pinned")
	r.say("free")
	r.said("books: free")
}

func TestThePinHoldsOverARestart(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.pair()
	r.say("/team shop")
	r.b.Close()
	r.start()
	r.forward(31 * time.Minute)
	r.say("still pinned")
	r.said("shop: still pinned")

	has(t, r.say("/unpin"), "Unpinned")
	r.b.Close()
	r.start()
	r.forward(31 * time.Minute)
	r.ask("free")
	r.said()
}

func TestAReplyToAnyPieceOfATeamsMessageReachesIt(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.hub.stands = map[string]chat.Standing{"shop": {}, "books": {}}
	r.pair()
	replyTo := func(msg standin.Sent) {
		t.Helper()
		r.forward(31 * time.Minute)
		has(t, r.reply(msg.ID, "about that"), "Sent to Books.")
		r.said("books: about that")
		r.say("Shop: elsewhere") // so that only the reply can find Books
		r.said("shop: elsewhere")
	}
	// A Lead's long answer, its last piece.
	r.say("Books: tell me all")
	r.said("books: tell me all")
	n := len(r.tg.Sent())
	r.hub.mu.Lock()
	ref := r.hub.refs[0]
	r.hub.replies["books"] = []chat.Reply{{Ref: ref, Text: strings.Repeat("a long answer\n", 600)}}
	r.hub.mu.Unlock()
	r.hub.Changed()
	r.sent(n + 3)
	has(t, r.tg.Sent()[n].Text, "Books:\n")
	first := r.tg.Sent()[n]
	replyTo(r.last())
	replyTo(first)

	// A report.
	news := news("done")
	news.Team, news.TeamName, news.Phone = "books", "Books", true
	n = len(r.tg.Sent())
	r.hub.tell(news)
	r.sent(n + 1)
	replyTo(r.last())

	// /status in full.
	r.say("/team books")
	has(t, r.say("/status"), "Books\nRunning")
	status := r.last()
	r.say("/unpin")
	replyTo(status)

	// What went wrong with a card.
	r.hub.raise(chat.Card{Team: "books", TeamName: "Books", ID: "C-1", Item: "T-1", Question: "Merge?"})
	waitFor(t, "the card", func() bool { return strings.Contains(r.last().Text, "Merge?") })
	card := r.last()
	r.hub.close("C-1", "You answered: no.")
	n = len(r.tg.Sent())
	r.tg.Say(standin.From{Text: "do it", ReplyTo: card.ID})
	has(t, r.sent(n + 1)[n], "Your words went to the Lead of Books.")
	r.said("books: do it")
	replyTo(r.last())
}

func TestAReplyToACardAnswersOnlyTheCard(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.pair()
	r.hub.raise(chat.Card{Team: "books", TeamName: "Books", ID: "C-1", Item: "T-1", Question: "Which one?", Words: true})
	r.sent(2)
	card := r.last()
	r.tg.Say(standin.From{Text: "Shop: the second", ReplyTo: card.ID})
	waitFor(t, "the answer", func() bool { return len(r.hub.answers()) == 1 })
	if got := r.hub.answers(); !slices.Equal(got, []string{"C-1 other Shop: the second"}) {
		t.Fatalf("answered: %q", got)
	}
	r.read()
	r.said()
	// And he is talking with that team now.
	r.say("and more")
	r.said("books: and more")
}

func TestATaskFindsItsTeamInTheSameWay(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.pair()
	q := r.ask("/task Fix the typo")
	if got := r.hub.madeTasks(); len(got) != 0 {
		t.Fatalf("made before the tap: %q", got)
	}
	has(t, r.tap(q, "Books"), "T-1 is in line for Books.")
	if got := r.say("/task shop: fix the login"); got != "T-2 is in line for Shop." {
		t.Fatalf("got %q", got)
	}
	has(t, r.say("/task Shop:"), "after the name")
	want := []string{"books: Fix the typo", "shop: fix the login"}
	if got := r.hub.madeTasks(); !slices.Equal(got, want) {
		t.Fatalf("tasks: %q", got)
	}
	r.said()
}

func TestAWaitingMessageIsSentOnce(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.pair()
	q := r.ask("once")
	file := filepath.Join(r.home, "chat.json")

	// rig-roll restarts before the tap.
	r.b.Close()
	r.start()
	var then []byte
	r.hub.onSay = func() { then, _ = os.ReadFile(file) }
	r.tap(q, "Shop")
	r.said("shop: once")

	// And after the tap, with the message not yet crossed out. The team
	// takes a ref once.
	r.b.Close()
	r.hub.onSay = nil
	os.WriteFile(file, then, 0o600)
	r.start()
	r.read()
	r.said()

	// A second tap, from a phone that has not heard yet.
	r.tg.Press(standin.From{}, q.ID, q.Buttons[1])
	r.read()
	r.said()
	if acks := r.tg.Acks(); !strings.Contains(acks[len(acks)-1], "dealt with already") {
		t.Fatalf("acks: %q", acks)
	}
}

func TestAWaitingMessageThatCannotBeTakenIsReported(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.pair()
	held, gone, task := r.ask("held words"), r.ask("gone words"), r.ask("/task held task")

	r.hub.mu.Lock()
	r.hub.err = errors.New("The team is held.")
	r.hub.taskErr = r.hub.err
	r.hub.mu.Unlock()
	has(t, r.tap(held, "Shop"), "Not sent to Shop.", "The team is held.")
	has(t, r.tap(task, "Shop"), "not added to Shop.", "The team is held.")

	// Removed, and made again under the same name.
	r.hub.set(chat.Team{ID: "shop", Name: "Shop", Made: "later"}, books)
	r.hub.mu.Lock()
	r.hub.err, r.hub.taskErr = nil, nil
	r.hub.mu.Unlock()
	q := r.ask("for the new shop")
	r.hub.set(books, chat.Team{ID: "c", Name: "Cafe"})
	has(t, r.tap(q, "Shop"), "Not sent", "removed")
	has(t, r.tap(gone, "Shop"), "Not sent", "removed")
	r.said()
	if got := r.hub.madeTasks(); len(got) != 0 {
		t.Fatalf("tasks: %q", got)
	}
}

func TestASecondMessageBeforeTheTapHasItsOwnQuestion(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.pair()
	first, second := r.ask("first"), r.ask("second")
	has(t, first.Text, "first")
	has(t, second.Text, "second")
	has(t, r.tap(second, "Books"), "Sent to Books.", "second")
	// Talking with Books by now does not move the waiting one.
	has(t, r.tap(first, "Shop"), "Sent to Shop.", "first")
	r.said("books: second", "shop: first")

	// At most 20 wait.
	r.forward(31 * time.Minute)
	for range 20 {
		r.ask("more")
	}
	has(t, r.say("too many"), "not sent", "20")
	r.said()
}

func TestAQuestionThatCannotBeRewrittenIsAnsweredAnew(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.pair()
	q := r.ask("hello")
	r.tg.Fail("editMessageText", 400)
	n := len(r.tg.Sent())
	r.tg.Press(standin.From{}, q.ID, q.Buttons[0])
	has(t, r.sent(n + 1)[n], "Sent to Shop.")
	r.said("shop: hello")
}

func TestTeamsWithOneNameAreAskedByTheirID(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	other := chat.Team{ID: "shop-2", Name: "shop"}
	r.hub.set(shop, other, books)
	r.pair()
	q := r.ask("Shop: which of you")
	if !slices.Equal(q.Labels, []string{"Shop (shop)", "shop (shop-2)"}) {
		t.Fatalf("buttons: %q", q.Labels)
	}
	has(t, r.tap(q, "shop (shop-2)"), "Sent to shop (shop-2).")
	r.said("shop-2: which of you")
	n := len(r.tg.Sent())
	r.hub.answer("shop-2", 0, chat.Reply{Text: "Me."})
	if got := r.sent(n + 1)[n]; got != "shop (shop-2):\nMe." {
		t.Fatalf("got %q", got)
	}
	// The name alone pins neither; the number does.
	has(t, r.say("/team shop"), "1. Shop (shop)", "2. shop (shop-2)")
	has(t, r.say("/team 1"), "Pinned Shop (shop)")
}

func TestAPinnedOrRepliedTeamThatWasRemovedIsSaid(t *testing.T) {
	r := newRig(t, "Shop", "Books", "Cafe")
	r.pair()
	if w := r.sent(1)[0]; !strings.Contains(w, "1. Shop") || !strings.Contains(w, "2. Books") {
		t.Fatalf("welcome: %q", w)
	}
	if got := r.say("/team shop"); got != "Pinned Shop: what you write goes to its Lead. /unpin lets it go." {
		t.Fatalf("got %q", got)
	}
	if st := r.b.Status(); st.Team != "Shop" || st.Teams != 3 {
		t.Fatalf("status: %+v", st)
	}
	r.say("Shop: one")
	confirmation := r.last().ID
	r.said("shop: one")
	cafe := chat.Team{ID: "cafe", Name: "Cafe"}
	r.hub.set(books, cafe)

	got := r.reply(confirmation, "two")
	has(t, got, "came from was removed", "Which team?")
	got = r.say("three")
	has(t, got, "pinned was removed", "Which team?")
	if q := r.last(); !slices.Equal(q.Labels, []string{"Books", "Cafe"}) {
		t.Fatalf("buttons: %q", q.Labels)
	}
	if st := r.b.Status(); st.Team != "" {
		t.Fatalf("status: %+v", st)
	}
	// Told once.
	if got = r.say("four"); strings.Contains(got, "removed") {
		t.Fatalf("told twice: %q", got)
	}
	r.said()
}

// old writes chat.json as the version before did: the team chosen, when the
// last message was read, and more.
func (r *rig) old(ago time.Duration, more string) {
	r.t.Helper()
	s := `{"token":"` + token + `","phone":{"chat":1000,"user":1000},"team":"books","seqAt":"` +
		time.Now().Add(-ago).UTC().Format(time.RFC3339) + `"` + more + `}`
	if err := os.WriteFile(filepath.Join(r.home, "chat.json"), []byte(s), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func TestAnOlderChatFileStillLoads(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.b.Close()
	// A message read and not yet handed over, and a piece as a plain string.
	r.old(time.Minute, `,"pending":{"team":"shop","text":"waiting","ref":"old:1"},"out":["an old piece"]`)
	r.start()
	got := r.sent(2)
	r.said("shop: waiting")
	if !slices.Contains(got, "an old piece") || !slices.Contains(got, "Sent to Shop.") {
		t.Fatalf("sent: %q", got)
	}
}

func TestTheTeamChosenBeforeTheUpdateIsTalkedWithAndNotPinned(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	for _, c := range []struct {
		ago  time.Duration
		want string
	}{{time.Minute, "Sent to Books."}, {31 * time.Minute, "Which team?"}} {
		r.b.Close()
		r.old(c.ago, "")
		r.start()
		if st := r.b.Status(); st.Team != "" {
			t.Fatalf("status: %+v", st)
		}
		has(t, r.say("hello"), c.want)
	}
}

func TestOneTeamTakesEverythingAsBefore(t *testing.T) {
	r := newRig(t, "Shop")
	r.pair()
	r.tg.Say(standin.From{Text: "Shop: the whole line"})
	waitFor(t, "the message", func() bool { return len(r.hub.got()) == 1 })
	r.read()
	r.said("shop: Shop: the whole line")
	if got := r.sent(2); len(got) != 2 {
		t.Fatalf("more than the welcome and /help: %q", got)
	}
}

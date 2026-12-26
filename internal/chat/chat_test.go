package chat_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram"
	"rigroll/internal/chat/telegram/standin"
)

const token = "123456789:AAH-abcdefghijklmnopqrstuvwxyz012345"

// hubStub is the teams' side: it takes each ref once, as a team does.
type hubStub struct {
	mu      sync.Mutex
	teams   []chat.Team
	said    []string // "team: text", once per ref
	refs    []string
	quotes  []string // what went with each of said
	replies map[string][]chat.Reply
	subs    chan struct{}
	waits   bool
	err     error
	onSay   func()
	cardStub
	taskStub
	fileStub
	pictureStub
}

func newStub(names ...string) *hubStub {
	s := &hubStub{replies: map[string][]chat.Reply{}, subs: make(chan struct{}, 1)}
	for _, n := range names {
		s.teams = append(s.teams, chat.Team{ID: strings.ToLower(n), Name: n})
	}
	return s
}

func (s *hubStub) ChatTeams() []chat.Team {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.teams)
}

func (s *hubStub) SayOutside(team, text, quote, ref string) (bool, error) {
	if s.onSay != nil {
		s.onSay()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return false, s.err
	}
	if !slices.Contains(s.refs, ref) {
		s.refs = append(s.refs, ref)
		s.said = append(s.said, team+": "+text)
		s.quotes = append(s.quotes, quote)
	}
	return s.waits, nil
}

func (s *hubStub) OutsideReplies(team string) []chat.Reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.before("replies")
	return slices.Clone(s.replies[team])
}

func (s *hubStub) OutsideSent(team, ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replies[team] = slices.DeleteFunc(s.replies[team], func(r chat.Reply) bool { return r.Ref == ref })
	return nil
}

func (s *hubStub) Subscribe() (chan struct{}, func()) { return s.subs, func() {} }
func (s *hubStub) Changed() {
	select {
	case s.subs <- struct{}{}:
	default:
	}
}

// answer is the Lead's answer to the n-th message the team took.
func (s *hubStub) answer(team string, n int, r chat.Reply) {
	s.mu.Lock()
	r.Ref = s.refs[n]
	s.replies[team] = append(s.replies[team], r)
	s.mu.Unlock()
	s.Changed()
}

func (s *hubStub) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.said)
}

type rig struct {
	t    *testing.T
	home string
	tg   *standin.Server
	url  string
	hub  *hubStub
	b    *chat.Bridge
	mu   sync.Mutex
	now  time.Time
	logs []string
	// album is how long the next start waits for the rest of an album.
	album time.Duration
}

func newRig(t *testing.T, teams ...string) *rig {
	t.Helper()
	tg := standin.New()
	ts := httptest.NewServer(tg)
	t.Cleanup(ts.Close)
	r := &rig{t: t, home: t.TempDir(), tg: tg, url: ts.URL, hub: newStub(teams...), now: time.Now(), album: 100 * time.Millisecond}
	r.start()
	return r
}

// start makes a bridge on the home folder, as rig-roll does when it starts.
func (r *rig) start() {
	r.t.Helper()
	b, err := chat.New(chat.Options{Home: r.home, Service: telegram.New(r.url), Teams: r.hub, Retry: 5 * time.Millisecond, Album: r.album,
		Now: func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now },
		Log: func(s string) { r.mu.Lock(); defer r.mu.Unlock(); r.logs = append(r.logs, s) }})
	if err != nil {
		r.t.Fatal(err)
	}
	b.Start()
	r.b = b
	r.t.Cleanup(b.Close)
}

func (r *rig) forward(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = r.now.Add(d)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(25 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// code saves the token and makes a code.
func (r *rig) code() string {
	r.t.Helper()
	if err := r.b.SetToken(context.Background(), token); err != nil {
		r.t.Fatal(err)
	}
	if err := r.b.NewCode(); err != nil {
		r.t.Fatal(err)
	}
	return r.b.Status().Code
}

func (r *rig) pair() {
	r.t.Helper()
	code := r.code()
	r.tg.Say(standin.From{Text: "/start " + code})
	r.sent(1)
}

// sent waits for n messages to the phone and gives their texts.
func (r *rig) sent(n int) []string {
	r.t.Helper()
	waitFor(r.t, fmt.Sprintf("%d messages to the phone", n), func() bool { return len(r.tg.Sent()) >= n })
	var out []string
	for _, s := range r.tg.Sent() {
		out = append(out, s.Text)
	}
	return out
}

// read waits until the bridge has read everything put in the line: it
// answers /help of the paired phone, which comes after it.
func (r *rig) read() {
	r.t.Helper()
	n := len(r.tg.Sent())
	r.tg.Say(standin.From{Text: "/help"})
	waitFor(r.t, "the answer to /help", func() bool {
		s := r.tg.Sent()
		return len(s) > n && strings.Contains(s[len(s)-1].Text, "/team shows")
	})
}

func TestThePhonePairsWithACodeOnce(t *testing.T) {
	r := newRig(t, "Alpha")
	code := r.code()
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if len(code) != 6 {
		t.Fatalf("code %q", code)
	}
	// Words that are no guess cost no try; five guesses end the code.
	r.tg.Say(standin.From{Text: "/start"})
	r.tg.Say(standin.From{Text: "hello"})
	r.tg.Say(standin.From{Text: code, Group: true, Chat: -5})
	for range 5 {
		r.tg.Say(standin.From{Text: wrong})
	}
	waitFor(t, "the code to end", func() bool { return r.b.Status().Spent == "wrong" })
	r.tg.Say(standin.From{Text: code})

	// An old code.
	if err := r.b.NewCode(); err != nil {
		t.Fatal(err)
	}
	old := r.b.Status().Code
	r.forward(11 * time.Minute)
	if st := r.b.Status(); st.Spent != "old" || st.Code != "" {
		t.Fatalf("status: %+v", st)
	}
	r.tg.Say(standin.From{Text: old})
	// How to pair, and twice that a code did not work, a minute apart.
	r.sent(3)

	// A good one, sent as the bare digits.
	if err := r.b.NewCode(); err != nil {
		t.Fatal(err)
	}
	code = r.b.Status().Code
	r.tg.Say(standin.From{Text: code})
	got := r.sent(4)
	if len(got) != 4 || !strings.Contains(got[3], "is paired") || !strings.Contains(got[3], "Alpha") {
		t.Fatalf("sent: %q", got)
	}
	st := r.b.Status()
	if !st.Paired || st.Phone != "Ann" || st.Team != "Alpha" || st.Code != "" {
		t.Fatalf("status: %+v", st)
	}
	if err := r.b.NewCode(); err == nil {
		t.Fatal("a second code while a phone is paired")
	}
	// The used code from another phone, a stranger, a group of the owner's:
	// no answer, and no Lead is told.
	r.tg.Say(standin.From{Text: code, User: 7})
	r.tg.Say(standin.From{Text: "hello", User: 7})
	r.tg.Say(standin.From{Text: "/team", User: 7})
	r.tg.Say(standin.From{Text: "hello", Group: true, Chat: -5})
	r.read()
	if n := len(r.tg.Sent()); n != 5 {
		t.Fatalf("sent: %+v", r.tg.Sent())
	}
	if said := r.hub.got(); len(said) != 0 {
		t.Fatalf("a Lead was told: %q", said)
	}
	// Unpaired, the phone is told how to pair, and no Lead is told.
	if err := r.b.Unpair(); err != nil {
		t.Fatal(err)
	}
	r.tg.Say(standin.From{Text: "are you there"})
	if got := r.sent(6); !strings.Contains(got[5], "not paired") {
		t.Fatalf("sent: %q", got)
	}
	r.pair2(7)
	if said := r.hub.got(); len(said) != 0 {
		t.Fatalf("a Lead was told: %q", said)
	}
}

// pair2 pairs again and checks that nothing but the welcome was sent since.
func (r *rig) pair2(n int) {
	r.t.Helper()
	if err := r.b.NewCode(); err != nil {
		r.t.Fatal(err)
	}
	r.tg.Say(standin.From{Text: r.b.Status().Code})
	if got := r.sent(n); len(got) != n || !strings.Contains(got[n-1], "paired") {
		r.t.Fatalf("sent: %q", got)
	}
}

func TestEachMessageArrivesOnce(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.tg.Say(standin.From{Text: "one"})
	waitFor(t, "one", func() bool { return len(r.hub.got()) == 1 })

	// The connection is lost while Telegram answers: the message stays
	// there and comes on the next try.
	r.tg.Fail("getUpdates", 0)
	r.tg.Say(standin.From{Text: "two"})
	waitFor(t, "two", func() bool { return len(r.hub.got()) == 2 })

	// rig-roll stops with the message read and not yet handed over, or
	// handed over and not yet crossed out: chat.json as it was at that
	// moment is put back before the next start.
	file := filepath.Join(r.home, "chat.json")
	var then []byte
	r.hub.onSay = func() { then, _ = os.ReadFile(file) }
	r.tg.Say(standin.From{Text: "three"})
	waitFor(t, "three", func() bool { return len(r.hub.got()) == 3 })
	r.b.Close()
	r.hub.onSay = nil
	if !strings.Contains(string(then), `"pending"`) {
		t.Fatalf("not saved before it was handed over: %s", then)
	}
	// Not yet handed over: the team does not know it.
	r.hub.mu.Lock()
	r.hub.said, r.hub.refs = r.hub.said[:2], r.hub.refs[:2]
	r.hub.mu.Unlock()
	os.WriteFile(file, then, 0o600)
	r.tg.Say(standin.From{Text: "four"}) // while rig-roll is down
	r.start()
	waitFor(t, "four", func() bool { return len(r.hub.got()) >= 4 })
	r.read()
	// Handed over already: the team takes it once.
	r.b.Close()
	os.WriteFile(file, then, 0o600)
	r.start()
	r.read()
	want := []string{"alpha: one", "alpha: two", "alpha: three", "alpha: four"}
	if got := r.hub.got(); !slices.Equal(got, want) {
		t.Fatalf("said: %q", got)
	}
}

func TestAMessageNotSavedIsNotConfirmed(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	r := newRig(t, "Alpha")
	r.pair()
	r.read()
	os.Chmod(r.home, 0o500)
	defer os.Chmod(r.home, 0o700)
	r.tg.Say(standin.From{Text: "keep me"})
	waitFor(t, "the problem", func() bool { return strings.Contains(r.b.Status().Problem, "could not save") })
	if said := r.hub.got(); len(said) != 0 {
		t.Fatalf("handed over unsaved: %q", said)
	}
	os.Chmod(r.home, 0o700)
	waitFor(t, "the message", func() bool { return len(r.hub.got()) == 1 })
}

func TestAfterSixIdleDaysNoPlaceIsAskedFor(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.read()
	// Telegram numbers anew after a week: a lower number than the last.
	r.b.Close()
	fresh := standin.New()
	ts := httptest.NewServer(fresh)
	t.Cleanup(ts.Close)
	r.tg, r.url = fresh, ts.URL
	r.forward(7 * 24 * time.Hour)
	r.start()
	fresh.Say(standin.From{Text: "after the holiday"})
	waitFor(t, "the message", func() bool { return len(r.hub.got()) == 1 })
}

func TestTheOwnerSeesAndSwitchesTeams(t *testing.T) {
	r := newRig(t, "Alpha", "Beta")
	r.pair()
	if w := r.sent(1)[0]; !strings.Contains(w, "1. Alpha") || !strings.Contains(w, "2. Beta") {
		t.Fatalf("welcome: %q", w)
	}
	has(t, r.say("which?"), "Which team?")
	if got := r.say("/team 2"); got != "Pinned Beta: what you write goes to its Lead. /unpin lets it go." {
		t.Fatalf("sent: %q", got)
	}
	has(t, r.say("/team"), "2. Beta (pinned)")
	if st := r.b.Status(); st.Team != "Beta" || st.Teams != 2 {
		t.Fatalf("status: %+v", st)
	}
	if got := r.say("hi"); got != "Sent to Beta." {
		t.Fatalf("sent: %q", got)
	}
	r.hub.answer("beta", 0, chat.Reply{Text: "Hello."})
	if got := r.sent(6)[5]; got != "Beta:\nHello." {
		t.Fatalf("sent: %q", got)
	}
	// The pinned team goes.
	r.hub.mu.Lock()
	r.hub.teams = []chat.Team{{ID: "alpha", Name: "Alpha"}, {ID: "c", Name: "Gamma"}}
	r.hub.mu.Unlock()
	has(t, r.say("still there?"), "pinned was removed", "Which team?")
	if q := r.tg.Sent()[len(r.tg.Sent())-1]; !slices.Equal(q.Labels, []string{"Alpha", "Gamma"}) {
		t.Fatalf("buttons: %q", q.Labels)
	}
	if n := len(r.hub.got()); n != 1 {
		t.Fatalf("a Lead was told: %q", r.hub.got())
	}
}

func TestOneTeamLeftAfterTheChosenOneGoes(t *testing.T) {
	for _, next := range []string{"hi again", "/team"} {
		r := newRig(t, "Alpha", "Beta")
		r.pair()
		r.tg.Say(standin.From{Text: "/team 2"})
		r.sent(2)
		r.hub.mu.Lock()
		r.hub.teams = []chat.Team{{ID: "alpha", Name: "Alpha"}}
		r.hub.mu.Unlock()
		if next != "/team" {
			r.tg.Say(standin.From{Text: "still there?"})
			if got := r.sent(3)[2]; !strings.Contains(got, "is gone") {
				t.Fatalf("sent: %q", got)
			}
		} else {
			r.tg.Say(standin.From{Text: next})
			r.sent(3)
		}
		if st := r.b.Status(); st.Team != "Alpha" {
			t.Fatalf("after %q: %+v", next, st)
		}
		r.tg.Say(standin.From{Text: "hello"})
		waitFor(t, "the message", func() bool { return len(r.hub.got()) == 1 })
		if got := r.hub.got()[0]; !strings.Contains(got, "hello") || !strings.Contains(got, "alpha") {
			t.Fatalf("got: %q", got)
		}
	}
}

func TestNoticesAndTheLeadsAnswer(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.tg.Say(standin.From{Photo: true})
	if got := r.sent(2)[1]; !strings.Contains(got, "only text and pictures") {
		t.Fatalf("sent: %q", got)
	}
	r.hub.waits = true
	r.tg.Say(standin.From{Text: "a"})
	if got := r.sent(3)[2]; !strings.Contains(got, "busy") {
		t.Fatalf("sent: %q", got)
	}
	r.hub.waits = false
	r.hub.answer("alpha", 0, chat.Reply{Failed: true})
	if got := r.sent(4)[3]; !strings.Contains(got, "gave no answer") {
		t.Fatalf("sent: %q", got)
	}
	r.tg.Say(standin.From{Text: "b"})
	waitFor(t, "b", func() bool { return len(r.hub.got()) == 2 })
	r.hub.answer("alpha", 1, chat.Reply{Stopped: true})
	if got := r.sent(5)[4]; !strings.Contains(got, "stopped") {
		t.Fatalf("sent: %q", got)
	}

	// A long answer goes whole and in order, past a lost connection and a
	// wait Telegram asks for.
	var long strings.Builder
	for i := range 900 {
		fmt.Fprintf(&long, "line %d 🙂\n", i)
	}
	r.tg.Say(standin.From{Text: "c"})
	waitFor(t, "c", func() bool { return len(r.hub.got()) == 3 })
	r.tg.Fail("sendMessage", 0)
	r.tg.Fail("sendMessage", 429)
	r.tg.Fail("sendMessage", 500)
	r.hub.answer("alpha", 2, chat.Reply{Text: long.String()})
	waitFor(t, "the whole answer", func() bool {
		s := r.tg.Sent()
		return len(s) > 5 && strings.HasSuffix(s[len(s)-1].Text, "line 899 🙂")
	})
	var whole string
	for _, s := range r.tg.Sent()[5:] {
		if n := len(utf16.Encode([]rune(s.Text))); n > 4096 {
			t.Fatalf("a piece of %d", n)
		}
		whole += s.Text
	}
	if whole != strings.TrimSpace(long.String()) {
		t.Fatalf("pieces do not make the answer: %d and %d bytes", len(whole), long.Len())
	}

	// A team that cannot take it.
	n := len(r.tg.Sent())
	r.hub.err = fmt.Errorf("the factory is stopping")
	r.tg.Say(standin.From{Text: "d"})
	if got := r.sent(n + 1)[n]; !strings.Contains(got, "could not take your message") {
		t.Fatalf("sent: %q", got)
	}
}

func TestProblemsAreSaidInPlainWordsAndHoldNoToken(t *testing.T) {
	r := newRig(t, "Alpha")
	ctx := context.Background()
	secret := "AAsecretsecretsecretsecretsecret"
	said := []string{}
	for _, tok := range []string{"nonsense", "401000:" + secret, "1234:short"} {
		err := r.b.SetToken(ctx, tok)
		if err == nil {
			t.Fatalf("%q was taken", tok)
		}
		said = append(said, err.Error())
	}
	r.tg.Fail("getMe", 0)
	if err := r.b.SetToken(ctx, "555000:"+secret); err == nil || !strings.Contains(err.Error(), "cannot be reached") {
		t.Fatalf("no connection: %v", err)
	} else {
		said = append(said, err.Error())
	}
	if r.b.Status().Set {
		t.Fatal("a refused token was kept")
	}

	// Another program reads the bot.
	if err := r.b.SetToken(ctx, "409000:"+secret); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the problem", func() bool { return strings.Contains(r.b.Status().Problem, "second rig-roll") })
	said = append(said, r.b.Status().Problem)

	// Refused after it was saved.
	if err := r.b.SetToken(ctx, "555000:"+secret); err != nil {
		t.Fatal(err)
	}
	r.tg.Fail("getUpdates", 401)
	r.tg.Say(standin.From{Text: "x"})
	waitFor(t, "the refusal", func() bool { return strings.Contains(r.b.Status().Problem, "refuses this bot's token") })

	st := r.b.Status()
	r.mu.Lock()
	all := fmt.Sprintf("%+v %v %v", st, said, r.logs)
	r.mu.Unlock()
	if strings.Contains(all, secret) {
		t.Fatalf("the token shows: %s", all)
	}
	info, err := os.Stat(filepath.Join(r.home, "chat.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("chat.json: %v, %v", info.Mode(), err)
	}
	if err := r.b.RemoveToken(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(r.home, "chat.json")); strings.Contains(string(b), secret) {
		t.Fatalf("a removed token stays: %s", b)
	}
}

func TestTwoRigRollsOnOneBot(t *testing.T) {
	r := newRig(t, "Alpha")
	if err := r.b.SetToken(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	other := &rig{t: t, home: t.TempDir(), tg: r.tg, url: r.url, hub: newStub("Alpha"), now: time.Now()}
	other.start()
	if err := other.b.SetToken(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both to see it", func() bool { return r.b.Status().Problem != "" || other.b.Status().Problem != "" })
}

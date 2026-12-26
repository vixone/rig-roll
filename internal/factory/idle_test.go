package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

// sent is one prompt a fake Pi was given: the session it was on and the
// words.
type sent struct{ sess, text string }

// promptsOn is every prompt sent on a session line starting with prefix,
// in order, and whether anything was steered into a running turn there.
func promptsOn(t *testing.T, log, prefix string) (out []sent, steered bool) {
	t.Helper()
	b, _ := os.ReadFile(log)
	for _, line := range strings.Split(string(b), "\n") {
		sess, raw, ok := strings.Cut(line, " ")
		if !ok || sess != prefix && !strings.HasPrefix(sess, prefix+".") {
			continue
		}
		var c struct{ Type, Message string }
		if json.Unmarshal([]byte(raw), &c) != nil {
			continue
		}
		switch c.Type {
		case "prompt":
			out = append(out, sent{sess, c.Message})
		case "steer", "follow_up":
			steered = true
		}
	}
	return out, steered
}

func handovers(list []sent) int {
	n := 0
	for _, p := range list {
		if p.text == HandoverPrompt {
			n++
		}
	}
	return n
}

// setHandover sets every member's fresh-start limit; the fake reports 1,000
// tokens more per turn, starting from 2,000 after the first.
func setHandover(t *testing.T, f *Factory, at int) {
	t.Helper()
	for _, m := range f.Members() {
		freshAt(t, f, m.Name, at)
	}
}

func sessionOf(f *Factory, role string) string {
	for _, m := range f.Members() {
		if m.Name == role {
			return m.Session
		}
	}
	return ""
}

// hookIdleNote sets beforeIdleNote for the test.
func hookIdleNote(t *testing.T, hook func(m *Member)) {
	old := beforeIdleNote
	beforeIdleNote = hook
	t.Cleanup(func() { beforeIdleNote = old })
}

// quiet waits a while and fails when a handover prompt was sent on the
// session line.
func quiet(t *testing.T, log, sess string, want int) {
	t.Helper()
	time.Sleep(700 * time.Millisecond)
	if p, _ := promptsOn(t, log, sess); handovers(p) != want {
		t.Fatalf("%d handover prompts, want %d: %+v", handovers(p), want, p)
	}
}

const noteReply = "Handover: the idle note."

func TestALeadTurnOverTheLimitStartsFreshInIdleTime(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply, DelayMs: 300},
		pitest.Rule{Match: "lead words", Reply: "The Lead answers."})
	f := open(t, dir)
	setHandover(t, f, 1500)
	got := make(chan string, 1)
	var mu sync.Mutex
	var before []sent
	delivered := false
	hookIdleNote(t, func(m *Member) {
		// The reply reaches its waiter before the note is asked for.
		select {
		case r := <-got:
			mu.Lock()
			delivered = r == "The Lead answers."
			mu.Unlock()
		case <-time.After(5 * time.Second):
		}
		mu.Lock()
		before, _ = promptsOn(t, log, "test-lead")
		mu.Unlock()
	})
	start := time.Now()
	reply, _, err := f.leadTurn("", "check", "lead words", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	got <- reply
	waitFor(t, "the fresh session", func() bool { return sessionOf(f, "lead") == "test-lead.1" })
	t.Logf("turn and handover note took %v on the fake", time.Since(start))
	mu.Lock()
	if !delivered || handovers(before) != 0 {
		t.Fatalf("delivered %v; prompts before the note %+v", delivered, before)
	}
	mu.Unlock()
	p, steered := promptsOn(t, log, "test-lead")
	if steered || len(p) != 2 || !strings.Contains(p[0].text, "lead words") || p[1].text != HandoverPrompt {
		t.Fatalf("prompts %+v (steered %v)", p, steered)
	}
	if q := leadQueue(f); len(q) != 0 {
		t.Fatalf("a turn was queued: %+v", q)
	}
	f.mu.Lock()
	h := f.st.Sessions["test-lead"].Handover
	f.mu.Unlock()
	if h != noteReply {
		t.Fatalf("handover %q", h)
	}
	if !hasNote(f, "lead", "while idle because its context passed its limit") {
		t.Fatal("the chat does not say why")
	}
	quiet(t, log, "test-lead", 1)
}

func hasNote(f *Factory, role, words string) bool {
	for _, e := range f.Since(0) {
		if e.Member == role && e.Kind == "note" && strings.Contains(e.Text, words) {
			return true
		}
	}
	return false
}

func TestAMembersOwnChatStartsFreshInIdleTime(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply},
		pitest.Rule{Match: "builder words", Reply: "The builder answers."})
	f := open(t, dir)
	setHandover(t, f, 1500)
	var mu sync.Mutex
	answered, early := false, -1
	hookIdleNote(t, func(m *Member) {
		mu.Lock()
		defer mu.Unlock()
		for _, e := range f.Since(0) {
			if e.Member == "builder" && e.Kind == "text" && strings.Contains(e.Text, "The builder answers.") {
				answered = true
			}
		}
		p, _ := promptsOn(t, log, "test-builder")
		early = handovers(p)
	})
	if _, err := f.Say("builder", "builder words", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the fresh session", func() bool { return sessionOf(f, "builder") == "test-builder.1" })
	mu.Lock()
	if !answered || early != 0 {
		t.Fatalf("answered %v before the note; %d handover prompts already", answered, early)
	}
	mu.Unlock()
	p, steered := promptsOn(t, log, "test-builder")
	if steered || len(p) != 2 || p[1].text != HandoverPrompt {
		t.Fatalf("prompts %+v", p)
	}
	quiet(t, log, "test-builder", 1)
}

func TestATurnUnderTheLimitIsFollowedByNothing(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply})
	f := open(t, dir)
	setHandover(t, f, 100000)
	if _, _, err := f.leadTurn("", "check", "lead words", nil, false); err != nil {
		t.Fatal(err)
	}
	f.Say("builder", "builder words", "")
	waitFor(t, "the builder's answer", func() bool { p, _ := promptsOn(t, log, "test-builder"); return len(p) == 1 })
	quiet(t, log, "test-lead", 0)
	quiet(t, log, "test-builder", 0)
	if sessionOf(f, "lead") != "test-lead" {
		t.Fatalf("lead session %q", sessionOf(f, "lead"))
	}
}

// Reading the context size after a turn is no stage: a rebuild does not
// wait for it, and the copy does not count as busy (T-128: the drain test
// counted the Lead's stats read after its size turn as a second stage).
func TestTheStatsReadAfterATurnIsNoStage(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply})
	f := open(t, dir)
	setHandover(t, f, 100000)
	type seen struct {
		stages int
		busy   []string
	}
	got := make(chan seen, 1)
	old := afterIdleStats
	afterIdleStats = func(m *Member) {
		if m.Name == "lead" {
			select {
			case got <- seen{f.DrainStages(), f.Busy()}:
			default:
			}
		}
	}
	t.Cleanup(func() { afterIdleStats = old })
	if _, _, err := f.leadTurn("", "check", "lead words", nil, false); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-got:
		if s.stages != 0 || len(s.busy) != 0 {
			t.Fatalf("while the stats are read: drain waits for %d stages, busy %v", s.stages, s.busy)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no stats read after the turn")
	}
}

func TestNoIdleFreshStartWhenTheLimitIsOff(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply})
	f := open(t, dir)
	setHandover(t, f, 0)
	for i := 0; i < 3; i++ {
		if _, _, err := f.leadTurn("", "check", "lead words", nil, false); err != nil {
			t.Fatal(err)
		}
	}
	quiet(t, log, "test-lead", 0)
}

// A Lead turn and an owner's message to a member that come in while the
// note is written wait for it, and run on the fresh session.
func TestATurnDuringTheNoteRunsOnTheFreshSession(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply, DelayMs: 1200})
	f := open(t, dir)
	setHandover(t, f, 1500)
	f.TellLead("first words")
	f.Say("builder", "first builder words", "")
	waitFor(t, "both notes under way", func() bool {
		a, _ := promptsOn(t, log, "test-lead")
		b, _ := promptsOn(t, log, "test-builder")
		return handovers(a) == 1 && handovers(b) == 1
	})
	start := time.Now()
	// No second fresh start: the later turns end under the limit.
	setHandover(t, f, 0)
	f.TellLead("second words")
	if _, err := f.Say("builder", "second builder words", ""); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"test-lead", "test-builder"} {
		waitFor(t, line+" second turn", func() bool {
			p, _ := promptsOn(t, log, line)
			return len(p) == 3
		})
		p, steered := promptsOn(t, log, line)
		if steered || p[1].text != HandoverPrompt || !strings.Contains(p[2].text, "second") || p[2].sess != line+".1" {
			t.Fatalf("%s prompts %+v (steered %v)", line, p, steered)
		}
		f.mu.Lock()
		s := f.st.Sessions[line]
		f.mu.Unlock()
		if s.ID != line+".1" || s.Handover != noteReply {
			t.Fatalf("%s session %+v", line, s)
		}
	}
	t.Logf("the later turns waited %v for the note (the fake takes 1.2 s)", time.Since(start))
}

func TestNoIdleFreshStartWhileTheDailyLimitHolds(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply})
	f := open(t, dir)
	setHandover(t, f, 1500)
	hookIdleNote(t, func(m *Member) {})
	f.mu.Lock()
	one := 1.0
	f.st.Config.SpendLimit = &one
	f.st.Spend[today()] = 5
	f.mu.Unlock()
	if _, _, err := f.leadTurn("", "check", "lead words", nil, false); err != nil {
		t.Fatal(err)
	}
	quiet(t, log, "test-lead", 0)
}

func TestNoIdleFreshStartOnceADrainBegan(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply})
	f := open(t, dir)
	setHandover(t, f, 1500)
	f.SetDrain(true)
	if _, _, err := f.leadTurn("", "check", "lead words", nil, false); err != nil {
		t.Fatal(err)
	}
	quiet(t, log, "test-lead", 0)
	// After the drain the next turn starts fresh first, as before.
	f.SetDrain(false)
	if _, _, err := f.leadTurn("", "check", "more words", nil, false); err != nil {
		t.Fatal(err)
	}
	p, _ := promptsOn(t, log, "test-lead")
	if len(p) < 3 || p[1].text != HandoverPrompt || p[2].sess != "test-lead.1" {
		t.Fatalf("prompts %+v", p)
	}
}

// A rebuild that begins while the note is written waits for it.
func TestARebuildWaitsForANoteUnderWay(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply, DelayMs: 1500})
	f := open(t, dir)
	setHandover(t, f, 1500)
	go f.leadTurn("", "check", "lead words", nil, false)
	waitFor(t, "the note under way", func() bool { p, _ := promptsOn(t, log, "test-lead"); return handovers(p) == 1 })
	f.SetDrain(true)
	if n := f.DrainStages(); n == 0 {
		t.Fatal("the drain does not wait for the note")
	}
	if b := f.Busy(); len(b) == 0 {
		t.Fatal("the hub sees no one working")
	}
	waitFor(t, "the fresh session", func() bool { return sessionOf(f, "lead") == "test-lead.1" })
	waitFor(t, "the drain free", func() bool { return f.DrainStages() == 0 && len(f.Busy()) == 0 })
}

// A note that fails keeps the old session; it is not tried again in idle
// time, only once more before the next turn.
func TestAFailedIdleNoteIsTriedBeforeTheNextTurn(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "fresh session", Fail: "overloaded", Once: true},
		pitest.Rule{Match: "fresh session", Reply: noteReply})
	f := open(t, dir)
	setHandover(t, f, 1500)
	if _, _, err := f.leadTurn("", "check", "lead words", nil, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the failed note", func() bool { return hasNote(f, "lead", "The handover note failed, so the session was kept") })
	quiet(t, log, "test-lead", 1)
	if s := sessionOf(f, "lead"); s != "test-lead" {
		t.Fatalf("session %q", s)
	}
	if _, _, err := f.leadTurn("", "check", "more words", nil, false); err != nil {
		t.Fatal(err)
	}
	p, _ := promptsOn(t, log, "test-lead")
	if len(p) < 4 || p[2].text != HandoverPrompt || !strings.Contains(p[3].text, "more words") || p[3].sess != "test-lead.1" {
		t.Fatalf("prompts %+v", p)
	}
}

// Nothing is written at start-up. The size is kept with the session, so one
// over the limit starts fresh before its first turn, not after it (T-284).
func TestNoHandoverAtStartUp(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply})
	f := open(t, dir)
	setHandover(t, f, 100000)
	for i := 0; i < 3; i++ {
		if _, _, err := f.leadTurn("", "check", "lead words", nil, false); err != nil {
			t.Fatal(err)
		}
	}
	f.Close()
	// The saved session is now past the limit. Set in the file, after the
	// close: a running factory could still write its idle note.
	f.mu.Lock()
	at := 1500
	f.st.Members["lead"].HandoverAt = &at
	err := store.WriteJSON(filepath.Join(f.dir, "state.json"), f.st)
	f.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	f = open(t, dir)
	setHandover(t, f, 1500) // the saved session is past the limit; set here, so no note goes before the restart
	quiet(t, log, "test-lead", 0)
	if _, _, err := f.leadTurn("", "check", "first after restart", nil, false); err != nil {
		t.Fatal(err)
	}
	p, _ := promptsOn(t, log, "test-lead")
	if len(p) < 5 || p[3].text != HandoverPrompt || p[3].sess != "test-lead" ||
		!strings.Contains(p[4].text, "first after restart") || p[4].sess != "test-lead.1" {
		t.Fatalf("prompts %+v", p)
	}
}

package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

// The rules of the messages in mail.json (mail.go): one go on, none where
// rig-roll goes on itself, held after three tries, Stop for good, and the
// Lead's turn whose Pi ended.

// linesWith counts the messages in the sessions that hold s.
func linesWith(dir, s string) (n int) {
	for _, l := range userLines(dir) {
		if strings.Contains(l, s) {
			n++
		}
	}
	return n
}

func boxLen(f *Factory) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.box.Mail)
}

func say(t *testing.T, f *Factory, to, text string) {
	t.Helper()
	if _, err := f.Say(to, text, ""); err != nil {
		t.Fatalf("send %q to %s: %v", text, to, err)
	}
}

func feedErrors(f *Factory, s string) (n int) {
	for _, e := range errorsInFeed(f) {
		if strings.Contains(e, s) {
			n++
		}
	}
	return n
}

func oneBuilder(t *testing.T, rules ...pitest.Rule) string {
	t.Helper()
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t, append(rules, pitest.Rule{Reply: "ok"})...)
	return dir
}

// A go on that is cut again is not said again.
func TestAGoOnIsSaidOnce(t *testing.T) {
	dir := oneBuilder(t, pitest.Rule{Match: mailGoOnWords, Exit: true}, pitest.Rule{Match: "boom", Exit: true})
	f := open(t, dir)
	say(t, f, "builder", "boom")
	waitFor(t, "the go on, and it gone", func() bool { return linesWith(dir, mailGoOnWords) == 1 && boxLen(f) == 0 })
	time.Sleep(600 * time.Millisecond)
	if goOns, sent := linesWith(dir, mailGoOnWords), linesWith(dir, "boom"); goOns != 1 || sent != 1 {
		t.Fatalf("go on %d times, the message %d times:\n%q", goOns, sent, userLines(dir))
	}
}

func TestACutMessageAndTheSessionItWasCutIn(t *testing.T) {
	f := open(t, oneBuilder(t))
	f.mu.Lock()
	defer f.mu.Unlock()
	chat, task := f.chatSession("builder"), f.conversationSession("builder", "T-1")
	f.st.Sessions[chat] = &SessionState{ID: chat}
	f.items["T-1"] = &Item{ID: "T-1", Run: &Run{Stage: "build", Fresh: true}}
	defer delete(f.items, "T-1")
	add := func(session, was string) *mail {
		f.box.Seq++
		e := &mail{ID: "W-9", To: "builder", Copy: "builder-1", Session: session, SessionID: was, Text: "the words", Mark: newMark(), Phase: mailHanded}
		f.box.Mail = append(f.box.Mail, e)
		return e
	}
	cut := func(e *mail) bool { f.cutMail(e); return slices.Contains(f.box.Mail, e) }

	first := add(chat, chat)
	if !cut(first) || !first.GoOn || first.Phase != mailWaiting || strings.Contains(first.Text, "the words") {
		t.Fatalf("a cut message is %+v", first)
	}
	if cut(add(chat, chat)) {
		t.Error("a second go on for one session")
	}
	if cut(first) {
		t.Error("the go on was said again")
	}
	if e := add(chat, "an older session"); !cut(e) || !strings.Contains(e.Text, "the words") {
		t.Errorf("in a new session the go on is %q", e.Text)
	}
	f.box.Mail = nil
	if cut(add(task, task)) {
		t.Error("a go on where a stage asks again")
	}
	f.st.Pause = &Pause{Chats: []string{"builder-1"}}
	if cut(add(chat, chat)) {
		t.Error("a go on where Resume goes on")
	}
	f.st.Pause = nil

	// A Pi that may not start is not a try.
	m := f.member("builder")
	e := add(chat, "")
	f.mailFailed(e, m, &signInError{text: "not signed in"})
	f.st.Held = true
	f.mailFailed(e, m, f.errHeld())
	f.st.Held = false
	if e.Tries != 0 || e.Phase != mailWaiting {
		t.Errorf("after a sign-in and a held team: %d tries, %s", e.Tries, e.Phase)
	}
	f.box.Mail = nil
}

// No go on for a message put into a stage's turn that the stage asks again.
func TestNoGoOnWhereAStageGoesOn(t *testing.T) {
	gate := pitest.NewGate(t)
	dir := oneBuilder(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built.", Until: gate.File})
	f := open(t, dir)
	say(t, f, "lead", "Make alpha")
	waitFor(t, "the builder on its stage", func() bool { return linesWith(dir, `Stage "build"`) == 1 })
	say(t, f, "builder-1", "steered words")
	f.Close()
	// Pi writes a steer into the session when it reads it; the stand-in only
	// when the turn is over, so the line is written here.
	var box mailbox
	if _, err := store.ReadJSON(filepath.Join(dir, ".rig-roll", "mail.json"), &box); err != nil || len(box.Mail) != 1 {
		t.Fatalf("the steered message is not saved: %v %d", err, len(box.Mail))
	}
	e := box.Mail[0]
	line := `{"type":"message","timestamp":"2030-01-01T00:00:00Z","message":{"role":"user","content":[{"type":"text","text":"steered words\n\n[` + e.Mark + `]"}]}}` + "\n"
	if err := store.Append(filepath.Join(dir, ".rig-roll", "sessions", "x_"+e.SessionID+".jsonl"), json.RawMessage(strings.TrimSpace(line))); err != nil {
		t.Fatal(err)
	}
	gate.Open()
	f = open(t, dir)
	waitFor(t, "the stage to be asked again", func() bool { return linesWith(dir, interrupted) == 1 && boxLen(f) == 0 })
	if n := linesWith(dir, mailGoOnWords); n != 0 {
		t.Fatalf("go on %d times:\n%q", n, userLines(dir))
	}
}

func TestAMessageThatFailsThreeTimesIsSetAside(t *testing.T) {
	was := mailPause
	mailPause = 10 * time.Millisecond
	t.Cleanup(func() { mailPause = was })
	dir := oneBuilder(t)
	broken, script := filepath.Join(t.TempDir(), "broken"), filepath.Join(t.TempDir(), "pi")
	os.WriteFile(script, []byte("#!/bin/sh\ncase \"$*\" in *builder-1.prompt.md*) [ -e '"+broken+"' ] && exit 1;; esac\nexec "+os.Getenv("RIGROLL_PI")+" \"$@\"\n"), 0o755)
	t.Setenv("RIGROLL_PI", script)
	os.WriteFile(broken, nil, 0o644)
	f := open(t, dir)
	if _, err := f.MessageMember("analyst", "builder", "first words", "", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "it to be set aside and the sender told", func() bool {
		return feedErrors(f, "set aside") > 0 && linesWith(dir, "set aside") == 1
	})
	os.Remove(broken)
	f.mu.Lock()
	delete(f.fails, "builder") // the wait after failed starts is not tested here
	f.mu.Unlock()
	f.wakeScale()
	say(t, f, "builder", "later words")
	waitFor(t, "the later message", func() bool { return linesWith(dir, "later words") == 1 })
	time.Sleep(600 * time.Millisecond)
	f.mu.Lock()
	held := len(f.box.Mail) == 1 && f.box.Mail[0].Phase == mailHeld
	f.mu.Unlock()
	// The sender's note quotes it; the builder was never given it.
	if !held || feedErrors(f, "set aside") != 1 || linesWith(dir, "first words") != 1 {
		t.Fatalf("held %v, told %d times:\n%q", held, feedErrors(f, "set aside"), userLines(dir))
	}
}

func TestWhatStopDroppedStaysDropped(t *testing.T) {
	gate := pitest.NewGate(t)
	dir := oneBuilder(t, pitest.Rule{Match: "GATE", Until: gate.File, Reply: "ok"})
	f := open(t, dir)
	say(t, f, "builder", "GATE")
	waitFor(t, "the turn", func() bool { return linesWith(dir, "GATE") == 1 })
	say(t, f, "builder", "dropped words")
	if err := f.Stop("builder"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	gate.Open()
	f = open(t, dir)
	say(t, f, "builder", "later words")
	waitFor(t, "the later message", func() bool { return linesWith(dir, "later words") == 1 && boxLen(f) == 0 })
	if linesWith(dir, "dropped words")+linesWith(dir, mailGoOnWords) != 0 {
		t.Fatalf("what Stop dropped came back:\n%q", userLines(dir))
	}
}

func TestAMessageThatCannotBeSavedIsNotSent(t *testing.T) {
	dir := oneBuilder(t)
	f := open(t, dir)
	path := filepath.Join(dir, ".rig-roll", "mail.json")
	if err := os.MkdirAll(filepath.Join(path, "in the way"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Say("builder", "lost words", ""); err == nil || !strings.Contains(err.Error(), "could not be saved") {
		t.Fatalf("the sender reads %v", err)
	}
	if boxLen(f) != 0 {
		t.Fatal("it is still in line")
	}
}

// A turn of the Lead whose Pi ended is given again, three times at most.
func TestALeadTurnWhosePiEndedIsTriedAgain(t *testing.T) {
	dir := oneBuilder(t, pitest.Rule{Match: "flaky", Exit: true, Once: true}, pitest.Rule{Match: "crash", Exit: true})
	f := open(t, dir)
	f.queueLeadNote("", "note", "flaky words", "", false, nil)
	queued := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.st.LeadQueue)
	}
	waitFor(t, "the second try", func() bool { return linesWith(dir, "flaky words") == 2 && queued() == 0 })
	if n := linesWith(dir, endedLead[:40]); n != 1 {
		t.Fatalf("it says why %d times:\n%q", n, userLines(dir))
	}
	f.queueLeadNote("", "note", "crash words", "", false, nil)
	waitFor(t, "it to be dropped", func() bool { return feedErrors(f, "it is dropped") == 1 })
	if n := linesWith(dir, "crash words"); n != 1+mailTries || queued() != 0 {
		t.Fatalf("given %d times, %d still queued", n, queued())
	}
}

// only puts one message in the line, waiting unless change says otherwise.
func only(f *Factory, change func(e *mail)) *mail {
	f.mu.Lock()
	defer f.mu.Unlock()
	e := &mail{ID: "W-1", To: "builder", Text: "the words", Mark: "m-00000001", Phase: mailWaiting}
	change(e)
	f.box.Mail = []*mail{e}
	f.countMail()
	return e
}

// A message with a Pi, or set aside, does not wait: nothing lists it, so it
// keeps no seat, and "Send now" cannot give it again.
func TestOnlyAMessageThatWaitsIsListed(t *testing.T) {
	f := open(t, oneBuilder(t))
	for phase, listed := range map[string]int{mailWaiting: 1, mailHanded: 0, mailArrived: 0, mailHeld: 0} {
		only(f, func(e *mail) { e.Phase = phase })
		f.mu.Lock()
		n := len(f.waitsFor("builder"))
		f.box.Mail[0].Named = "builder-1" // one for a copy keeps the seat too
		keeps := f.mailWaits("builder")
		f.box.Mail[0].Named = ""
		f.mu.Unlock()
		if n != listed || keeps != (listed == 1) {
			t.Errorf("%s: %d listed, keeps the seat %v", phase, n, keeps)
		}
		if listed == 0 {
			if err := f.SendNow("W-1", "builder-1"); err == nil || !strings.Contains(err.Error(), "no longer waiting") {
				t.Errorf("%s: send now says %v", phase, err)
			}
		}
	}
}

func TestSendNowSaysWhenItCouldNotGive(t *testing.T) {
	dir := oneBuilder(t)
	t.Setenv("RIGROLL_PI", filepath.Join(t.TempDir(), "no-pi-here"))
	f := open(t, dir)
	only(f, func(*mail) {})
	if err := f.SendNow("W-1", "builder-1"); err == nil || !strings.Contains(err.Error(), "could not be given to Builder-1") {
		t.Fatalf("send now says %v", err)
	}
	for _, e := range f.Since(0) {
		if strings.HasPrefix(e.Text, "Sent to ") {
			t.Fatalf("it also says %q", e.Text)
		}
	}
}

// One that waits to go again, and is in its old session by now, is not given.
func TestAMessageFoundInItsSessionIsNotGivenAgain(t *testing.T) {
	dir := oneBuilder(t)
	f := open(t, dir)
	for _, line := range []string{
		`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"the words\n\n[m-00000001]"}]}}`,
		`{"type":"message","message":{"role":"assistant","stopReason":"stop"}}`,
	} {
		if err := store.Append(filepath.Join(dir, ".rig-roll", "sessions", "x_old.jsonl"), json.RawMessage(line)); err != nil {
			t.Fatal(err)
		}
	}
	only(f, func(e *mail) { e.Copy, e.SessionID = "builder-1", "old" })
	f.mailStep()
	waitFor(t, "it to leave the line", func() bool { return boxLen(f) == 0 })
	if n := linesWith(dir, "the words"); n != 1 {
		t.Fatalf("given %d times", n)
	}
}

func TestAMessageCountsAsWorkAgainAfterItsPause(t *testing.T) {
	f := open(t, oneBuilder(t))
	f.mu.Lock()
	f.busy["builder-1"] = "T-9"
	f.mu.Unlock()
	e := only(f, func(e *mail) { e.notBefore = time.Now().Add(time.Hour) })
	waiting := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.msgWait["builder"]
	}
	if n := waiting(); n != 0 {
		t.Fatalf("in its pause it counts %d", n)
	}
	f.mu.Lock()
	e.notBefore = time.Now()
	f.mu.Unlock()
	f.mailStep()
	if n := waiting(); n != 1 {
		t.Fatalf("after its pause it counts %d", n)
	}
}

func TestStopKeepsWhatOnlyWaits(t *testing.T) {
	f := open(t, oneBuilder(t))
	was := func(phase string, goOn bool) bool {
		only(f, func(e *mail) { e.Phase, e.GoOn, e.Copy, e.SessionID = phase, goOn, "builder-1", "old" })
		f.mailStopped("builder-1")
		return boxLen(f) == 1
	}
	if !was(mailWaiting, false) {
		t.Error("a message that only waits was dropped")
	}
	if was(mailHanded, false) || was(mailArrived, false) || was(mailWaiting, true) {
		t.Error("what a Pi was handed, or a go on, was kept")
	}
}

// A limit on the account or on spending is no try: the message is given.
func TestALimitUsesUpNoTry(t *testing.T) {
	dir := oneBuilder(t, pitest.Rule{Match: "limited words", Fail: chatGPTLimit, Once: true})
	f := open(t, dir)
	f.mu.Lock()
	limit := 1.0
	f.st.Config.SpendLimit, f.st.Spend = &limit, map[string]float64{today(): 2}
	f.mu.Unlock()
	say(t, f, "builder", "limited words")
	waitFor(t, "the message to be given", func() bool { return linesWith(dir, "limited words") > 0 && boxLen(f) == 0 })
	if n := feedErrors(f, "set aside"); n != 0 {
		t.Fatal("it was set aside")
	}
}

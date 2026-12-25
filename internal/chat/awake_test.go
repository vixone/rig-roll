package chat_test

import (
	"testing"
	"time"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram"
	"rigroll/internal/chat/telegram/standin"
)

// awake starts the rig's bridge anew, as rig-roll does, on a computer where
// it can or cannot hold off sleep.
func awake(r *rig, can bool) {
	r.t.Helper()
	r.b.Close()
	b, err := chat.New(chat.Options{Home: r.home, Service: telegram.New(r.url), Teams: r.hub, Retry: 5 * time.Millisecond, CanAwake: can, Log: func(string) {}})
	if err != nil {
		r.t.Fatal(err)
	}
	b.Start()
	r.b = b
	r.t.Cleanup(b.Close)
}

// The switch is off until turned on, stays as it was left, and counts only
// while a phone is paired.
func TestTheSwitchKeepsAwakeOnlyWithAPairedPhone(t *testing.T) {
	r := newRig(t, "Alpha")
	awake(r, true)
	is := func(when string, on, keeps bool) {
		t.Helper()
		if s := r.b.Status(); s.Awake != on || !s.CanAwake || r.b.KeepsAwake() != keeps {
			t.Fatalf("%s: awake %v, can %v, keeps %v", when, s.Awake, s.CanAwake, r.b.KeepsAwake())
		}
	}
	pair := func() {
		t.Helper()
		r.tg.Say(standin.From{Text: "/start " + r.code()})
		waitFor(t, "the pairing", func() bool { return r.b.Status().Paired })
	}
	is("new", false, false)
	pair()
	is("paired", false, false)
	if err := r.b.SetAwake(true); err != nil {
		t.Fatal(err)
	}
	is("on", true, true)
	awake(r, true)
	is("after a restart", true, true)
	if err := r.b.Unpair(); err != nil {
		t.Fatal(err)
	}
	is("unpaired", true, false)
	pair() // a new token too
	is("paired again", true, true)
	if err := r.b.RemoveToken(); err != nil {
		t.Fatal(err)
	}
	is("without a bot", true, false)
	pair()
	if err := r.b.SetAwake(false); err != nil {
		t.Fatal(err)
	}
	is("off", false, false)
	awake(r, true)
	is("off after a restart", false, false)

	// Where rig-roll cannot hold off sleep, a saved choice holds nothing.
	if err := r.b.SetAwake(true); err != nil {
		t.Fatal(err)
	}
	awake(r, false)
	if s := r.b.Status(); s.CanAwake || r.b.KeepsAwake() {
		t.Fatalf("held on a computer that cannot: %+v", s)
	}
}

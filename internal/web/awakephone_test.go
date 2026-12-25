package web

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram"
	"rigroll/internal/chat/telegram/standin"
)

// The switch in the Phone window, as main.go wires it: with every team idle
// the computer is held awake while it is on and a phone is paired.
func TestThePhoneSwitchHoldsTheComputerAwake(t *testing.T) {
	e := &phoneEnv{env: start(t), tg: standin.New()}
	ts := httptest.NewServer(e.tg)
	t.Cleanup(ts.Close)
	b, err := chat.New(chat.Options{Home: e.hub.Home(), Teams: e.hub, Service: telegram.New(ts.URL), Retry: 5 * time.Millisecond, CanAwake: true, Log: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Chat = b
	b.Start()
	t.Cleanup(b.Close)
	var held atomic.Int32
	stop := e.hub.StayAwake(10*time.Millisecond, b.KeepsAwake, func() func() {
		held.Add(1)
		return func() { held.Add(-1) }
	})
	defer stop()
	put := func(on bool) {
		t.Helper()
		if code, st, msg := e.api("PUT", "/api/chat/awake", map[string]bool{"on": on}); code != 200 || st.Awake != on || !st.CanAwake {
			t.Fatalf("switch %v: %d %+v %s", on, code, st, msg)
		}
	}
	pair := func() {
		t.Helper()
		e.api("PUT", "/api/chat/token", map[string]string{"token": secretToken})
		_, st, _ := e.api("POST", "/api/chat/code", nil)
		e.tg.Say(standin.From{Text: "/start " + st.Code})
		e.until("the pairing", func() bool { return b.Status().Paired })
	}
	holds := func(what string, n int32) {
		t.Helper()
		e.until(what, func() bool { return held.Load() == n })
	}

	put(true)
	time.Sleep(50 * time.Millisecond)
	if held.Load() != 0 {
		t.Fatal("held with no phone paired")
	}
	pair()
	holds("the hold", 1)
	put(false)
	holds("the release when off", 0)
	put(true)
	holds("the hold again", 1)
	e.api("DELETE", "/api/chat/pair", nil)
	holds("the release when unpaired", 0)
}

// The window says where the switch does not help, and offers none where
// rig-roll does nothing about sleep.
func TestThePhoneWindowSaysWhereStayingAwakeFails(t *testing.T) {
	src := pageScript(t)
	js := `
function h(tag, props, ...kids) {
  const flat = (x) => Array.isArray(x) ? x.map(flat).join('') : x == null || x === false ? '' : String(x);
  return '<' + tag + (props && props.id ? ' id="' + props.id + '"' : '') + (props && props.checked ? ' checked' : '') + '>' + flat(kids) + '</' + tag + '>';
}
const SET_FIELD = '', S = { phoneToken: '' };
function closePhone() {}
function phoneReports() { return null; } // the reports' choice (T-216) stands beside the switch
` + fn(t, src, "tmeLink") + fn(t, src, "webLink") + fn(t, src, "phoneAwake") + fn(t, src, "viewPhone") + `
const view = (p) => { S.phone = p; return viewPhone(); };
console.log(JSON.stringify({
  on: view({ set: true, paired: true, canAwake: true, awake: true }),
  off: view({ set: true, bot: 'my_bot', canAwake: true, awake: false }),
  nobot: view({ canAwake: true }),
  linux: view({ set: true, paired: true, canAwake: false, awake: true }),
  linuxNobot: view({ canAwake: false }),
}));
`
	var got map[string]string
	if err := json.Unmarshal([]byte(node(t, js)), &got); err != nil {
		t.Fatal(err)
	}
	words := []string{"Keep this computer awake for your phone", "uses more power",
		"Lid closed on mains power: tried on one Mac, Dec 24, 2026", "Lid closed on battery: not tried", "caffeinate's manual says"}
	for _, state := range []string{"on", "off"} {
		for _, w := range words {
			if !strings.Contains(got[state], w) {
				t.Errorf("%s lacks %q:\n%s", state, w, got[state])
			}
		}
	}
	if !strings.Contains(got["on"], `id="phone-awake" checked`) || strings.Contains(got["off"], `id="phone-awake" checked`) {
		t.Errorf("the box does not show the choice:\n%s\n%s", got["on"], got["off"])
	}
	if strings.Contains(got["nobot"], "awake") {
		t.Errorf("offered before a bot is saved:\n%s", got["nobot"])
	}
	for _, state := range []string{"linux", "linuxNobot"} {
		if strings.Contains(got[state], `id="phone-awake"`) || !strings.Contains(got[state], "rig-roll does nothing about sleep on this computer. Keep it awake yourself.") {
			t.Errorf("%s:\n%s", state, got[state])
		}
	}
}

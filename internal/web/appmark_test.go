package web

import (
	"bufio"
	"net/http"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// hubStream reads the hub's event stream; each message's data goes on the
// channel.
func (e *env) hubStream() <-chan string {
	e.t.Helper()
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { resp.Body.Close() })
	out := make(chan string, 100)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				out <- d
			}
		}
	}()
	return out
}

func waitMark(t *testing.T, msgs <-chan string, want string) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case m := <-msgs:
			if strings.Contains(m, `"app":"`+want+`"`) {
				return
			}
		case <-deadline:
			t.Fatalf("no hub message with app %q", want)
		}
	}
}

// A rebuild a Lead sets with hub_rebuild is not started from the page, so
// the page learns of it from the hub's stream: each message carries the
// rebuild's state, and a change of it makes the page ask /api/app again.
func TestTheHubStreamSaysWhenALeadsRebuildMovesOn(t *testing.T) {
	u := &fakeUpdater{state: "building"}
	turn := pitest.NewGate(t) // busy until the page has seen the rebuild wait
	e := startSelf(t, u, pitest.Rule{Match: "slow", Reply: "ok", Until: turn.File})
	msgs := e.hubStream()
	waitMark(t, msgs, "idle")
	e.hub.Factory("other").SayWith("builder", "slow", "", nil, false)
	wait(t, "busy", func() bool { return len(e.hub.Busy()) > 0 })
	if code, msg := e.tool("self", "lead", "hub_rebuild", map[string]any{}); code != 200 {
		t.Fatalf("lead: %d %s", code, msg)
	}
	waitMark(t, msgs, "pending")
	turn.Open()
	waitMark(t, msgs, "building")
}

// appSignJS runs the page's top-bar sign against a scripted server: the
// hub's stream (a fake EventSource), /api/app, and timers run by hand.
const appSignJS = `
const S = { drafts: {}, atts: {} };
let server = null; // null: the server cannot be reached
const seen = [];   // the sign's label at each render, and the toasts
function api(m, p) { return server ? Promise.resolve(JSON.parse(JSON.stringify(server))) : Promise.reject(new Error('Failed to fetch')); }
function label() { const b = appButton(); if (!b) return ''; const m = b.match(/<button[^>]*><span[^>]*><\/span>([^<]*)<\/button>/); return m ? m[1] : b; }
function icon() { return ''; } const I = {};
function render() { const l = label(); if (seen[seen.length - 1] !== l) seen.push(l); }
function toast(t) { seen.push('TOAST ' + t); }
function typedSomething() { return false; }
function soon() {}
function loadHub() {}
function onFactoryEvent() {}
const location = { reload() { seen.push('RELOAD'); } };
let store = {};
const localStorage = { getItem: (k) => (k in store ? store[k] : null), setItem: (k, v) => { store[k] = v; } };
let timers = [];
globalThis.setTimeout = (f) => { timers.push(f); return timers.length; };
let es = null, hubES = null;
class EventSource { constructor(u) { es = this; } close() {} }
const flush = () => new Promise((r) => setImmediate(r));
async function tick() { const ts = timers; timers = []; for (const f of ts) f(); for (let i = 0; i < 5; i++) await flush(); }
async function msg(app) { es.onmessage({ data: JSON.stringify({ seq: 1, app }) }); for (let i = 0; i < 5; i++) await flush(); }
`

func appSign(t *testing.T, script string) string {
	t.Helper()
	src := pageScript(t)
	js := tagJS + appSignJS
	for _, name := range []string{"connectHub", "loadApp", "appUp", "appBusy", "followApp", "appMarked", "pageNext", "rebuildNote", "appButton", "rebuildStep", "rebuildWaits", "stepSecs"} {
		js += fn(t, src, name)
	}
	js += "\n(async () => {\n" + script + "\nconsole.log(seen.join(' | '));\n})();\n"
	return node(t, js)
}

// A Lead's hub_rebuild: the page did not start it, yet the sign follows it,
// and once the restarted server answers the sign is right before the toast.
func TestTheUpdateSignFollowsALeadsRebuild(t *testing.T) {
	got := appSign(t, `
server = { state: 'idle', newer: 64, page: 'p1' };
connectHub(); es.onopen(); await tick();
await msg('idle');
server.pending = true; server.waitingStages = 1; await msg('pending');
server.pending = false; server.state = 'building'; await msg('building');
server.state = 'restarting'; server.step = 'Stopping 2 members'; await tick();
server = null; es.onerror(); await tick(); await tick();
server = { state: 'idle', newer: 0, page: 'p1', note: 'rig-roll was rebuilt.' }; await tick(); await tick();
`)
	want := "Update · 64 new | Rebuild waits for 1 stage | Building… | Stopping 2 members… | Starting… | Rebuild | TOAST rig-roll was rebuilt."
	if got != want {
		t.Fatalf("the sign:\n got %s\nwant %s", got, want)
	}
}

// The server went away while the page knew of no rebuild (the stream was
// cut): the page asks again every second, and the first answer of the new
// server sets the sign, before its toast.
func TestTheUpdateSignIsRightTheMomentTheServerIsBack(t *testing.T) {
	for _, c := range []struct{ newer, want string }{
		{"0", "Update · 64 new | Rebuild | TOAST rig-roll was rebuilt."},
		{"3", "Update · 64 new | Update · 3 new | TOAST rig-roll was rebuilt."},
	} {
		got := appSign(t, `
server = { state: 'idle', newer: 64, page: 'p1' };
connectHub(); es.onopen(); await tick();
server = null; es.onerror(); await tick(); await tick(); await tick();
server = { state: 'idle', newer: `+c.newer+`, page: 'p1', note: 'rig-roll was rebuilt.' }; await tick();
`)
		if got != c.want {
			t.Errorf("new server with %s new:\n got %s\nwant %s", c.newer, got, c.want)
		}
	}
}

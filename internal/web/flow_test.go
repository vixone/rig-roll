package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The Analytics page's route gives every part for each period; a bad period is
// all.
func TestTheFlowRouteGivesEveryPeriod(t *testing.T) {
	e := start(t)
	id := e.create("Flow")
	for q, want := range map[string]string{"?period=today": "today", "?period=7d": "7d", "?period=all": "all", "?period=nonsense": "all", "": "all"} {
		resp, b := e.do("GET", "/api/f/"+id+"/analytics"+q, "", nil, nil)
		var a struct {
			Period string           `json:"period"`
			Bars   []any            `json:"bars"`
			Seats  []map[string]any `json:"seats"`
			Tasks  []any            `json:"tasks"`
			Tools  []any            `json:"tools"`
			Flow   struct {
				Period   string           `json:"period"`
				Lanes    []map[string]any `json:"lanes"`
				SentBack []map[string]any `json:"sentBack"`
				Longest  []any            `json:"longest"`
				Amber    *string          `json:"amber"`
			} `json:"flow"`
		}
		if resp.StatusCode != 200 || json.Unmarshal(b, &a) != nil {
			t.Fatalf("%q: %d %s", q, resp.StatusCode, b)
		}
		p := a.Flow
		if a.Period != want || p.Period != want || len(p.Lanes) != 8 || len(p.SentBack) != 2 || p.Longest == nil || p.Amber == nil {
			t.Fatalf("%q: %s", q, b)
		}
		// Every seat of the team has a row, and nothing is null for the page.
		if len(a.Seats) != 4 || a.Seats[0]["active"] == nil || a.Bars == nil || a.Tasks == nil || a.Tools == nil {
			t.Fatalf("%q: %s", q, b)
		}
	}
}

// A conversation is read by its name in the team's own sessions folder;
// nothing else can be asked for, and the routes refuse another site.
func TestTheConversationRoutes(t *testing.T) {
	e := start(t)
	id := e.create("Convs")
	// After the sweep at start, which takes the session of a task that is
	// not there.
	e.hub.Factory(id).TidyNow()
	dir := filepath.Join(e.hub.Factory(id).Dir(), "sessions")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "2026-12-22T10-00-00-000Z_"+id+"-builder-T-7.jsonl"), []byte(`{"type":"message","id":"u","timestamp":"2026-12-22T10:00:00Z","message":{"role":"user","content":[{"type":"text","text":"# T-7: Blue\n\nThe <b>needle</b>."}]}}
{"type":"message","id":"a","timestamp":"2026-12-22T10:00:01Z","message":{"role":"assistant","content":[{"type":"text","text":"Done"}],"usage":{"input":90,"cacheRead":10,"output":5,"cost":{"total":0.5}}}}
`), 0o644)
	os.WriteFile(filepath.Join(e.hub.Factory(id).Dir(), "secret.jsonl"), []byte("{}\n"), 0o644)
	get := func(path string) (int, string) {
		resp, b := e.do("GET", "/api/f/"+id+"/analytics"+path, "", nil, nil)
		return resp.StatusCode, string(b)
	}
	conv := "/conv/" + id + "-builder-T-7"
	for path, want := range map[string]string{
		"/seats/builder":        `"task":"T-7"`,
		"/seats/nobody":         `"convs":[]`,
		conv:                    `"requests":[{`,
		conv + "/item/0":        `The \u003cb\u003eneedle\u003c/b\u003e.`,
		conv + "/find?q=NEEDLE": `"items":[0]`,
		conv + "/find?q=":       `"items":[]`,
	} {
		if c, b := get(path); c != 200 || !strings.Contains(b, want) {
			t.Errorf("%s: %d %s", path, c, b)
		}
	}
	if _, b := get(conv); strings.Contains(b, "needle") {
		t.Errorf("the conversation carries a text: %s", b)
	}
	for _, path := range []string{"/conv/secret", "/conv/..%2Fsecret", "/conv/nothing", conv + "/item/99", conv + "/item/x", conv + "/item/-1"} {
		if c, b := get(path); c != 404 {
			t.Errorf("%s: %d %s", path, c, b)
		}
	}
	// As every read here: only at the server's own host, so another site
	// cannot reach it by a name of its own.
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/f/"+id+"/analytics"+conv, nil)
	req.Host = "evil.example"
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 403 {
		t.Errorf("another host read a conversation: %v %v", resp, err)
	}
}

// team_read with what flow gives the Lead the same figures; all leaves
// them out to stay short.
func TestTheLeadReadsTheFlow(t *testing.T) {
	e := startLead(t)
	var v struct {
		Flow struct {
			Period string           `json:"period"`
			Lanes  []map[string]any `json:"lanes"`
		} `json:"flow"`
	}
	out := e.lead("team_read", map[string]any{"what": "flow", "period": "7d"})
	if err := json.Unmarshal([]byte(out), &v); err != nil || v.Flow.Period != "7d" || len(v.Flow.Lanes) != 8 {
		t.Fatalf("team_read flow: %v %s", err, out)
	}
	if out := e.lead("team_read", map[string]any{"what": "flow"}); !strings.Contains(out, `"period":"all"`) {
		t.Fatalf("team_read flow without a period: %s", out)
	}
	if out := e.lead("team_read", map[string]any{}); strings.Contains(out, `"flow"`) {
		t.Fatalf("team_read all carries flow: %.300s", out)
	}
	if c, out := e.call("lead", "team_read", map[string]any{"what": "nothing"}); c == 200 || !strings.Contains(out, "settings, flow, usage, actions") {
		t.Fatalf("unknown what: %d %s", c, out)
	}
}

// flowJS cuts the Analytics page's functions out of the page.
func flowJS(t *testing.T) string {
	src := pageScript(t)
	js := tagJS + "const FLOW_PERIODS = [['today', 'Today'], ['7d', '7 days'], ['all', 'All']];\nconst sv = h, AN_W = {};\n" + strings.Join(regexp.MustCompile(`(?m)^const (AN_CATS|AN_MARKS|AN_PROMPT|SEAT_FILLS|SEAT_LIKE|BY_ROLE) = .*$`).FindAllString(src, -1), "\n") + "\n"
	for _, name := range []string{"money", "dur", "shortModel", "loadFlow", "flowTime", "flowShare", "openFlowTask", "flowTask", "flowSwitch", "retroRow", "analyticsView", "anTeam",
		"an", "anPath", "loadConvs", "loadConv", "anPrep", "anEnter", "anGo", "anReq", "anPick", "anOpen", "anFind", "anHit", "an2", "anHM", "anHMS", "anDayKey", "anDay", "anSpan", "anGap", "anTk", "anPct", "anHand", "anSeatSlot", "anSeatFill", "anSeatName", "anConvName", "anKV", "anStep",
		"anTile", "anSpend", "anMoney", "anSeats", "anBox", "anTasks", "anTools", "anLanes", "anNav", "anHeld", "anSize", "anTurnName", "anTurnLong", "anCalled", "anCause", "anMarks", "anLegend", "anChart", "pg", "anKeys", "anRow", "anList", "anSort", "anSeg", "anDetail", "anOver", "anHints", "anConvs", "anSeat"} {
		js += fn(t, src, name)
	}
	if !strings.Contains(src, "const FLOW_PERIODS = [['today', 'Today'], ['7d', '7 days'], ['all', 'All']];") {
		t.Fatal("the page's periods changed: change flowJS too")
	}
	return js + `
const calls = [], opened = [];
let answer = new Promise(() => {});
function api(m, p) { calls.push(p); return answer; }
function retroNow() {}
function render() {} function toast() {} function promptKeep() { return false; }
const ROLES = { lead: 1, analyst: 1, builder: 1, reviewer: 1, tester: 1, investigator: 1, fixer: 1, researcher: 1 };
function icon() { return ''; } const I = {}; function seatRing() { return '<i></i>'; } function glyph() { return ''; }
function lead() { return 'lead'; } function openItem(m, id) { opened.push(m + ' ' + id); }
const team = [{ name: 'lead', displayName: 'Lead', lead: true, copies: [], handoverTokens: 175000 }, { name: 'builder', displayName: 'Builder', copies: [{}, {}], handoverTokens: 175000 }];
function members() { return team; } function memberLook(m) { return { color: m.lead ? '#FF8A7A' : '#3DD6C3' }; }
function tipHide() {} function syncAddress() {} function soon(k, f) { f(); } let anGeo = null;
const document = { documentElement: {}, getElementById() { return null; }, hidden: false };
`
}

// The Analytics view, not Settings, shows the tiles, the lane table
// with the amber lane, the sent-back counts, the seats and the tasks
// standing longest.
func TestTheFlowPageShowsEveryPart(t *testing.T) {
	src := pageScript(t)
	if !strings.Contains(src, "['analytics', 'Analytics', 'A']") || !strings.Contains(src, "figures ? analyticsView() : chat") {
		t.Fatal("no Analytics view in the sidebar")
	}
	if strings.Contains(src, "['flow', 'Flow']") || strings.Contains(src, "case 'flow'") {
		t.Fatal("Settings still has a Flow page")
	}
	js := flowJS(t) + `
const S = { fid: 'f', flow: null };
anTeam();
const lane = (lane, name, x) => Object.assign({ lane, name, now: 0, median: 0, under90: 0, total: 0 }, x);
S.flow = { fid: 'f', period: '7d', a: { spend: 512.5, requests: 1234, perMerged: 12.5, cached: 0.93, read: 3, total: 9, hourly: false,
  bars: [{ at: Date.UTC(2026, 11, 21, 12), seats: { builder: 300 } }, { at: Date.UTC(2026, 11, 22, 12), seats: { builder: 10, lead: 202.5 } }],
  seats: [{ seat: 'lead', name: 'Lead', spend: 202.5, cached: 0.9, active: [] }, { seat: 'builder', name: 'Builder', spend: 310, cached: 0.95, handoverTokens: 175000, active: [{ copy: 'Builder 2', task: 'T-9', conv: 'f-builder-T-9', context: 180400 }] }, { seat: '', name: 'Other', spend: 0, active: [] }],
  tasks: [{ id: 'T-50', title: 'A costly one', spend: 42, sentBack: 2 }], tools: [{ name: 'bash', calls: 100, failed: 12 }, { name: 'read', calls: 2000, failed: 0 }] },
  p: { period: '7d', merged: 41, ended: 45, toMerge: 2280, workShare: 0.27, perMerged: 4.3,
  lanes: [lane('waiting', 'Waiting to start', { now: 3, oldest: 'T-131', oldestSeconds: 3120, median: 2340, under90: 7800, total: 68400 }),
    lane('merging', 'Merging and check', { now: 2, oldest: 'T-128', oldestSeconds: 1080, median: 960, under90: 6900, total: 180000 }),
    lane('blocked', 'Blocked by another task')],
  amber: 'merging',
  sentBack: [{ kind: 'verdict', name: 'Sent back by the review\'s verdict', count: 14, worst: 'T-99', times: 3 }, { kind: 'clash', name: 'Sent back for a clash with merged work', count: 0 }],
  checkFailed: 11,
  seats: [{ seat: 'builder', name: 'Builder', cost: 310, perMerged: 3.07 }],
  longest: [{ id: 'T-101', lane: 'owner', name: 'Waiting on the owner', seconds: 10800, title: 'Board: drag a card' }] } };
S.flowPeriod = '7d'; S.flowLoading = false;
const out = analyticsView();
console.log(calls.join(',') + '\n' + out);
`
	got := node(t, js)
	lines := strings.SplitN(got, "\n", 2)
	if lines[0] != "/api/f/f/analytics?period=all" {
		t.Fatalf("asked for %q", lines[0])
	}
	out := lines[1]
	for _, want := range []string{
		`id="flow-7d" aria-pressed="true"`, `id="flow-all" aria-pressed="false"`, ">Today<", ">7 days<", ">All<",
		`id="retro-now">Retro now<`, "after every 20 merged tasks",
		"Merged tasks", ">41<", "38m 0s", "27 %", "$12.50", "$512.50", "1,234 requests", "93%", // tiles
		`aria-pressed="true">Team<`, "Builder ×2", "Still reading 6 of 9 conversations", "Spend per day", "$202.50", "40%", "95%", ">T-9<", ">180k<", "$310", // the spend and the seats
		">T-50<", "A costly one", "sent back ×2", "$42.00", "bash", "12 failed · 12.0%", "2,000", // tasks and tools
		"<th>Now</th>", "<th>Oldest</th>", "<th>Median</th>", "<th>9 in 10 under</th>", "<th>Total</th>", "<th>Cache</th>",
		"Waiting to start", ">T-131<", "52m 0s", "39m 0s", "2h 10m", "19h 0m",
		`<tr data-amber="true"><td>Merging and check</td>`, "<span>50h 0m</span><span>most time</span>",
		"<td>Blocked by another task</td><td>0</td><td>-</td><td>-</td><td>-</td><td>-</td>",
		"Sent back by the review's verdict<", ">14<", ">T-99<", " ×3)", "Sent back for a clash with merged work<", "Check failed", ">11<",
		"Standing longest now", ">T-101<", "Waiting on the owner", "3h 0m", "Board: drag a card",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the Analytics page lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Cost by seat") || strings.Contains(out, ">Other<") {
		t.Errorf("the old cost box, or a row for no spend:\n%s", out)
	}
	if strings.Count(out, "data-amber") != 1 {
		t.Errorf("not one amber lane:\n%s", out)
	}
}

// A period button loads that period; a failed load waits for Try again;
// an empty team says so; a task opens as everywhere.
func TestTheFlowPageLoadsFailsAndOpens(t *testing.T) {
	js := flowJS(t) + `
const S = { fid: 'f', flow: null, settings: null };
answer = Promise.reject(new Error('down'));
loadFlow('today');
setTimeout(() => {
  const failed = anTeam();
  S.flowFailed = false;
  S.flow = { fid: 'f', period: 'all', p: { lanes: [], sentBack: [], seats: [], longest: [] } }; S.flowPeriod = 'all';
  const empty = anTeam();
  openFlowTask('T-7');
  console.log(calls.join(',') + '\n' + failed + '\n' + empty + '\n' + opened.join(',') + ' ' + S.settings);
}, 10);
`
	got := strings.Split(node(t, js), "\n")
	if len(got) != 4 {
		t.Fatalf("output: %q", got)
	}
	if got[0] != "/api/f/f/analytics?period=today" {
		t.Errorf("asked for %q", got[0])
	}
	if !strings.Contains(got[1], "Could not load the figures.") || !strings.Contains(got[1], "Try again") {
		t.Errorf("failed: %s", got[1])
	}
	for _, want := range []string{"No task has spent anything", "No tool was called", "No task is open.", "Merged tasks", "<span>-</span>"} {
		if !strings.Contains(got[2], want) {
			t.Errorf("empty flow lacks %q: %s", want, got[2])
		}
	}
	if got[3] != "lead T-7 null" {
		t.Errorf("open: %q", got[3])
	}
}

// convJS is a conversation as the hub gives it: three requests in two
// turns, the prompt sent again before the third, a failed tool result, and
// a tool that is never called.
const convJS = `
const t0 = new Date(2026, 11, 22, 10, 0, 0).getTime();
const conv = () => ({ id: 'f-builder-T-7', model: 'anthropic/claude-opus', thinking: 'high', cost: 1.5,
  requests: [{ at: t0, context: 1000, output: 50, cost: 0.5, cached: 0, by: [100, 400, 300, 200, 0, 0], scale: 1 },
    { at: t0 + 4000, context: 2000, output: 60, cost: 0.5, cached: 0.9, by: [100, 400, 300, 200, 100, 900], scale: 1 },
    { at: t0 + 3600000, context: 180000, output: 70, cost: 0.5, cached: 0.5, by: [100, 400, 178000, 300, 200, 1000], scale: 2 }],
  marks: [{ request: 0, at: t0 - 1000, kind: 'turn', task: 'T-7', text: 'T-7: Make it blue' }, { request: 2, at: t0 + 3599000, kind: 'resend' }, { request: 2, at: t0 + 3599500, kind: 'turn', why: 'owner', text: '<b>stop</b>' }],
  items: [{ id: 0, cat: 0, label: 'Opening words', at: t0 - 1000, from: 0, until: -1, size: 100 },
    { id: 1, cat: 2, label: 'Role', at: t0 - 1000, from: 0, until: -1, size: 300, copy: 1 },
    { id: 2, cat: 1, label: 'bash', at: t0 - 1000, from: 0, until: -1, size: 200 },
    { id: 3, cat: 1, label: 'browser', at: t0 - 1000, from: 0, until: -1, size: 200 },
    { id: 4, cat: 3, label: 'T-7: Make it blue', at: t0 - 1000, from: 0, until: -1, size: 200, task: 'T-7' },
    { id: 5, cat: 4, label: 'bash cat x', at: t0, from: 1, until: -1, size: 100, kind: 'call', tool: 'bash' },
    { id: 6, cat: 5, label: 'bash cat x', at: t0 + 2000, from: 1, until: 2, size: 900, tool: 'bash', failed: true },
    { id: 7, cat: 2, label: 'Role', at: t0 + 3599000, from: 2, until: -1, size: 80000, copy: 2, changed: true },
    { id: 8, cat: 3, label: '<b>stop</b>', at: t0 + 3599500, from: 2, until: -1, size: 50, kind: 'owner' },
    { id: 9, cat: 4, label: 'Done', at: t0 + 3600000, from: 3, until: -1, size: 10, kind: 'text' }] });
`

// A seat's view lists its conversations, opens the newest, and shows the
// facts that stand out, the chart and the chosen request.
func TestASeatShowsItsConversationAndTheChosenRequest(t *testing.T) {
	js := flowJS(t) + convJS + `
const S = { fid: 'f', mode: 'analytics', view: 'factory', fac: {} };
const answers = { '/api/f/f/analytics/seats/builder': { convs: [{ id: 'f-builder-T-7', task: 'T-7', title: 'Make it blue', n: 0, from: t0, to: t0 + 3600000, cost: 1.5, requests: 3, context: 180000, peak: 180000, copy: 'Builder 2' }, { id: 'f-builder-T-6.1', task: 'T-6', n: 1, from: t0 - 9e6, to: t0 - 8e6, cost: 0.2, requests: 4, context: 9000, peak: 9000 }] },
  '/api/f/f/analytics/conv/f-builder-T-7': conv(), '/api/f/f/analytics/conv/f-builder-T-7/item/8': { text: '<b>stop</b> now' }, '/api/f/f/analytics/conv/f-builder-T-7/find?q=needle': { items: [6] } };
api = (m, p) => { calls.push(p); return p in answers ? Promise.resolve(answers[p]) : Promise.reject(new Error('no ' + p)); };
const tick = () => new Promise((r) => setTimeout(r, 5));
(async () => {
  anGo('builder'); await tick(); await tick();
  const out = [calls.join(','), analyticsView()];
  anOpen(8); await tick();
  out.push(anDetail(S.anConv.c));                                       // the latest request, what came in
  S.an.tab = 'all'; S.an.cat = { 1: true }; out.push(anDetail(S.anConv.c)); // everything, the tools open
  anPick(1, 'new'); out.push(S.an.req + ' ' + S.an.tab + ' ' + anDetail(S.anConv.c));
  anFind('needle'); await tick(); out.push(anDetail(S.anConv.c));
  S.an.mode = 'added'; out.push(anChart(S.anConv.c));
  // The keys: one on, a turn on, the ends.
  const key = (k, shift) => { anKeys({ key: k, shiftKey: !!shift, preventDefault() {} }); return anReq(S.anConv.c); };
  out.push([key('Home'), key('ArrowRight'), key('ArrowRight', true), key('ArrowLeft', true), key('End'), key('x')].join(''));
  console.log(out.join('\n@@\n'));
})();
`
	got := strings.Split(node(t, js), "\n@@\n")
	if len(got) != 8 {
		t.Fatalf("output: %q", got)
	}
	if got[0] != "/api/f/f/analytics/seats/builder,/api/f/f/analytics/conv/f-builder-T-7" {
		t.Errorf("asked for %s", got[0])
	}
	has := func(name, out string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("%s lacks %q:\n%s", name, w, out)
			}
		}
	}
	has("the seat", got[1], `aria-pressed="true"><i></i>Builder ×2<`, `aria-current="true"`, ">T-7<", "Make it blue", "Builder 2", "T-6 · part 2",
		"3 requests", "$1.50", "opus, thinking high", "live, run by Builder 2",
		">Biggest jump<", ">+178k<", "at 11:00, rig-roll prompt sent again", ">2 copies<", ">Never called<", ">1 tool<", ">1 tool call<", ">Passed 175k<", ">at 11:00<", ">then 0 more requests<", // what stands out
		"handover limit 175k", "1 h idle", ">you<", "10:00", ">P<", ">!<", `id="an-sel"`, // the chart
		"request 3 of 3", "+178k in this request", "New in this request (2)", "Everything in context (8)", "a tool failed", "rig-roll prompt sent again (2 times so far): 1 of 1 parts changed", "What it answered at 11:00:00", ">Done<")
	has("the open item", got[2], `<pre tabindex="0"><b>stop</b> now</pre>`, "from you")
	has("everything", got[3], "Tool definitions", "1 not called, ≈400", "called ×1", ">not called<", "2 copies", "Pi system prompt", "≈178k", "99%")
	if strings.Contains(got[3], "bash cat x</span><span>failed") {
		t.Errorf("a result that was dropped is still listed:\n%s", got[3])
	}
	has("the second request", got[4], "1 new <section", "request 2 of 3", "4 s after the one before", "90% from cache", ">failed<", "No text and no tool call.")
	has("the search", got[5], "bash cat x")
	if strings.Contains(got[5], "<pre") || strings.Count(got[5], "an-it") > 0 && strings.Contains(got[5], ">Role<") {
		t.Errorf("the search kept what does not match:\n%s", got[5])
	}
	if strings.Contains(got[6], "handover limit") || !strings.Contains(got[6], "#8e8ca4") {
		t.Errorf("added per request: %s", got[6])
	}
	// The list shows which conversation went past the handover limit, and only
	// that one; the fact that says when has the same sign.
	if n := strings.Count(got[1], `aria-label="Past the handover limit"`); n != 2 {
		t.Errorf("the sign of the handover limit stands %d times, not at the one conversation and its fact:\n%s", n, got[1])
	}
	has("the conversation past the limit", got[1], `past the handover limit of 175k"><span role="img" aria-label="Past the handover limit"></span><span>180k<`, `title="The most its context held">9.0k<`)
	// The list says each day once, and the legend only the signs it has.
	if n := strings.Count(got[1], ">Tuesday<") + strings.Count(got[1], "22 Dec<") + strings.Count(got[1], "Dec 22<") + strings.Count(got[1], ">Today<") + strings.Count(got[1], ">Yesterday<"); n != 1 {
		t.Errorf("the day of the two conversations is said %d times:\n%s", n, got[1])
	}
	if strings.Contains(got[1], "context compacted") {
		t.Errorf("the legend names a sign this conversation does not have:\n%s", got[1])
	}
	if got[7] != "012022" {
		t.Errorf("the keys chose %s", got[7])
	}
}

// A seat with no conversation says so; a conversation that cannot be read
// waits for Try again; the text of an item never becomes HTML.
func TestASeatWithNothingAndAFailedLoad(t *testing.T) {
	js := flowJS(t) + `
const S = { fid: 'f', mode: 'analytics', view: 'factory', fac: {} };
let list = { convs: [] };
api = (m, p) => { calls.push(p); return p.includes('/seats/') ? Promise.resolve(list) : Promise.reject(new Error('gone')); };
const tick = () => new Promise((r) => setTimeout(r, 5));
(async () => {
  anGo('builder'); await tick();
  const none = anSeat();
  list = { convs: [{ id: 'x', n: 0, from: 1, to: 2, cost: 0, requests: 1, context: 1, peak: 1 }] };
  anGo('builder'); await tick(); await tick();
  console.log(none + '\n' + anSeat() + '\n' + calls.length);
  anSeat(); anSeat();
  console.log(calls.length);
})();
`
	got := strings.Split(node(t, js), "\n")
	if len(got) != 4 || !strings.Contains(got[0], "Builder has no conversation yet.") || !strings.Contains(got[1], "Could not load it.") || !strings.Contains(got[1], "Try again") || !strings.Contains(got[1], "No task") {
		t.Fatalf("got %q", got)
	}
	if got[2] != got[3] {
		t.Errorf("a failed load was asked for again by a redraw: %s then %s calls", got[2], got[3])
	}
	// The page builds a conversation's text from text nodes only.
	src := pageScript(t)
	for _, name := range []string{"anRow", "anDetail", "anChart", "tipShow"} {
		if f := fn(t, src, name); strings.Contains(f, "innerHTML") || strings.Contains(f, "insertAdjacentHTML") {
			t.Errorf("%s writes HTML", name)
		}
	}
}

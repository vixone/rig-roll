package web

import (
	"encoding/json"
	"strings"
	"testing"
)

// The Analytics page's route gives every part for each period; a bad period is
// all.
func TestTheFlowRouteGivesEveryPeriod(t *testing.T) {
	e := start(t)
	id := e.create("Flow")
	for q, want := range map[string]string{"?period=today": "today", "?period=7d": "7d", "?period=all": "all", "?period=nonsense": "all", "": "all"} {
		resp, b := e.do("GET", "/api/f/"+id+"/flow"+q, "", nil, nil)
		var p struct {
			Period   string           `json:"period"`
			Lanes    []map[string]any `json:"lanes"`
			SentBack []map[string]any `json:"sentBack"`
			Seats    []any            `json:"seats"`
			Longest  []any            `json:"longest"`
			Amber    *string          `json:"amber"`
		}
		if resp.StatusCode != 200 || json.Unmarshal(b, &p) != nil {
			t.Fatalf("%q: %d %s", q, resp.StatusCode, b)
		}
		if p.Period != want || len(p.Lanes) != 8 || len(p.SentBack) != 2 || p.Seats == nil || p.Longest == nil || p.Amber == nil {
			t.Fatalf("%q: %s", q, b)
		}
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
	if c, out := e.call("lead", "team_read", map[string]any{"what": "nothing"}); c == 200 || !strings.Contains(out, "results, flow, actions") {
		t.Fatalf("unknown what: %d %s", c, out)
	}
}

// flowJS cuts the Analytics page's functions out of the page.
func flowJS(t *testing.T) string {
	src := pageScript(t)
	js := tagJS + "const FLOW_PERIODS = [['today', 'Today'], ['7d', '7 days'], ['all', 'All']];\n"
	for _, name := range []string{"money", "dur", "stat", "loadFlow", "flowTime", "flowShare", "openFlowTask", "flowTask", "flowSwitch", "retroRow", "analyticsView", "anTeam"} {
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
function lead() { return 'lead'; } function openItem(m, id) { opened.push(m + ' ' + id); }
`
}

// The Analytics view, not Settings, shows the tiles, the lane table
// with the amber lane, the sent-back counts, the seats and the tasks
// standing longest.
func TestTheFlowPageShowsEveryPart(t *testing.T) {
	src := pageScript(t)
	if !strings.Contains(src, "['analytics', 'Analytics']") || !strings.Contains(src, "figures ? analyticsView() : null") {
		t.Fatal("no Analytics view in the top bar's switch")
	}
	if strings.Contains(src, "['flow', 'Flow']") || strings.Contains(src, "case 'flow'") {
		t.Fatal("Settings still has a Flow page")
	}
	js := flowJS(t) + `
const S = { fid: 'f', flow: null };
anTeam();
const lane = (lane, name, x) => Object.assign({ lane, name, now: 0, median: 0, under90: 0, total: 0 }, x);
S.flow = { fid: 'f', period: '7d', p: { period: '7d', merged: 41, ended: 45, toMerge: 2280, workShare: 0.27, perMerged: 4.3,
  lanes: [lane('waiting', 'Waiting to start', { now: 3, oldest: 'T-131', oldestSeconds: 3120, median: 2340, under90: 7800, total: 68400 }),
    lane('merging', 'Merging and check', { now: 2, oldest: 'T-128', oldestSeconds: 1080, median: 960, under90: 6900, total: 180000 }),
    lane('blocked', 'Blocked by another task')],
  amber: 'merging',
  sentBack: [{ from: 'reviewing', to: 'building', count: 14, worst: 'T-99', times: 3 }, { from: 'merging', to: 'building', count: 0 }],
  checkFailed: 11,
  seats: [{ seat: 'builder', name: 'Builder', cost: 310, perMerged: 3.07 }],
  longest: [{ id: 'T-101', lane: 'owner', name: 'Waiting on the owner', seconds: 10800, title: 'Board: drag a card' }] } };
S.flowPeriod = '7d'; S.flowLoading = false;
const out = analyticsView();
console.log(calls.join(',') + '\n' + out);
`
	got := node(t, js)
	lines := strings.SplitN(got, "\n", 2)
	if lines[0] != "/api/f/f/flow?period=all" {
		t.Fatalf("asked for %q", lines[0])
	}
	out := lines[1]
	for _, want := range []string{
		`id="flow-7d" aria-pressed="true"`, `id="flow-all" aria-pressed="false"`, ">Today<", ">7 days<", ">All<",
		`id="retro-now">Retro now<`, "after every 20 merged tasks",
		"Merged tasks", ">41<", "38m 0s", "27 %", "$4.30", // tiles
		"<th>Now</th>", "<th>Oldest</th>", "<th>Median</th>", "<th>9 in 10 under</th>", "<th>Total</th>",
		"Waiting to start", ">T-131<", "52m 0s", "39m 0s", "2h 10m", "19h 0m",
		`<tr data-amber="true"><td>Merging and check<span>most time</span>`, "50h 0m",
		"<td>Blocked by another task</td><td>0</td><td>-</td><td>-</td><td>-</td><td>-</td>",
		"Review → Building", ">14<", ">T-99<", " ×3)", "Merging → Building", "Check failed", ">11<",
		"Builder", "$310.00", "$3.07 per task", "Over all time",
		"Standing longest now", ">T-101<", "Waiting on the owner", "3h 0m", "Board: drag a card",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the Analytics page lacks %q:\n%s", want, out)
		}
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
	if got[0] != "/api/f/f/flow?period=today" {
		t.Errorf("asked for %q", got[0])
	}
	if !strings.Contains(got[1], "Could not load the flow.") || !strings.Contains(got[1], "Try again") {
		t.Errorf("failed: %s", got[1])
	}
	for _, want := range []string{"Nothing spent yet.", "No task is open.", "Merged tasks", "<span>-</span>"} {
		if !strings.Contains(got[2], want) {
			t.Errorf("empty flow lacks %q: %s", want, got[2])
		}
	}
	if got[3] != "lead T-7 null" {
		t.Errorf("open: %q", got[3])
	}
}

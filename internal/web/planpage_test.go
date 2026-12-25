package web

import (
	"strings"
	"testing"
)

// planJS is the plan panel's code cut from the page, on a stand-in page.
func planJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	code := treeJS
	for _, name := range []string{"money", "scaleTime", "planKnown", "planAge", "planRow", "planPanel", "planWarn", "pg", "planPlace", "planBox", "planAsk", "planEscape"} {
		code += fn(t, src, name)
	}
	return code + `
const S = { hub: null, planShut: false, planAsked: 0 };
let draws = 0; const posts = [];
function render() { draws++; }
function api(method, path) { posts.push(method + ' ' + path); return Promise.resolve({ providers: [], warnAt: 80 }); }
const later = new Date(Date.now() + 3600e3).toISOString(), past = new Date(Date.now() - 3600e3).toISOString(), ago = new Date(Date.now() - 300e3).toISOString();
const plan = { warnAt: 80, providers: [
  { id: 'anthropic', name: 'Claude', kind: 'plan', seen: ago, limits: [
    { label: '5-hour', percent: 84, resetAt: later, seen: ago },
    { label: 'Weekly', percent: 56, resetAt: past, seen: ago },
    { label: 'Fable', percent: null }] },
  { id: 'openai-codex', name: 'ChatGPT', kind: 'plan', note: 'Could not ask ChatGPT for newer figures just now.', limits: [{ label: 'Weekly', percent: null }] }] };
const meters = (n) => all(n, (x) => x.props.role === 'meter').map((x) => x.props['aria-label'] + ' ' + x.props['aria-valuenow']);
const panel = (p) => h('div', null, ...planPanel(p));
`
}

// Each limit shows how much is used and when it starts over; what is not
// known, and what has started over since, says so and shows no percent.
func TestThePlanPanelSaysOnlyWhatIsKnown(t *testing.T) {
	got := node(t, planJS(t)+`
const p = panel(plan), rows = all(p, (x) => x.props.class === 'planrow').map(text);
console.log(JSON.stringify(rows)); console.log(meters(p).join('|')); console.log(text(p));`)
	lines := strings.SplitN(got, "\n", 3)
	rows := strings.Split(lines[0], `","`)
	if len(rows) != 4 {
		t.Fatalf("rows: %s", lines[0])
	}
	if !strings.Contains(rows[0], "5-hour84%") || !strings.Contains(rows[0], "Starts over ") {
		t.Errorf("a known limit: %s", rows[0])
	}
	if !strings.Contains(rows[1], "Weeklynot known") || strings.Contains(rows[1], "%") || !strings.Contains(rows[1], "Started over ") {
		t.Errorf("a limit past its reset: %s", rows[1])
	}
	if !strings.Contains(rows[2], "Fablenot known") || strings.Contains(rows[2], "0%") {
		t.Errorf("an unknown limit: %s", rows[2])
	}
	if lines[1] != "Claude 5-hour 84" {
		t.Errorf("bars: %s", lines[1])
	}
	for _, w := range []string{"Claude", "figures from 5 min ago", "ChatGPT", "no figures yet", "Could not ask ChatGPT", "Dollars are list prices, not a bill."} {
		if !strings.Contains(lines[2], w) {
			t.Errorf("the panel misses %q: %s", w, lines[2])
		}
	}
}

func TestThePlanPanelWithKeysOnlySaysWhy(t *testing.T) {
	got := node(t, planJS(t)+`
const p = panel({ warnAt: 80, providers: [{ id: 'anthropic', name: 'Claude', kind: 'key', limits: [] }, { id: 'openai-codex', name: 'ChatGPT', kind: 'none', limits: [] }] });
console.log(text(p) + meters(p).length);
console.log(text(panel({ warnAt: 80, providers: [{ kind: 'none', limits: [] }] })));`)
	lines := strings.Split(got, "\n")
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "No plan limits: you are signed in with API keys and pay by use.0") ||
		!strings.HasSuffix(lines[1], "No plan limits: you are not signed in to a Claude or ChatGPT subscription.") || strings.Contains(got, "list prices") {
		t.Errorf("got %s", got)
	}
}

// A server's team runs on the server's sign-ins, whose limits this page does
// not have: its panel says whose these are, and nothing about its dollars.
func TestThePlanPanelOfAServersTeamSaysWhoseLimits(t *testing.T) {
	got := node(t, planJS(t)+`
S.view = 'factory'; S.fac = { far: 'srv' };
console.log(text(panel(plan)));
console.log(text(panel({ warnAt: 80, providers: [{ kind: 'key', limits: [] }] })));
S.view = 'home'; console.log(text(panel(plan)));`)
	lines := strings.Split(got, "\n")
	const note = "These are the limits of this computer's sign-ins, not the server's."
	if len(lines) != 3 || !strings.HasSuffix(lines[0], note) || !strings.HasSuffix(lines[1], "pay by use."+note) ||
		strings.Contains(lines[0], "list prices") || strings.Contains(lines[2], note) || !strings.HasSuffix(lines[2], "list prices, not a bill.") {
		t.Errorf("got %s", got)
	}
}

// From 80% the top bar says it without pointing, unless the limit has
// started over.
func TestThePlanWarnsInTheTopBar(t *testing.T) {
	got := node(t, planJS(t)+`
console.log(planWarn(plan));
plan.providers[0].limits[0].percent = 79.9; console.log('[' + planWarn(plan) + ']');
plan.providers[0].limits[1].percent = 99; console.log('[' + planWarn(plan) + ']');
console.log('[' + planWarn(undefined) + ']');`)
	if got != "Claude 84%\n[]\n[]\n[]" {
		t.Errorf("got %s", got)
	}
}

// Pointing at or focusing the spend asks for newer figures, not on every
// move; Escape shuts the panel until it is pointed at again.
func TestThePlanPanelOpensAsksAndShuts(t *testing.T) {
	got := node(t, planJS(t)+`
let open = true;
const document = { documentElement: { clientWidth: 1440 }, querySelector: () => ({ matches: () => open, getBoundingClientRect: () => ({ left: 0, right: 80 }), lastChild: { style: {} } }) };
const box = () => planBox(h('button'));
const el = { contains: (x) => x === 'inside' };
box().props.onpointerover({ relatedTarget: null }, el);
box().props.onfocusin({ relatedTarget: null }, el);
box().props.onpointerover({ relatedTarget: 'inside' }, el);
console.log(posts.join(',') + ' ' + box().props.class);
console.log(planEscape() + ' ' + box().props.class + ' ' + planEscape());
box().props.onpointerover({ relatedTarget: 'inside' }, el); console.log(box().props.class);
box().props.onfocusin({ relatedTarget: null }, el); console.log(box().props.class);
open = false; console.log(planEscape());`)
	want := "POST /api/limits planwrap\ntrue planwrap shut false\nplanwrap shut\nplanwrap\nfalse"
	if got != want {
		t.Errorf("got\n%s", got)
	}
}

// The top bar wraps at some widths, so the spend is not always at the right:
// the panel hangs from the spend's right edge, moved as far as it takes to
// stay on the screen.
func TestThePlanPanelStaysOnScreenUnderTheSpend(t *testing.T) {
	got := node(t, planJS(t)+`
let w, vw;
const document = { documentElement: { get clientWidth() { return vw; } }, querySelector: () => w };
// Where the panel starts and ends on the screen, for a spend from l to r.
for (const [width, l, r] of [[1440, 1100, 1278], [1100, 16, 191], [920, 16, 110], [900, 489, 778], [360, 16, 191], [360, 200, 344], [300, 16, 191]]) {
  vw = width; w = { getBoundingClientRect: () => ({ left: l, right: r }), lastChild: { style: {} } };
  planPlace();
  const x = l + parseFloat(w.lastChild.style.left);
  console.log(width + ' ' + x + '-' + (x + Math.min(320, width - 32)));
}
w = null; planPlace();`)
	want := "1440 958-1278\n1100 16-336\n920 16-336\n900 458-778\n360 16-336\n360 24-344\n300 16-284"
	if got != want {
		t.Errorf("got\n%s", got)
	}
}

func TestBothTopBarsHaveThePlanPanel(t *testing.T) {
	src := pageScript(t)
	if n := strings.Count(src, "planBox(h('button'"); n != 2 {
		t.Errorf("%d top bars have the panel", n)
	}
	if !strings.Contains(fn(t, src, "draw"), "planPlace()") {
		t.Error("a redraw does not place the panel again")
	}
	all := string(page)
	for _, w := range []string{".planwrap:hover>.planpop", ".planwrap:has(:focus-visible)>.planpop", "id: 'spend-open', type: 'button', 'aria-describedby': 'plan-panel'", "onclick: () => openSettings('spend')"} {
		if !strings.Contains(all, w) {
			t.Errorf("the page misses %q", w)
		}
	}
}

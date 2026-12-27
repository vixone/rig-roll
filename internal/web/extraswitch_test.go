package web

import (
	"slices"
	"testing"
)

// A member's Tools and skills page: one row per package with its switch and
// its tools, those Pi has not turned on too, and a count of what shows.
func TestAPackageRowHasItsSwitchAndItsTools(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "setTools") + fn(t, src, "skillsGroup") + fn(t, src, "rowCard") + fn(t, src, "toolsButton") + fn(t, src, "setSwitch") + fn(t, src, "offeredRow") + `
function memberLook() { return { color: 'c' }; } let sent; function patchMember(n, p) { sent = p.toolsOff; }
function icon() { return ''; } const I = {}, SET_HELP = '';
const TOOLS = [];
const S = { toolView: 'names', fac: { name: 'F' }, openTools: {} };
function render() {}
const WEB = ['web_search', 'source_check', 'fetch_content', 'get_search_content', 'web_enable'];
const tool = (name, active) => ({ name, source: 'extension', active: active !== false, description: 'd', parameters: '{"properties":{"q_' + name + '":{}}}' });
const mem = { name: 'lead', displayName: 'Lead', toolsOff: ['source_check'], skills: ['impeccable'],
  tools: [tool('git_view'), tool('testhub'), tool('browser'), tool('run_checks'), tool('design'), tool('web_enable'), tool('web_search', false), tool('fetch_content', false)],
  offered: [{ extra: 'design', title: 'Mock pages', state: 'own', ready: true, from: 'pi-impeccable 1 · from your Pi', text: 'Mocks.', tools: ['design'] },
    { extra: 'web', title: 'Web search', state: 'installed', ready: true, from: 'pi-web-access 1 · installed by rig-roll', text: 'Web.', tools: WEB }] };
const draw = () => setTools(mem);
const count = (o) => /(\d+) of (\d+) on for/.exec(o).slice(1).join('/');
const switches = (o) => (o.match(/<button [^>]*role="switch"[^>]*>/g) || []);
const sw = (o, name) => { const b = switches(o).find((x) => x.includes('aria-label="' + name + '"')); return !b ? 'none' : (b.includes('aria-checked="true"') ? 'on' : 'off') + (b.includes(' disabled') ? ' disabled' : ''); };
const tiles = (o) => ['git_view', 'testhub', 'browser', 'run_checks'].every((n) => sw(o, n) === 'on');
let o = draw();
const r = [];
// Closed: the package's switch, none of its tools; the count has them all.
r.push([sw(o, 'Web search'), sw(o, 'Mock pages'), sw(o, 'web_search'), sw(o, 'design'), count(o), tiles(o), o.includes('Tools: 4 of 5 on')].join(' '));
for (const v of ['names', 'desc', 'params']) {
  S.toolView = v; S.openTools = { web: true, design: true }; o = draw();
  const tools = switches(o).filter((x) => !/aria-label="(Web search|Mock pages)"/.test(x));
  r.push([v, WEB.map((n) => sw(o, n)).join(','), sw(o, 'design'), count(o), tools.length, o.includes('q_web_search'), o.includes('q_source_check')].join(' '));
}
mem.toolsOff = ['source_check', 'extra:web', 'extra:design']; S.toolView = 'names'; o = draw();
r.push([sw(o, 'Web search'), sw(o, 'web_search'), sw(o, 'design'), sw(o, 'impeccable'), count(o), o.includes('Off with Mock pages.'), tiles(o)].join(' '));
mem.toolsOff = ['design']; o = draw();
r.push([sw(o, 'Mock pages'), sw(o, 'design'), sw(o, 'impeccable'), o.includes('Off while the design tool is off.')].join(' '));
mem.offered[1] = { extra: 'web', title: 'Web search', state: 'none', ready: false, from: 'pi-web-access 1 · not installed', text: 'Web.', tools: WEB }; o = draw();
r.push([sw(o, 'Web search'), sw(o, 'web_search'), o.includes('>Install</button>'), o.includes('Web.')].join(' '));
console.log(r.join('\n'));
`
	want := `on on none none 10/11 true true
names on,off,on,on,on on 10/11 11 false false
desc on,off,on,on,on on 10/11 11 false false
params on,off,on,on,on on 10/11 11 true false
off off disabled off disabled off disabled 4/11 true true
on off off disabled true
none none true true`
	if got := node(t, js); got != want {
		t.Fatalf("the page:\n got %s\nwant %s", got, want)
	}
}

// team_seat set with toolsOff switches a whole package off for one member.
func TestTheLeadSwitchesAPackageOff(t *testing.T) {
	e := startLead(t)
	e.lead("team_seat", map[string]any{"action": "set", "member": "builder", "toolsOff": []string{"extra:web"}, "reason": "no web for this work"})
	for _, m := range e.f().Members() {
		if want := m.Name == "builder"; slices.Contains(m.ToolsOff, "extra:web") != want {
			t.Fatalf("%s: %v", m.Name, m.ToolsOff)
		}
	}
}

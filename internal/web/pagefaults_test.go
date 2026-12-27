package web

import (
	"encoding/json"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// Every way to change team drops the Settings window, its forms and a typed
// member name, so Save cannot write them to the next team. What was typed in
// a chat is there on return, and so is an unsaved prompt.
func TestEveryWayToAnotherTeamLeavesNothingToSave(t *testing.T) {
	src := pageScript(t)
	js := ""
	for _, n := range []string{"forgetTeam", "teamSwitched", "serverOf", "readAddress", "viewOf", "enter", "openFactory", "leaveFactory", "typedSomething", "loadPrompt", "promptChanged"} {
		js += fn(t, src, n)
	}
	js += `
const VIEWS = []; let facES = null;
const localStorage = { getItem: () => null, setItem() {} };
const location = { pathname: '/', search: '' };
const history = { pushState() {}, replaceState() {} };
const document = { querySelectorAll: () => [] };
const S = { view: 'factory', fid: 'a', lastFid: 'a', m: 'builder', boxes: {}, drafts: {}, atts: {}, keptPrompts: {}, open: {}, items: {} };
const PROMPT_SECS = [['role'], ['avoid']];
const server = { sections: { role: 'build', avoid: '' } };
const api = async () => JSON.parse(JSON.stringify(server));
let toasts = 0; const toast = () => { toasts++; };
const home = () => openFactory('a', 'builder', '');
const ways = {
  back: () => { location.pathname = '/f/b'; readAddress(); enter(); },
  open: () => openFactory('b', 'builder', ''),
  removed: () => leaveFactory(),
};
(async () => {
  for (const [name, way] of Object.entries(ways)) {
    home();
    Object.assign(S, { settings: 'schedules', sch: { id: 'SC-1', text: 'for A' }, agName: 'Ada', agNameFor: 'builder', setBack: 'builder' });
    S.drafts.builder = 'typed';
    way();
    const left = [S.settings, S.sch, S.agName, S.setBack].filter(Boolean);
    home();
    console.log(name, left.length, S.drafts.builder);

    S.settings = 'prompt'; await loadPrompt();
    S.prompt.sections.role = 'mine'; S.prompt.dirty = true;
    toasts = 0; way();
    const gone = !S.settings && !S.prompt, said = toasts, counts = typedSomething();
    home();
    server.sections.avoid = 'changed meanwhile ' + name;
    S.settings = 'prompt'; await loadPrompt();
    console.log(gone, said, counts, S.prompt.sections.role, '|', S.prompt.sections.avoid, '|', S.prompt.dirty);
    S.settings = null; S.prompt = null;
    console.log(typedSomething() === !!S.drafts.builder);
  }
  // The same team, as Back inside it: Settings stays.
  home(); S.settings = 'agent'; location.pathname = '/f/a'; readAddress(); enter(); console.log(S.settings);
})();
`
	want := ""
	for _, name := range []string{"back", "open", "removed"} {
		want += name + " 0 typed\ntrue 1 true mine | changed meanwhile " + name + " | true\ntrue\n"
	}
	want += "agent"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// After Build and restart the page does not reload over what was typed
// meanwhile: it shows the Reload bar. With nothing typed it reloads.
func TestBuildAndRestartKeepsWhatWasTyped(t *testing.T) {
	got := appSign(t, fn(t, pageScript(t), "rebuild")+`
const build = async (rev) => {
  server = { state: 'building', page: S.pageV, running: S.app.running }; await rebuild(); await tick();
  server = { state: 'idle', newer: 0, page: rev, running: { revision: rev } }; await tick();
};
server = { state: 'idle', newer: 1, page: 'p1', running: { revision: 'p1' } }; await loadApp();
typedSomething = () => true;
await build('p2'); seen.push('stale ' + S.stale);
typedSomething = () => false;
await build('p3');
`)
	want := "Update · 1 new | Building… | Rebuild | stale true | Building… | RELOAD"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A merge card shows the changes of each file that is opened, and a later
// card of the same task reads them again.
func TestAMergeCardShowsEachFilesChanges(t *testing.T) {
	js := treeJS + fn(t, pageScript(t), "filesBox") + `
const S = { fid: 'a' }, diffLine = (l) => l;
let build = 'first', renders = 0;
const render = () => { renders++; };
const api = async () => ({ files: ['a.go', 'b.go'].map((path) => ({ path, patch: build + ' ' + path })) });
const card = (id) => ({ id, files: [{ path: 'a.go', added: 1, removed: 0 }, { path: 'b.go', added: 1, removed: 0 }] });
const tick = () => new Promise((r) => setImmediate(r));
// The row's own click: only a render redraws.
const openRow = async (dec, i) => {
  const tree = () => filesBox(dec, { id: 'T-1' });
  const before = renders;
  all(tree(), (n) => n.tag === 'summary')[i].props.onclick({ preventDefault: () => {} });
  await tick();
  if (renders === before) return 'not drawn again';
  return text(all(all(tree(), (n) => n.tag === 'details')[i], (n) => n.tag === 'pre')[0]);
};
(async () => {
  console.log(await openRow(card('D-1'), 0));
  console.log(await openRow(card('D-1'), 1));
  build = 'second';
  console.log(await openRow(card('D-2'), 0));
})();
`
	want := "first a.go\nfirst b.go\nsecond a.go"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A click on a file row holds though the page redraws at once, and a new card
// drawn over the old one has its rows closed: none is left open and empty.
func TestANewMergeCardDrawnOverTheOldHasNoOpenEmptyRow(t *testing.T) {
	src := pageScript(t)
	js := `
class Node {}
class El extends Node {
  constructor(tag) { super(); this.nodeType = 1; this.nodeName = tag.toUpperCase(); this.at = {}; this.childNodes = []; }
  get attributes() { return Object.entries(this.at).map(([name, value]) => ({ name, value })); }
  getAttribute(n) { return n in this.at ? this.at[n] : null; } hasAttribute(n) { return n in this.at; }
  setAttribute(n, v) { this.at[n] = v; } removeAttribute(n) { delete this.at[n]; }
  get lastChild() { return this.childNodes[this.childNodes.length - 1]; }
  appendChild(c) { c.parentNode = this; this.childNodes.push(c); } removeChild(c) { this.childNodes.splice(this.childNodes.indexOf(c), 1); }
  replaceChild(nu, old) { nu.parentNode = this; this.childNodes[this.childNodes.indexOf(old)] = nu; }
}
const textNode = (s) => Object.assign(new Node(), { nodeType: 3, nodeName: '#text', data: s });
const document = { createElement: (t) => new El(t), createTextNode: textNode };
const icon = () => null, I = {}, applyValue = () => {};
` + fn(t, src, "h") + fn(t, src, "element") + fn(t, src, "add") + fn(t, src, "morph") + fn(t, src, "filesBox") + `
const S = { fid: 'a' }, diffLine = (l) => l;
const api = async () => ({ files: ['a.go', 'b.go'].map((path) => ({ path, patch: 'patch ' + path })) });
const card = (id) => ({ id, files: [{ path: 'a.go', added: 1, removed: 0 }, { path: 'b.go', added: 1, removed: 0 }] });
let dec = card('D-1');
const draw = () => filesBox(dec, { id: 'T-1' });
const page = draw(), render = () => morph(page, draw());
const rows = () => page.childNodes.filter((n) => n.nodeName === 'DETAILS');
const words = (n) => n.nodeType === 3 ? n.data : n.childNodes.map(words).join('');
const look = () => rows().map((r) => (r.hasAttribute('open') ? 'open:' : 'closed:') + r.childNodes.filter((n) => n.nodeName === 'PRE').map(words).join('')).join(' ');
// As the browser does it: the click, then, unless the page took it over, the
// row opens or closes itself and says so later. A redraw that was waiting (a
// member's words arriving) runs in between.
const click = async (i) => {
  const r = rows()[i], summary = r.childNodes.find((n) => n.nodeName === 'SUMMARY');
  let taken = false;
  if (summary.__on && summary.__on.click) summary.__on.click({ preventDefault: () => { taken = true; } });
  if (!taken) { if (r.hasAttribute('open')) r.removeAttribute('open'); else r.setAttribute('open', ''); }
  render();
  if (r.__on && r.__on.toggle) r.__on.toggle({ target: { open: r.hasAttribute('open') } });
  await new Promise((done) => setImmediate(done));
  render();
};
(async () => {
  await click(0); await click(1); render(); console.log(look());
  await click(0); console.log(look());
  dec = card('D-2'); render(); console.log(look());
  await click(1); console.log(look());
})();
`
	want := "open:patch a.go open:patch b.go\nclosed: open:patch b.go\nclosed: closed:\nclosed: open:patch b.go"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The Rebuild window counts the members at work in every team, on the home
// page and in a team alike: a restart stops them all.
func TestTheRebuildWindowCountsEveryTeam(t *testing.T) {
	turn := pitest.NewGate(t)
	e := startSelf(t, &fakeUpdater{state: "idle"}, pitest.Rule{Match: "slow", Reply: "ok", Until: turn.File})
	t.Cleanup(turn.Open)
	for _, id := range []string{"self", "other"} {
		e.hub.Factory(id).SayWithMarks("builder", "slow", "", nil, nil, false)
	}
	var st appStatus
	wait(t, "two members at work, one in each team", func() bool {
		_, b := e.do("GET", "/api/app", e.origin(), nil, nil)
		if err := json.Unmarshal([]byte(b), &st); err != nil {
			t.Fatal(err)
		}
		return st.Working == 2
	})
	src := pageScript(t)
	js := treeJS + fn(t, src, "appPanel") + `
const S = { fac: { members: [{ status: 'working' }] }, hub: { factories: [] } };
for (const view of ['home', 'factory']) {
  S.view = view;
  console.log(text(appPanel({ working: 2, running: {} }, false)).match(/\d+ members? (is|are) working now/)[0]);
}
`
	want := "2 members are working now\n2 members are working now"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

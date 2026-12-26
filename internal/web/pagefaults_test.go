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
// As the browser does it: the row opens itself, and only a render redraws.
const openRow = async (dec, i) => {
  const tree = () => filesBox(dec, { id: 'T-1' });
  const before = renders;
  all(tree(), (n) => n.tag === 'details')[i].props.ontoggle({ target: { open: true } });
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

// The Rebuild window counts the members at work in every team, on the home
// page and in a team alike: a restart stops them all.
func TestTheRebuildWindowCountsEveryTeam(t *testing.T) {
	turn := pitest.NewGate(t)
	e := startSelf(t, &fakeUpdater{state: "idle"}, pitest.Rule{Match: "slow", Reply: "ok", Until: turn.File})
	t.Cleanup(turn.Open)
	for _, id := range []string{"self", "other"} {
		e.hub.Factory(id).SayWith("builder", "slow", "", nil, false)
	}
	var st AppStatus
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

package web

import (
	"regexp"
	"strings"
	"testing"
)

// navKeysJS is the page's key listener with the keys that get around it
// W, ?, [ and ]. Three teams, one on a
// server; press answers true for a key the page takes.
func navKeysJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	keys := regexp.MustCompile(`(?s)\ndocument\.addEventListener\('keydown', \(ev\) => \{.*?\n\}\);\n`).FindString(src)
	if keys == "" {
		t.Fatal("the page lacks the keys")
	}
	js := treeJS + strings.Replace(viewsJS(t, src), viewStubs, "\nconst itemsOf = (m) => (S.fac && S.fac.items || []).filter((x) => x.member === m);\n", 1)
	for _, name := range []string{"keyRows", "viewKeys", "navKey", "openNextWaiting", "teamStep",
		"allTeams", "waitingAll", "toggleBar", "hubFactory", "hubLead", "serverOf", "teamSwitched", "forgetTeam", "readAddress", "enter", "openFactory", "openItem", "showColumns",
		"pickMember", "loadFactory", "members", "lead", "anTeam", "loadFailed", "waitsOnYou", "theLead", "slOf", "facPath", "closeButton", "showItem"} {
		js += fn(t, src, name)
	}
	return js + `
const localStorage = { getItem: () => null, setItem() {} };
const SL = { open: ['Open'], waiting: ['Waiting on you'], done: ['Done'] }, ENDED = {};
let keydown; const document = { addEventListener: (_, f) => { keydown = f; }, activeElement: null };
` + keys + `
const member = (name, key) => ({ name, key, lead: key === 1, displayName: name });
const team = (name, ...others) => ({ name, status: 'idle', waiting: [], items: [], members: [member('lead', 1), ...others.map((n, i) => member(n, i + 2))] });
const teams = { a: team('A', 'builder'), b: team('B', 'reviewer'), 's~c': team('C', 'analyst') };
const S = { view: 'factory', fid: 'a', lastFid: 'a', m: 'lead', open: {}, mode: 'tasks', items: {}, app: {}, boxes: {}, drafts: {}, atts: {}, nf: {} };
S.hub = { waiting: [], factories: Object.entries(teams).map(([id, f]) => ({ id, name: f.name, members: f.members })) };
const calls = [], location = { host: 'here', pathname: '/', search: '' };
const api = async (method, path) => {
  calls.push(method + ' ' + path);
  const f = teams[decodeURIComponent(path.split('/')[3])];
  if (!f) throw Object.assign(new Error('away'), { status: 502, data: { unreachable: true } });
  return JSON.parse(JSON.stringify(f));
};
let boards = 0, answered = 0, flows = [];
const render = () => {}, focusAfterDraw = () => {}, syncAddress = () => {}, promptKeep = () => false, toast = () => {};
const connectHub = () => {}, connectFactory = () => {}, loadHub = () => {}, loadItem = () => {}, loadBoard = () => { boards++; }, anEnter = () => {};
const walkRows = () => (S.fac && S.fac.items) || [];
const answer = () => { answered++; }, loadFlow = () => { flows.push(S.fid); };
const boardKey = () => false, planEscape = () => false, moreEscape = () => false, pickEscape = () => false, memberEscape = () => false, newConversation = () => {}, setMember = () => {};
const tick = () => new Promise((r) => setTimeout(r, 0));
const press = (key, more) => {
  let hit = false;
  keydown(Object.assign({ key, target: {}, preventDefault: () => { hit = true; } }, more));
  return hit;
};
const at = () => S.fid + ' ' + S.m + ':' + (S.open[S.m] || '-');
const waits = (id, ...cards) => {
  teams[id].status = cards.length ? 'waiting' : 'idle';
  teams[id].waiting = cards.map(([decision, item]) => ({ decision, item }));
};
const start = async () => { await loadFactory(); };
`
}

// W opens what waits on the owner as the top bar's sign does, the next one
// with each press and the first again after the last; with nothing waiting,
// or only a card the Lead holds (never in the waiting list), nothing.
func TestWOpensWhatWaitsOnYou(t *testing.T) {
	js := navKeysJS(t) + `
(async () => {
  teams.a.items = [{ id: 'T-1', member: 'lead' }, { id: 'T-2', member: 'builder' }, { id: 'T-3', member: 'lead', state: 'waiting', wait: 'lead' }];
  S.hub.factories[0].members = teams.a.members;
  await start();
  console.log('nothing', press('w'), at());
  waits('a', ['D-9', 'T-2'], ['D-12', 'T-1']); await loadFactory();
  S.mode = 'board';
  const seen = []; for (const k of ['w', 'W', 'w']) { press(k); seen.push(at()); }
  console.log(seen.join(', '), S.mode);
  // The one just opened is answered: on to the next.
  waits('a', ['D-12', 'T-1']); await loadFactory(); press('w'); console.log('answered', at());
  // The last one is answered: round to the first.
  waits('a', ['D-9', 'T-2'], ['D-12', 'T-1']); await loadFactory();
  press('w'); press('w'); waits('a', ['D-9', 'T-2']); await loadFactory(); press('w'); console.log('round', at());
  press('w'); console.log('only one', at());
  console.log(calls.every((c) => c.startsWith('GET ')), answered);

  // With none here, the first card of another factory; on that factory's page
  // the next press goes on from it.
  waits('a'); await loadFactory(); S.hub.waiting = [];
  console.log('none anywhere', press('w'), at());
  waits('b', ['D-4', 'T-4'], ['D-6', 'T-6']);
  S.hub.waiting = [{ factory: 'b', decision: 'D-4', item: 'T-4' }, { factory: 'b', decision: 'D-6', item: 'T-6' }];
  S.mode = 'board';
  press('w'); await tick(); console.log('elsewhere', at(), S.mode);
  press('w'); console.log('then', at());
})();
`
	want := "nothing false a lead:T-1\n" +
		"a builder:T-2, a lead:T-1, a builder:T-2 tasks\n" +
		"answered a lead:T-1\n" +
		"round a builder:T-2\n" +
		"only one a builder:T-2\n" +
		"true 0\n" +
		"none anywhere false a builder:T-2\n" +
		"elsewhere b lead:T-4 tasks\n" +
		"then b lead:T-6"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// ] and [ go to the next and previous team, round at the ends, in the same
// view, and nothing of the old team stays open.
func TestBracketsGoToTheNextTeam(t *testing.T) {
	js := navKeysJS(t) + `
(async () => {
  await start();
  for (const v of ['tasks', 'chat', 'board', 'analytics']) {
    S.mode = v; boards = 0; const seen = [];
    for (const k of [']', ']', ']', '[']) { press(k); await tick(); seen.push(S.fid + '=' + S.fac.name + '/' + S.mode); }
    console.log(seen.join(' '), boards);
    press(']'); await tick();
  }
  // Analytics asks for the new team's figures.
  S.mode = 'analytics'; S.flow = { fid: 'a', period: 'all' }; S.flowFailed = true; S.an = { seat: 'builder' };
  press(']'); await tick(); anTeam(); console.log('figures', flows.join(), an().seat || 'team');

  const left = () => [S.boardOpen, S.boardAsk, S.boardFound, S.edit, S.otherText, S.flowFailed].map((x) => x || '-').join('');
  const dirty = () => { S.boardOpen = 'T-1'; S.boardFound = 'T-1'; S.edit = { id: 'T-1' }; S.otherText = 'no'; S.flowFailed = true; };
  S.mode = 'board'; dirty(); press(']'); await tick(); console.log('left', left());

  // A team that cannot be reached is passed by the next press.
  S.mode = 'tasks'; press(']'); await tick(); delete teams.b;
  press(']'); await tick(); console.log('away', S.fid, S.fac.error);
  press(']'); await tick(); console.log('on', S.fid, S.fac.name);

  // Option on a Mac, AltGr (Ctrl and Alt) on Windows type the brackets.
  console.log(press(']', { altKey: true }), press('[', { altKey: true, ctrlKey: true }), press(']', { ctrlKey: true }), press(']', { metaKey: true }));
  console.log(calls.every((c) => c.startsWith('GET ')), answered);

  S.hub.factories.length = 1; S.fid = 'a'; console.log('one team', press(']'), press('['));
  S.view = 'home'; console.log('home', press(']'), press('['), S.view);
})();
`
	round := func(v, boards string) string {
		return strings.ReplaceAll("b=B/V s~c=C/V a=A/V s~c=C/V ", "V", v) + boards + "\n"
	}
	// Each round ends on s~c, and one more ] comes back to a.
	want := round("tasks", "0") + round("chat", "0") + round("board", "4") + round("analytics", "0") +
		"figures b team\n" +
		"left ------\n" +
		"away b away\n" +
		"on s~c C\n" +
		"true true false false\n" +
		"true 0\n" +
		"one team false false\n" +
		"home false false home"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// None of the new keys acts in a text box or under Settings or another
// window or panel, but for ? closing its window.
func TestNavKeysWaitWhileTypingOrUnderAWindow(t *testing.T) {
	js := navKeysJS(t) + `
(async () => {
  teams.a.items = [{ id: 'T-1', member: 'lead' }]; waits('a', ['D-1', 'T-1']);
  await start();
  const state = () => JSON.stringify([S.view, S.fid, S.m, S.open, S.mode, S.modal || '']);
  const was = state(), took = [];
  const tryAll = (what, keys, more) => { for (const k of keys) if (press(k, more) || state() !== was) took.push(what + ' ' + k); };
  const keys = ['w', 'W', '?', '[', ']', 'ArrowUp', 'ArrowDown'];
  for (const tagName of ['INPUT', 'TEXTAREA', 'SELECT']) tryAll(tagName, [...keys, '` + "`" + `', '1'], { target: { tagName } });
  for (const [name, value] of [['settings', 'agent'], ['tag', {}], ['linkPop', {}], ['appOpen', true]]) {
    S[name] = value; tryAll(name, keys); S[name] = null;
  }
  S.mode = 'board'; S.boardAsk = {}; const b = state(); for (const k of keys) if (press(k) || state() !== b) took.push('boardAsk ' + k); S.boardAsk = null; S.mode = 'tasks';
  for (const modal of ['new', 'remove', 'skill', 'phone', 'server', 'keys']) {
    S.modal = modal; const m = state();
    for (const k of [...keys, '` + "`" + `', '1']) if (!(modal === 'keys' && k === '?') && (press(k) || state() !== m)) took.push(modal + ' ' + k);
    S.modal = null;
  }
  console.log(took.join(', ') || 'none', calls.every((c) => c.startsWith('GET ')), answered);
})();
`
	if got, want := node(t, js), "none true 0"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// ? opens the list of keys, on the page with no factory too, and ?,
// Esc or Close shuts it. It is the list Settings draws, and it names the keys.
func TestQuestionMarkOpensTheListOfKeys(t *testing.T) {
	js := navKeysJS(t) + `
(async () => {
  await start();
  for (const view of ['factory', 'home']) {
    S.view = view; const seen = [];
    seen.push(press('?'), S.modal, press('?'), S.modal);
    press('?'); seen.push(press('Escape'), S.modal);
    press('?'); all(viewKeys(), (n) => n.props['aria-label'] === 'Close')[0].props.onclick(); seen.push(S.modal);
    console.log(view, seen.join(' '));
  }
  console.log(text(viewKeys()).includes(text(keyRows())));
  for (const r of keyRows().kids) console.log(r.kids.map(text).join(': '));
})();
`
	got := node(t, js)
	for _, line := range []string{
		"factory true keys true  true  \n", "home true keys true  true  \n", "\ntrue\n",
		"1 to 9: Open that member's chat (on Analytics: that seat, and 0 the team)",
		"`: Fold or unfold the bar at the left",
		"[ / ]: Go to the factory above or below, in the same view", "W: Open what waits on you; again for the next one",
		"?: Show this list of keys",
	} {
		if !strings.Contains(got, line) {
			t.Errorf("missing %q in\n%s", line, got)
		}
	}
}

// Every team counts its own tasks, decisions and members: what is typed or
// attached stays with its team, and an open question about a task or a member
// does not show on the next team's.
func TestChangingTeamLeavesNothingForTheNextOne(t *testing.T) {
	src := pageScript(t)
	js := navKeysJS(t) + fn(t, src, "typedSomething") + `
document.querySelectorAll = () => [];
(async () => {
  await start();
  const boxes = () => (S.drafts.lead || '-') + '/' + (S.atts.lead || []).length;
  const seen = [typedSomething()];
  S.drafts.lead = 'for A'; S.atts.lead = [{ path: 'p' }];
  for (const k of [']', '[', ']']) {
    press(k); await tick(); seen.push(S.fid + ' ' + boxes());
    if (S.fid === 'b' && !S.drafts.lead) { seen.push(typedSomething()); S.drafts.lead = 'for B'; }
  }
  console.log(seen.join(', '));

  S.confirmMerge = 'D-5'; S.otherOpen = true; S.later = true; S.copySel = { builder: 'builder-2' }; S.critOpen = { 'crit-T-1-1': true };
  S.openFiles = { 'T-1:a.go': true }; S.findNext = 'T-1'; S.scaleDraft = { builder: 2 }; S.scaleAsk = { role: 'builder' };
  // As the browser's Back does it: no click clears anything on the way.
  location.pathname = '/f/s~c'; readAddress(); enter();
  console.log(JSON.stringify([S.confirmMerge, S.otherOpen, S.later, S.copySel, S.critOpen, S.openFiles, S.findNext, S.scaleDraft, S.scaleAsk]));
})();
`
	want := `false, b -/0, true, a for A/1, b for B/0` + "\n" +
		`["",false,false,{},{},{},"",{},null]`
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// An upload that fails after the team was changed takes its chip and marker
// out of the box it was added to.
func TestAFailedUploadLeavesItsOwnTeamsBox(t *testing.T) {
	src := pageScript(t)
	js := navKeysJS(t)
	for _, name := range []string{"markerOf", "putMarkers", "syncMarks", "boxOf", "syncBox", "farPath", "addFiles"} {
		js += fn(t, src, name)
	}
	js += `
let fail; const fetch = () => new Promise((_, no) => { fail = no; });
const fitBox = () => {};
document.getElementById = () => null;
(async () => {
  await start();
  S.drafts.lead = 'look';
  addFiles([{ name: 'a.png', type: 'image/png', size: 1 }], 'lead');
  const was = S.drafts.lead;
  press(']'); await tick(); S.drafts.lead = 'for B';
  fail(new Error('no')); await tick(); const there = S.drafts.lead + '/' + (S.atts.lead || []).length;
  press('['); await tick();
  console.log([was, there, S.drafts.lead + '/' + S.atts.lead.length].join(', '));
})();
`
	if got, want := node(t, js), "look [image-1], for B/0, look/0"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

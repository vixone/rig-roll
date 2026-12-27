package web

import (
	"strings"
	"testing"
)

// stepJS is the page's code that keeps it in step with the server, with a
// server (LANE holds each task's lane), a clock and timers of its own. Every
// check runs the timers and lists the reads made.
func stepJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	i, j := strings.Index(src, "let hiddenAt = "), strings.Index(src, "document.addEventListener('visibilitychange', tabSeen);")
	if i < 0 || j < i {
		t.Fatal("the page does not watch whether its tab is hidden")
	}
	code := ""
	for _, name := range []string{"soon", "loadFactory", "loadItem", "loadBoard", "rereadList", "farPath", "connectFactory", "onFactoryEvent", "curOpenId", "boardMove", "laneItem", "itemPost", "facPath"} {
		code += fn(t, src, name)
	}
	return `
let clock = 0; Date.now = () => clock;
let timers = [];
const setTimeout = (f) => { timers.push(f); return f; }, clearTimeout = (f) => { timers = timers.filter((x) => x !== f); };
const document = { hidden: false };
let facES = null, toasts = [], reads = [], down = false, refusal = null;
class EventSource { constructor(u) { this.url = u; } close() {} }
function render() {} function toast(m) { toasts.push(m); } function loadApp() {} function followApp() {} function anLive() {} function focusAfterDraw() {}
function hubFactory() { return true; } async function loadHub() {} function loadScale() {}
const LANE = { 'T-1': 'building', 'T-2': 'waiting', 'T-3': 'waiting' };
async function api(method, path, body) {
  reads.push(method === 'GET' ? path.replace('/api/f/team', '') || '/' : 'move ' + body.seen);
  if (down) throw new TypeError('Failed to fetch');
  if (method === 'POST') { const e = new Error(refusal); e.status = 409; e.data = { error: refusal }; throw e; }
  const all = () => Object.keys(LANE).map((id) => ({ id, member: 'lead', lane: LANE[id] }));
  if (path.endsWith('/board')) return { lanes: [], tasks: all() };
  if (path.includes('/items/')) { const id = path.split('/').pop(); return { id, lane: LANE[id] }; }
  return { members: [{ name: 'lead', lead: true }, { name: 'builder' }], items: all() };
}
const S = { app: {}, view: 'factory', fid: 'team', m: 'lead', mode: 'board', open: {}, items: {}, feeds: {}, partial: {}, fac: null, board: null, boardOpen: '', boardAsk: null, listNo: 0 };
const settle = async () => { for (let i = 0; i < 20; i++) await null; };
const run = async () => { await settle(); while (timers.length) { const t = timers; timers = []; t.forEach((f) => f()); await settle(); } const r = reads.sort().join(' ') || 'none'; reads = []; return r; };
const send = (e) => facES.onmessage({ data: JSON.stringify(e) });
const item = (list, id) => send({ kind: 'item', list, item: { id } });
const lanes = (id) => [S.board.tasks, S.fac.items].map((l) => l.find((x) => x.id === id).lane).concat(S.items[id] ? S.items[id].lane : '-').join(' ');
const begin = async () => { connectFactory(); facES.onopen(); S.open.lead = 'T-1'; await loadFactory(); await run(); };
` + code + src[i:j]
}

// A dropped item event: the next one shows the hole, the page reads the list
// once, and the board, the list and the open task are right. The other tasks
// kept in memory are dropped. With no hole it reads only what changed.
func TestADroppedItemEventMakesThePageReadTheListAgain(t *testing.T) {
	js := stepJS(t) + `
(async () => {
  await begin();
  await loadItem('T-3'); reads = [];
  item(41, 'T-2'); console.log('first: ' + await run());
  item(42, 'T-2'); item(43, 'T-2'); console.log('next: ' + await run());
  LANE['T-1'] = 'merging'; // number 44 is lost
  console.log('before: ' + lanes('T-1'));
  item(45, 'T-2'); item(46, 'T-2'); console.log('hole: ' + await run());
  console.log('after: ' + lanes('T-1') + ' ' + Object.keys(S.items));
  item(47, 'T-1'); console.log('then: ' + await run());
})();
`
	want := `first: / /board
next: / /board
before: building building building
hole: / /board /items/T-1
after: merging merging merging T-1
then: / /board /items/T-1`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// After a lost connection the page reads the list again. A new server starts
// its numbers over: the page follows them, does not read in a loop, and sees
// the next hole. A server that does not answer leaves the page as it was.
func TestThePageFollowsTheNumbersAfterALostConnection(t *testing.T) {
	js := stepJS(t) + `
(async () => {
  await begin();
  item(90, 'T-2'); await run();
  facES.onerror(); facES.onerror(); LANE['T-1'] = 'owner';
  down = true; loadFactory(); await run(); down = false;
  console.log('away: ' + lanes('T-1') + ' ' + !!S.fac.error);
  facES.onopen(); console.log('back: ' + await run() + ' | ' + lanes('T-1'));
  item(91, 'T-2'); console.log('same server: ' + await run());
  LANE['T-1'] = 'lead';
  send({ kind: 'reset' }); console.log('reset: ' + await run() + ' | ' + lanes('T-1'));
  item(1, 'T-2'); item(2, 'T-2'); console.log('new numbers: ' + await run());
  item(4, 'T-2'); console.log('hole: ' + await run());
  facES.onopen(); console.log('no loss: ' + await run());
})();
`
	want := `away: building building building false
back: / /board /items/T-1 | owner owner owner
same server: / /board
reset: / /board /items/T-1 | lead lead lead
new numbers: / /board
hole: / /board /items/T-1
no loss: none`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A tab hidden for 60 s or more reads the list again when it is shown; one
// hidden for less does not, and neither does the home page.
func TestATabHiddenForAMinuteReadsTheListAgain(t *testing.T) {
	js := stepJS(t) + `
const away = async (ms) => { document.hidden = true; tabSeen(); clock += ms; document.hidden = false; tabSeen(); return await run(); };
(async () => {
  await begin(); clock = 1000000;
  console.log('59.9 s: ' + await away(59900));
  LANE['T-1'] = 'owner';
  console.log('60 s: ' + await away(60000) + ' | ' + lanes('T-1'));
  tabSeen(); console.log('shown twice: ' + await run());
  S.view = 'home'; console.log('home: ' + await away(90000));
})();
`
	want := `59.9 s: none
60 s: / /board /items/T-1 | owner owner owner
shown twice: none
home: none`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	// A page that was opened in a hidden tab counts from its start.
	js = strings.Replace(stepJS(t), "{ hidden: false }", "{ hidden: true }", 1)
	js = strings.Replace(js, "let clock = 0", "let clock = 5000", 1) + `
(async () => { await begin(); clock += 60000; document.hidden = false; tabSeen(); console.log(await run()); })();
`
	if got := node(t, js); got != "/ /board /items/T-1" {
		t.Fatalf("opened hidden: %s", got)
	}
	if !strings.Contains(pageScript(t), "document.addEventListener('visibilitychange', tabSeen);") {
		t.Fatal("nothing calls tabSeen")
	}
}

// A move from an old board or task view is refused: the page says the
// server's words and shows the lane the task is in now everywhere.
func TestARefusedMoveShowsTheLaneTheTaskIsInNow(t *testing.T) {
	js := stepJS(t) + `
(async () => {
  await begin();
  LANE['T-1'] = 'merging'; refusal = 'T-1 is now in Merging and check.';
  await boardMove(S.board.tasks[0], 'owner', false);
  console.log('board: ' + await run() + ' | ' + lanes('T-1') + ' | ' + toasts.pop());
  LANE['T-1'] = 'lead'; refusal = 'T-1 is now in Waiting on the Lead.';
  await laneItem(S.items['T-1'], 'owner');
  console.log('task: ' + await run() + ' | ' + lanes('T-1') + ' | ' + toasts.pop());
})();
`
	want := `board: / /board /items/T-1 move building | merging merging merging | T-1 is now in Merging and check.
task: / /board /items/T-1 move merging | lead lead lead | T-1 is now in Waiting on the Lead.`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A read changes the server's lists only: the open task, the panel, a
// question, menus and everything typed stay.
func TestReadingTheListAgainKeepsWhatIsOpenAndTyped(t *testing.T) {
	js := stepJS(t) + `
(async () => {
  await begin();
  Object.assign(S, { m: 'builder', boardOpen: 'T-1', boardAsk: { card: S.board.tasks[1], to: 'blocked', need: 'T-', asksNeed: true }, moreOpen: true, filter: 'open',
    boardUnfold: { done: true }, drafts: { 'c:lead': 'half a sen' }, atts: { 'c:lead': [{ name: 'a.png' }] }, otherOpen: true, otherText: 'No, bec', edit: { id: 'T-1', title: 'New ti' } });
  S.open.builder = 'T-3'; S.items['T-3'] = { id: 'T-3' };
  const data = ['fac', 'board', 'items', 'listNo'];
  const mine = () => JSON.stringify(Object.keys(S).filter((k) => !data.includes(k)).sort().map((k) => [k, S[k]]));
  const before = mine(); let missing = false;
  LANE['T-1'] = 'lead'; rereadList();
  missing = !S.items['T-1'] || !S.items['T-3']; // the open tasks stay drawn while they are read
  console.log(await run(), mine() === before, missing, lanes('T-1'));
})();
`
	if got, want := node(t, js), "/ /board /items/T-1 /items/T-3 true false lead lead lead"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A redraw after a read changes the elements in place: the field the owner
// types in keeps its words and cursor, a scrolled list its place, an open
// details stays open.
func TestARedrawKeepsTheFieldTheScrollAndOpenDetails(t *testing.T) {
	js := `
class El {
  constructor(tag, attrs = {}, kids = [], value) { this.nodeType = 1; this.nodeName = tag; this.at = { ...attrs }; this.childNodes = kids; if (value !== undefined) { this.__value = value; this.value = value; } }
  get attributes() { return Object.entries(this.at).map(([name, value]) => ({ name, value })); }
  getAttribute(n) { return n in this.at ? this.at[n] : null; } hasAttribute(n) { return n in this.at; }
  setAttribute(n, v) { this.at[n] = v; } removeAttribute(n) { delete this.at[n]; }
}
const text = (s) => ({ nodeType: 3, nodeName: '#text', data: s });
const view = (lane, typed) => new El('DIV', {}, [new El('SPAN', { title: lane }, [text(lane)]), new El('INPUT', {}, [], typed), new El('DETAILS'), new El('DIV', { id: 'task-list' })]);
const page = view('Building', ''), [, field, details, list] = page.childNodes;
const document = { activeElement: field };
field.value = 'half a sen'; field.selectionStart = 4; list.scrollTop = 300; details.at.open = '';
` + fn(t, pageScript(t), "morph") + `
morph(page, view('Merging', ''));
const now = page.childNodes;
console.log(now[0].childNodes[0].data, now[1] === field, field.value, field.selectionStart, now[3].scrollTop, now[2].hasAttribute('open'));
`
	if got, want := node(t, js), "Merging true half a sen 4 300 true"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

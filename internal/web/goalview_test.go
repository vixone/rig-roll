package web

import (
	"regexp"
	"testing"
)

// A goal is one card and one row; its page lists its pieces.

// goalJS is a goal with a piece in every state, as the server tells it.
const goalJS = `
const PIECES = [
  { key: 'p1', id: 'T-2', title: 'Parser <b>', state: 'done', worker: 'Builder-1', cost: 1.5 },
  { key: 'p2', id: 'T-3', title: 'Printer', state: 'working', worker: 'Builder-2', needs: ['T-2'] },
  { key: 'p3', id: 'T-4', title: 'Docs', state: 'trouble', cost: 0.25 },
  { key: 'p4', title: 'Later', state: 'waiting', needs: ['p3'] },
  { key: 'p5', id: 'T-6', title: 'Gone', state: 'dropped' },
];
const GOAL = { done: 1, total: 4, spent: 4.1, cap: 20, lane: 'blocked', pieces: PIECES };
`

func TestAGoalIsOneRowAndOneCard(t *testing.T) {
	src := pageScript(t)
	side := sideJS(t, src) + fn(t, src, "goalLine") + fn(t, src, "money") + fn(t, src, "lineMoves") + goalJS + `
const goal = { id: 'T-1', member: 'lead', title: 'All of it', state: 'open', phase: 'stopped', place: 'Blocked', needs: [{ id: 'T-3' }], goal: GOAL };
const S = { fid: 'f', m: 'lead', mode: 'tasks', jump: '', unfold: {}, open: {}, fac: { items: [goal,
  { id: 'T-2', member: 'lead', title: 'Parser', state: 'done', partOf: 'T-1' },
  { id: 'T-3', member: 'lead', title: 'Printer', state: 'waiting', partOf: 'T-1', queue: 1 },
  { id: 'T-7', member: 'lead', title: 'Plain', state: 'open', queue: 2 },
  { id: 'T-8', member: 'lead', title: 'Plain two', state: 'open', queue: 3 }] } };
function lead() { return 'lead'; } function itemsOf(m) { return S.fac.items.filter((x) => x.member === m); }
function members() { return []; } function curOpenId() { return ''; } function newConversation() {}
console.log(shows(draw()));
console.log(by(draw(), 'task-list') && all(draw(), (n) => n.attrs['data-item'] === 'T-1').map(words).join());
// Queue numbers count pieces, so a task behind only pieces can still go first.
console.log([lineMoves(S.fac.items, 'T-7'), lineMoves(S.fac.items, 'T-8')].map((m) => Object.entries(m).join(';')).join(' '));
S.jump = 't-3'; console.log(shows(draw()));
`
	want := "In progress1: T-1 | Up next2: T-7 T-8\n" +
		"T-1All of it1 of 4 done · $4.10 of $20\n" +
		"first,true;down,T-8 first,true;up,T-7\n" +
		"Part of a task1: T-3"
	if got := node(t, side); got != want {
		t.Errorf("the list:\n%s\nwant\n%s", got, want)
	}

	board := waitsJS(t) + fn(t, src, "goalLine") + fn(t, src, "money") + goalJS + `
const c = card({ id: 'T-1', why: 'Blocked: it needs T-3, T-4 merged first.', needs: [{ id: 'T-3', place: 'Building' }], goal: GOAL });
console.log(why(c) + ' | ' + list(c));
const cols = [{ id: 'blocked', cards: [{ id: 'T-1', title: 'All of it', goal: GOAL }, { id: 'T-9', title: 'Other' }] }];
for (const q of ['T-3', 't-6', 'T', 'T-99']) { S.jump = q; console.log(boardHits(cols)[0].cards.map((x) => x.id).join(' ') || '-'); }
`
	want = "1 of 4 done · $4.10 of $20 | -\nT-1\nT-1\nT-1 T-9\n-"
	if got := node(t, board); got != want {
		t.Errorf("the board:\n%s\nwant\n%s", got, want)
	}
}

func TestAPieceThatAsksShowsItsGoalAsWaiting(t *testing.T) {
	src := pageScript(t)
	js := atTagJS(t, src) + `
const goal = (ask, state) => ({ state: state || 'open', goal: { ask } });
console.log([goal(true), goal(false), goal(true, 'done')].map((it) => slOf(it)[0]).join(', '));
`
	if got, want := node(t, js), "Waiting on you, Open, Done"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestAGoalsPageListsItsPiecesAndHasStopAndContinue(t *testing.T) {
	src := pageScript(t)
	js := treeJS + paneJS(t, src) + fn(t, src, "goalBox") + fn(t, src, "goalLine") + fn(t, src, "money") + goalJS + `
const PIECE_STATES = ` + pieceStates(t, src) + `;
const LEAD = { name: 'lead', lead: true, displayName: 'Lead', copies: [] }, lead = () => 'lead';
const S = { m: 'lead', critOpen: {}, items: {}, otherText: '', fac: { items: [] } };
let open = 'T-1', opened = [], sent = [], asked = [], shown = [], yes = true;
function curOpenId() { return open; } function members() { return [LEAD]; }
function slOf() { return ['Open', '', '']; } function memberLook() { return { color: '', tint: '' }; }
function blockColor() { return ''; } function blockTo() { return ''; } function nameOf(x) { return x; }
function canEditTask() { return false; } function canRenameTask() { return false; } function lineMoves() { return {}; }
function stateButton(it) { return it.state === 'done' ? 'Reopen' : 'Stop'; }
function criteriaBox() { return null; } function metWords() { return ''; } function doneForGood() { return false; }
function linkify(x) { return x; } function md(x) { return x; } function waitList() { return h('div', { class: 'waits' }); }
function openItem(m, id) { opened.push(id); } function setItemState(id, s) { sent.push(id + ' ' + s); } function continueItem(id) { sent.push(id + ' continue'); }
function confirm(q) { asked.push(q); return yes; } function render() {} function showOnBoard(it) { shown.push(it.id + ' ' + it.lane); }
const item = (more) => Object.assign({ id: 'T-1', kind: 'conversation', member: 'lead', title: 'All', state: 'open', lane: 'blocked', run: { step: 'start' }, blocks: [] }, more);
const line = (more) => Object.assign({ id: 'T-1', summary: 'Pieces are at work.', needs: [{ id: 'T-3' }], limit: 'a limit', goal: GOAL }, more);
const draw = (it, l) => { open = it.id; S.items[it.id] = it; S.fac.items = l ? [l] : []; return centrePane(LEAD, {}); };
const byId = (v, id) => all(v, (n) => n.props.id === id);
const buttons = (v) => all(v, (n) => n.tag === 'button' && n.props.class === 'gbtn small').map(text).join(',') || '-';

const v = draw(item(), line());
console.log(text(all(v, (n) => n.props.id === 'goal')[0].kids[0]) + ' | ' + all(byId(v, 'goal')[0], (n) => n.tag === 'p').length);
for (const li of all(v, (n) => n.tag === 'li' && n.props['data-piece'])) console.log(li.kids[0].tag + ': ' + li.kids[0].kids.filter(Boolean).map(text).join(' | '));
console.log(all(v, (n) => n.props.class === 'waits').length + ' ' + byId(v, 'limit-why').length);
all(v, (n) => n.props['data-piece'] === 'T-3')[0].kids[0].props.onclick();
console.log(opened.join());
console.log(text(byId(draw(item(), line({ goal: Object.assign({}, GOAL, { why: 'Resting until 14:00.' }) })), 'goal-why')[0]));
// Its own line shows once every piece is in: check, review and merge. While
// pieces are at work it only names them, and they are listed anyway.
console.log(text(byId(draw(item(), line({ goal: Object.assign({}, GOAL, { done: 4 }) })), 'goal')[0].kids[1]));

// Stop goal asks first; a stopped goal has Continue, not Reopen.
console.log(buttons(v));
yes = false; byId(v, 'stop-goal')[0].props.onclick();
yes = true; byId(v, 'stop-goal')[0].props.onclick();
console.log(asked.length + ' ' + sent.join());
sent = [];
const stopped = draw(item({ state: 'done', lane: 'stopped', run: { step: 'start', paused: 'stopped' } }), line({ goal: Object.assign({}, GOAL, { stopped: true }) }));
console.log(buttons(stopped));
all(stopped, (n) => n.tag === 'button' && text(n) === 'Continue')[0].props.onclick();
console.log(sent.join());
console.log(buttons(draw(item({ state: 'done', lane: 'done' }), line())));
// From the archive the view comes with the task.
console.log(all(draw(item({ state: 'done', lane: 'done', archived: true, view: GOAL })), (n) => n.props['data-piece']).length);

// A piece leads back to its goal, also on the Board.
const piece = item({ id: 'T-3', partOf: 'T-1' });
open = 'T-3'; S.items['T-3'] = piece; S.fac.items = [line(), { id: 'T-3', partOf: 'T-1' }];
const p = centrePane(LEAD, {});
opened = []; byId(p, 'part-of')[0].props.onclick(); byId(p, 'on-board')[0].props.onclick();
console.log(opened.join() + ' | ' + shown.join() + ' | ' + byId(p, 'goal').length);

// A task that is no goal is as it was.
const plain = draw(item({ run: { step: 'start', paused: 'stopped' } }), { id: 'T-1', needs: [{ id: 'T-3' }], limit: 'a limit' });
console.log(all(plain, (n) => n.props.class === 'waits').length + ' ' + byId(plain, 'limit-why').length + ' ' + buttons(plain) + ' ' + byId(plain, 'goal').length);
`
	want := `1 of 4 done · $4.10 of $20 | 1
button: T-2 | Parser <b>Done · Builder-1 · $1.50
button: T-3 | PrinterWorking · Builder-2 · needs T-2 · $0.00
button: T-4 | DocsIn trouble · $0.25
div: p4 | LaterWaiting · needs p3
button: T-6 | GoneDropped · $0.00
0 0
T-3
Resting until 14:00.
Pieces are at work.
Stop goal
2 T-1 done
Continue
T-1 continue
-
5
T-1 | T-1 blocked | 0
1 1 Continue 0`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func pieceStates(t *testing.T, src string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^const PIECE_STATES = (.*);$`).FindStringSubmatch(src)
	if m == nil {
		t.Fatal("the page has no PIECE_STATES")
	}
	return m[1]
}

func TestAGoalOpensAtItsTopUnlessACardWaits(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "opensAtTop") + `
const S = { fac: { items: [{ id: 'T-1', goal: {} }, { id: 'T-2' }] }, items: { 'T-1': {}, 'T-2': {}, 'T-3': { view: {} } } };
console.log(['T-1', 'T-2', 'T-3'].map(opensAtTop).join());
S.items['T-1'] = { decisions: [{ answer: 'Yes' }, {}] };
console.log(opensAtTop('T-1'));
`
	if got, want := node(t, js), "true,false,true\nfalse"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// Through openItem and draw: a goal opens at its top, also from its own page's
// "Part of"; a task and a goal with a card open at their latest point.
func TestOpeningAGoalScrollsToItsTop(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "opensAtTop") + fn(t, src, "openItem") + fn(t, src, "draw") + `
const ce = { scrollTop: 0, scrollHeight: 2000, clientHeight: 500 }, app = { firstChild: {} };
const document = { getElementById: (id) => id === 'centre-scroll' ? ce : id === 'app' ? app : null, querySelector: () => null, documentElement: { style: {} } };
const CSS = { escape: (x) => x };
const S = { view: 'factory', m: 'lead', open: {}, centreShown: '', fac: { items: [{ id: 'T-1', goal: {} }, { id: 'T-2' }, { id: 'T-3', goal: {} }] },
  items: { 'T-1': {}, 'T-2': {}, 'T-3': { decisions: [{}] } } };
function h() { return {}; } function behind() {} function viewFactory() {} function viewHome() {} function viewLinking() {}
function keepChosen(f) { f(); } function keepFocus(f) { f(); } function morph() {} function fitBoxes() {} function planPlace() {} function anAfter() {}
function promptKeep() { return false; } function showColumns() {} function loadItem() {} function syncAddress() {} function pref() {}
function viewNotices() { return null; } function sawCard() {}
function curOpenId() { return S.open[S.m]; } function render() { draw(); }
let queued;
for (const id of ['T-1', 'T-2', 'T-1', 'T-3']) { openItem('lead', id); console.log(id + ' ' + ce.scrollTop); ce.scrollTop = 700; }
// Scrolled up, a redraw leaves it there.
draw(); console.log(ce.scrollTop);
`
	if got, want := node(t, js), "T-1 0\nT-2 2000\nT-1 0\nT-3 2000\n700"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

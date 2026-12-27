package web

import (
	"regexp"
	"strings"
	"testing"
)

// sideJS is the window of Jump to a task cut from the page, with its real
// groups; shows(pane) lists the groups it drew with their rows.
func sideJS(t *testing.T, src string) string {
	t.Helper()
	js := wrapJS + strings.Join(regexp.MustCompile(`(?m)^const (DONE_SHOWN|VIEWS|ENDED|SL) = .*$`).FindAllString(src, -1), "\n") + "\n"
	for _, name := range []string{"taskGroups", "groupRows", "jumpHit", "jumpWhole", "foundGroups", "foundItems", "jumpClear", "walkRows", "firstShown", "openHolds", "waitsOnYou", "lineOrder", "lineTag",
		"taskRow", "rowEnd", "cardWord", "workTag", "checkMin", "seatOf", "viewJump", "openJump", "theLead", "setMode"} {
		js += fn(t, src, name)
	}
	return js + `
const slOf = (it) => [it.state === 'waiting' ? 'Waiting on you' : it.state === 'done' ? 'Done' : 'Open', '#fff', '#000'];
const words = (n) => typeof n === 'object' ? n.kids.map(words).join('') : String(n);
const by = (p, id) => all(p, (n) => n.props.id === id)[0];
const draw = () => h('div', null, viewJump());
const groups = (p) => all(p, (n) => n.props['data-group']);
const head = (g) => g.kids[0];
const rowsOf = (n) => all(n, (x) => x.props['data-item']).map((x) => x.props['data-item']).join(' ');
const shows = (p) => groups(p).map((g) => words(head(g)) + ': ' + rowsOf(g)).join(' | ');
const notes = () => all(draw(), (n) => n.tag === 'p').map(words).join('|');
`
}

// openListJS is those tasks and every way of opening one. The
// team: the Lead has a task in each state; Builder's are all finished.
func openListJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	keys := regexp.MustCompile(`(?s)\ndocument\.addEventListener\('keydown', \(ev\) => \{.*?\n\}\);\n`).FindString(src)
	partOf := regexp.MustCompile(`id: 'part-of', [^\n]*?onclick: (\(\) => followTask\(it\.parent \|\| it\.partOf\)) \}`).FindStringSubmatch(src)
	if keys == "" || partOf == nil {
		t.Fatal("the page lacks the keys or the Part of link")
	}
	js := sideJS(t, src)
	for _, f := range []string{"pickMember", "showColumns", "openItem", "showItem", "openFactory", "forgetTeam", "readAddress", "address", "syncAddress", "viewOf",
		"loadFactory", "openCard", "closeCard", "followTask", "backToCard", "boardStop", "boardTask", "showOlder", "openOlder", "send"} {
		js += fn(t, src, f)
	}
	return js + `
const part = (id) => { const it = { parent: id }; return (` + partOf[1] + `)(); };
let keydown; const document = { addEventListener: (_, f) => { keydown = f; }, getElementById: () => null, querySelector: () => null };
` + keys + `
const location = { pathname: '/', search: '' };
const history = { pushState: () => {}, replaceState: () => {} };
const MS = [{ name: 'lead', displayName: 'Lead', lead: true }, { name: 'builder', displayName: 'Builder' }];
const task = (id, member, state, phase) => ({ id, member, state, phase, title: 'Task ' + id, kind: member === 'lead' ? 'conversation' : 'stage' });
const ITEMS = () => [
	task('T-1', 'lead', 'open', 'backlog'), task('T-2', 'lead', 'open', 'running'), task('T-3', 'lead', 'waiting', 'owner'), task('T-4', 'lead', 'done', 'done'),
	task('S-1', 'builder', 'done', 'done'), task('S-2', 'builder', 'done', 'done'),
];
const S = { hub: { waiting: [] }, drafts: {}, atts: {}, copySel: {} };
const members = () => MS, lead = () => 'lead', cur = () => MS.find((m) => m.name === S.m), curOpenId = () => S.open[S.m] || '';
const itemsOf = (m) => ((S.fac && S.fac.items) || []).filter((it) => it.member === m);
let sent = null, made = 0;
const api = async (method) => method === 'POST' ? sent : { members: MS, items: ITEMS() };
const render = () => {}, loadItem = () => {}, newConversation = () => { made++; }, enter = () => {}, loadApp = () => {}, syncBox = () => {}, loadBoard = () => {}, anEnter = () => {};
const promptKeep = () => false, hubLead = () => 'lead', toast = (m) => console.log('toast ' + m), focusAfterDraw = () => {}, loadOlder = () => {}, focusSay = () => {};
const fresh = () => { Object.assign(S, { view: 'factory', fid: 'a', m: 'lead', mode: 'tasks', jumpAll: false, modal: null, jump: '', open: {}, items: {}, boardOpen: '', app: 1, fac: { members: MS, items: ITEMS() } }); };
fresh();
const state = () => curOpenId() + ' of ' + walkRows().map((x) => x.id).join(' ');
const key = (k) => keydown({ key: k, target: {}, preventDefault: () => {} });
`
}

// The window holds every task of the Lead in a group that says what it is
// doing, the ones waiting on the owner first, the Backlog and the finished
// ones last. With nothing typed it draws no group.
func TestTheListGroupsTheTasks(t *testing.T) {
	js := openListJS(t) + `
console.log(notes() + ' [' + shows(draw()) + ']');
S.jump = 'task'; console.log(shows(draw()));
`
	want := "Type a task’s number or words from its title. []\n" +
		"Waiting on you1: T-3 | In progress1: T-2 | Backlog1: T-1 | Done1: T-4"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A task in line, a blocked one and a stopped one have groups of their own
// words: next with its place in line, and what stopped or is stuck.
func TestTheListSaysWhatIsNextAndWhatStopped(t *testing.T) {
	js := openListJS(t) + `
const it = (id, more) => Object.assign(task(id, 'lead', 'open', 'running'), more);
S.fac.items = [it('T-1', { phase: 'not-started', queue: 2 }), it('T-2', { phase: 'not-started', queue: 1 }), it('T-3', { phase: 'stopped', place: 'Blocked', needs: [{ id: 'T-9', met: false }] }),
  it('T-4', { phase: 'stopped' }), it('T-5', { stuck: true }), it('T-6', { atWork: { kind: 'check' } }), it('T-7', {})];
S.jump = 'task'; console.log(shows(draw()));
console.log(all(draw(), (n) => n.props.class === 'sb-end').map(words).join(', '));
`
	want := "In progress2: T-6 T-7 | Up next3: T-2 T-1 T-3 | Stopped2: T-4 T-5\n" +
		"checking, next, 2, waits, stopped, stuck"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A task of another member that waits on the owner is in the first group
// too, and a click opens it in its own member's chat and shuts the window.
func TestAMembersCardIsUnderWaitingOnYou(t *testing.T) {
	js := openListJS(t) + `
S.fac.items.push(task('S-3', 'builder', 'waiting', 'owner'));
S.jump = 'task'; openJump(); console.log(rowsOf(groups(draw())[0]));
all(draw(), (n) => n.props['data-item'] === 'S-3')[0].props.onclick(); console.log(S.m, curOpenId(), S.modal);
`
	if got, want := node(t, js), "T-3 S-3\nbuilder S-3 null"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Opening a team opens its first task, waiting ones first. Choosing a member
// goes to its chat; the tasks stay the Lead's.
func TestATeamOpensOnItsFirstTask(t *testing.T) {
	js := openListJS(t) + `
(async () => {
openFactory('b', '', ''); S.fac = null; await loadFactory(); console.log(state());
pickMember('builder'); console.log(S.mode, S.m, walkRows().map((x) => x.id).join(' '));
setMode('tasks'); console.log(S.m, curOpenId());
})();
`
	want := "T-3 of T-3 T-2\nchat builder T-3 T-2\nlead T-3"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Done draws its newest ones, and the rest on a click; the open task is
// drawn however old it is. Opening the window again starts with the newest.
func TestDoneShowsItsNewest(t *testing.T) {
	js := openListJS(t) + `
S.fac.items = [...Array(40).keys()].map((i) => task('T-' + (100 + i), 'lead', 'done', 'done'));
S.open.lead = 'T-139'; S.jump = 'task';
const n = () => all(draw(), (x) => x.props['data-item']).length;
console.log(n(), rowsOf(draw()).endsWith('T-129 T-139'), words(by(draw(), 'done-all')));
by(draw(), 'done-all').props.onclick(); console.log(n(), !!by(draw(), 'done-all'));
openJump(); console.log(n());
`
	if got, want := node(t, js), "31 true Show all 40\n40 false\n31"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Jump to a task finds by id or by words in any order. What it finds stands
// in its group, so the state shows; the whole id comes first. A piece of a
// task's work is no task: only its id finds it.
func TestJumpFindsAnyTask(t *testing.T) {
	js := openListJS(t) + `
S.fac.items = [task('S-14', 'builder', 'done', 'done'), task('T-14', 'lead', 'done', 'done'), task('T-1', 'lead', 'open', 'backlog')];
S.fac.items[0].title = 'Build for the red login page'; S.fac.items[1].title = 'Login page: a red button'; S.fac.items[2].title = 'Other';
S.fac.items.push(task('T-15', 'lead', 'open', 'running')); S.fac.items[3].title = 'Login page: a blue button';
for (const q of ['t-1', 't-14', 'page login', 'LOGIN red', 's-14', 'plum']) { S.jump = q; console.log(q + ' = ' + shows(draw()) + notes()); }
S.jump = 'login'; console.log(walkRows().map((x) => x.id).join(' '), !!by(draw(), 'jump-older'));
jumpClear(); console.log('[' + S.jump + '] ' + shows(draw()) + walkRows().map((x) => x.id).join(' '));
`
	want := "t-1 = Backlog1: T-1 | In progress1: T-15 | Done1: T-14\n" +
		"t-14 = Done1: T-14\n" +
		"page login = In progress1: T-15 | Done1: T-14\n" +
		"LOGIN red = Done1: T-14\n" +
		"s-14 = Part of a task1: S-14\n" +
		"plum = No task holds “plum”.\n" +
		"T-15 T-14 false\n" +
		"[] T-15"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A task just sent opens, wherever it stands.
func TestSendingANewTask(t *testing.T) {
	js := openListJS(t) + `
(async () => {
const make = async (phase) => { fresh(); S.later = phase === 'backlog'; S.drafts['c:lead'] = 'do it'; sent = { item: 'T-9' }; await send('reply'); S.fac.items.push(task('T-9', 'lead', 'open', phase)); console.log(state(), S.later); };
loadFactory = () => {};
await make('not-started');
await make('backlog');
})();
`
	want := "T-9 of T-3 T-2 T-9 false\nT-9 of T-3 T-2 T-9 false"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// j and k walk the tasks by their groups; of the Backlog and Done only the
// open one. With words in the box they walk what it finds. With the open
// task not among them, both open the first.
func TestKeysWalkTheShownList(t *testing.T) {
	js := openListJS(t) + `
const walk = (keys) => keys.split('').map((k) => { key(k); return curOpenId(); }).join(' ');
S.open.lead = 'T-3'; console.log(walk('jjk'));
S.open.lead = 'T-1'; console.log(walk('kj'));
S.open.lead = 'T-3'; S.jump = 'task'; console.log(walk('jjj'));
for (const k of ['j', 'k']) { fresh(); S.open.lead = 'T-77'; key(k); console.log(k, curOpenId()); }
`
	want := "T-2 T-2 T-3\nT-2 T-2\nT-2 T-1 T-4\nj T-3\nk T-3"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Show older, from the Board too, opens the window on the older tasks; from
// a search it looks there for the same words.
func TestShowOlderLandsOnDone(t *testing.T) {
	js := openListJS(t) + `
S.mode = 'board'; showOlder(); console.log(S.modal, S.older.q === '');
S.jump = 'plum'; showOlder(); console.log(S.modal, S.older.q, S.jump === '');
`
	if got := node(t, js); got != "jump true\njump plum true" {
		t.Errorf("got %s", got)
	}
}

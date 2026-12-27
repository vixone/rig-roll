package web

import (
	"regexp"
	"strings"
	"testing"
)

// sideJS is the sidebar's task list cut from the page, with its real groups
// (T-172, T-163). shows(pane) lists the groups with their rows; a folded one
// has "+" for its button and only the open task under it.
func sideJS(t *testing.T, src string) string {
	t.Helper()
	js := wrapJS + strings.Join(regexp.MustCompile(`(?m)^const (DONE_SHOWN|VIEWS|ENDED|SL) = .*$`).FindAllString(src, -1), "\n") + "\n"
	for _, name := range []string{"taskGroups", "groupRows", "jumpHit", "jumpWhole", "foundGroups", "foundItems", "jumpClear", "sideRows", "firstShown", "openHolds", "waitsOnYou", "lineOrder", "lineTag",
		"taskRow", "rowEnd", "cardWord", "workTag", "checkMin", "seatOf", "doneToday", "sideTasks", "theLead", "viewButton", "setMode"} {
		js += fn(t, src, name)
	}
	return js + `
const slOf = (it) => [it.state === 'waiting' ? 'Waiting on you' : it.state === 'done' ? 'Done' : 'Open', '#fff', '#000'];
const all = (n, pred, out = []) => { if (n && typeof n === 'object') { if (pred(n)) out.push(n); n.kids.forEach((k) => all(k, pred, out)); } return out; };
const words = (n) => typeof n === 'object' ? n.kids.map(words).join('') : String(n);
const by = (p, id) => all(p, (n) => n.attrs.id === id)[0];
const draw = () => h('div', null, sideTasks());
const groups = (p) => all(p, (n) => n.attrs['data-group']);
const head = (g) => g.kids[0];
const rowsOf = (n) => all(n, (x) => x.attrs['data-item']).map((x) => x.attrs['data-item']).join(' ');
const shows = (p) => groups(p).map((g) => (head(g).tag === 'button' ? (head(g).attrs['aria-expanded'] === 'true' ? '-' : '+') : '') + words(head(g)) + ': ' + rowsOf(g)).join(' | ');
const press = (id) => { head(groups(draw()).find((g) => g.attrs['data-group'] === id)).attrs.onclick(); return draw(); };
const notes = () => all(draw(), (n) => n.tag === 'p').map(words).join('|');
`
}

// openListJS is the task list and every way of opening a task (T-172). The
// team: the Lead has a task in each state; Builder's are all finished.
func openListJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	keys := regexp.MustCompile(`(?s)\ndocument\.addEventListener\('keydown', \(ev\) => \{.*?\n\}\);\n`).FindString(src)
	partOf := regexp.MustCompile(`id: 'part-of', [^\n]*?onclick: (\(\) => openItem\(lead\(\), it\.parent \|\| it\.partOf\)) \}`).FindStringSubmatch(src)
	if keys == "" || partOf == nil {
		t.Fatal("the page lacks the keys or the Part of link")
	}
	js := sideJS(t, src)
	for _, f := range []string{"pickMember", "showColumns", "openItem", "showItem", "openFactory", "forgetTeam", "readAddress", "address", "syncAddress", "viewOf",
		"loadFactory", "openBoardChat", "closeBoardChat", "showOlder", "openOlder", "send"} {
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
const fresh = () => { Object.assign(S, { view: 'factory', fid: 'a', m: 'lead', mode: 'tasks', unfold: {}, jump: '', open: {}, items: {}, reveal: '', boardOpen: '', app: 1, fac: { members: MS, items: ITEMS() } }); };
fresh();
const state = () => curOpenId() + ' in ' + shows(draw());
const key = (k) => keydown({ key: k, target: {}, preventDefault: () => {} });
`
}

const openGroups = "Waiting on you1: T-3 | In progress1: T-2 | "

// The list holds every task of the Lead in a group that says what it is
// doing, the ones waiting on the owner first. Backlog and Done are folded,
// with their numbers; a click opens and shuts them.
func TestTheListGroupsTheTasks(t *testing.T) {
	js := openListJS(t) + `
console.log(shows(draw()));
console.log(shows(press('backlog')));
console.log(shows(press('done')));
press('done'); console.log(shows(press('backlog')));
`
	want := openGroups + "+Backlog1:  | +Done1: \n" +
		openGroups + "-Backlog1: T-1 | +Done1: \n" +
		openGroups + "-Backlog1: T-1 | -Done1: T-4\n" +
		openGroups + "+Backlog1:  | +Done1:"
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
console.log(shows(draw()));
console.log(all(draw(), (n) => n.attrs.class === 'sb-end').map(words).join(', '));
`
	want := "In progress2: T-6 T-7 | Up next3: T-2 T-1 T-3 | Stopped2: T-4 T-5\n" +
		"checking, next, 2, waits, stopped, stuck"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A task of another member that waits on the owner is in the first group
// too, and a click opens it in its own member's list.
func TestAMembersCardIsUnderWaitingOnYou(t *testing.T) {
	js := openListJS(t) + `
S.fac.items.push(task('S-3', 'builder', 'waiting', 'owner'));
console.log(rowsOf(groups(draw())[0]));
all(draw(), (n) => n.attrs['data-item'] === 'S-3')[0].attrs.onclick(); console.log(S.m, curOpenId());
`
	if got, want := node(t, js), "T-3 S-3\nbuilder S-3"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Opening a team opens the first task of the list, waiting ones first.
// Choosing a member goes to its chat; the list stays the Lead's.
func TestATeamOpensOnItsFirstTask(t *testing.T) {
	js := openListJS(t) + `
(async () => {
openFactory('b', '', ''); S.fac = null; await loadFactory(); console.log(state());
pickMember('builder'); console.log(S.mode, S.m, shows(draw()));
setMode('tasks'); console.log(S.m, curOpenId());
})();
`
	want := "T-3 in " + openGroups + "+Backlog1:  | +Done1: \n" +
		"chat builder " + openGroups + "+Backlog1:  | +Done1: \n" +
		"lead T-3"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// With nothing open the list says so; a team with no task at all says how to
// make one.
func TestAnEmptyList(t *testing.T) {
	js := openListJS(t) + `
S.fac.items = [task('T-4', 'lead', 'done', 'done')]; console.log(notes() + ' ' + shows(draw()));
S.fac.items = []; console.log(notes() + ' [' + shows(draw()) + ']');
`
	want := "Nothing open. +Done1: \n" +
		"No task yet. Say in the chat what you want done, or press +. []"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Done draws its newest ones, and the rest on a click; the open task is
// drawn however old it is.
func TestDoneShowsItsNewest(t *testing.T) {
	js := openListJS(t) + `
S.fac.items = [...Array(40).keys()].map((i) => task('T-' + (100 + i), 'lead', 'done', 'done'));
S.open.lead = 'T-139'; press('done');
const n = () => all(draw(), (x) => x.attrs['data-item']).length;
console.log(n(), rowsOf(draw()).endsWith('T-129 T-139'), words(by(draw(), 'done-all')));
by(draw(), 'done-all').attrs.onclick(); console.log(n(), !!by(draw(), 'done-all'));
press('done'); press('done'); console.log(n());
`
	if got, want := node(t, js), "31 true Show all 40\n40 false\n31"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Jump to a task finds by id or by words in any order. What it finds stands
// in the groups of the list, none folded, so the state shows; the whole id
// comes first. A piece of a task's work is no task: only its id finds it.
func TestJumpFindsAnyTask(t *testing.T) {
	js := openListJS(t) + `
S.fac.items = [task('S-14', 'builder', 'done', 'done'), task('T-14', 'lead', 'done', 'done'), task('T-1', 'lead', 'open', 'backlog')];
S.fac.items[0].title = 'Build for the red login page'; S.fac.items[1].title = 'Login page: a red button'; S.fac.items[2].title = 'Other';
S.fac.items.push(task('T-15', 'lead', 'open', 'running')); S.fac.items[3].title = 'Login page: a blue button';
for (const q of ['t-1', 't-14', 'page login', 'LOGIN red', 's-14', 'plum']) { S.jump = q; console.log(q + ' = ' + shows(draw()) + notes()); }
S.jump = 'login'; console.log(sideRows().map((x) => x.id).join(' '), !!by(draw(), 'jump-older'));
jumpClear(); console.log('[' + S.jump + '] ' + shows(draw()));
`
	want := "t-1 = Backlog1: T-1 | In progress1: T-15 | Done1: T-14\n" +
		"t-14 = Done1: T-14\n" +
		"page login = In progress1: T-15 | Done1: T-14\n" +
		"LOGIN red = Done1: T-14\n" +
		"s-14 = Part of a task1: S-14\n" +
		"plum = No task holds “plum”.\n" +
		"T-15 T-14 false\n" +
		"[] In progress1: T-15 | +Backlog1:  | +Done1:"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A task just sent opens, in the group it belongs to; a folded group stays
// folded and shows only that task.
func TestSendingANewTask(t *testing.T) {
	js := openListJS(t) + `
(async () => {
const make = async (phase) => { fresh(); S.later = phase === 'backlog'; S.drafts['c:lead'] = 'do it'; sent = { item: 'T-9' }; await send('reply'); S.fac.items.push(task('T-9', 'lead', 'open', phase)); console.log(state(), S.reveal, S.later); };
loadFactory = () => {};
await make('not-started');
await make('backlog');
})();
`
	want := "T-9 in " + openGroups + "Up next1: T-9 | +Backlog1:  | +Done1:  T-9 false\n" +
		"T-9 in " + openGroups + "+Backlog2: T-9 | +Done1:  T-9 false"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// j and k walk the list as it is drawn: a folded group is stepped over, an
// open one is walked. With the open task not in it, both open the first.
func TestKeysWalkTheShownList(t *testing.T) {
	js := openListJS(t) + `
const walk = (keys) => keys.split('').map((k) => { key(k); return curOpenId(); }).join(' ');
S.open.lead = 'T-3'; console.log(walk('jjk'));
press('backlog'); console.log(walk('jjj'));
for (const k of ['j', 'k']) { fresh(); S.open.lead = 'T-77'; key(k); console.log(k, curOpenId()); }
`
	want := "T-2 T-2 T-3\nT-2 T-1 T-1\nj T-3\nk T-3"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Show older, from the Board too, opens the list's Done group.
func TestShowOlderLandsOnDone(t *testing.T) {
	js := openListJS(t) + `
S.mode = 'board'; showOlder(); console.log(S.unfold.done, S.sideOpen, S.older.q === '');
`
	if got := node(t, js); got != "true true true" {
		t.Errorf("got %s", got)
	}
}

// The words the list says of a task are its title's hint, whole.
func TestARowsHintHoldsWhatItLeavesOut(t *testing.T) {
	js := openListJS(t) + `
S.fac.items = [Object.assign(task('T-2', 'lead', 'open', 'running'), { summary: 'Builder is building.', place: 'Building', schedule: 'S-1' })];
console.log(all(draw(), (n) => n.attrs['data-item'])[0].attrs.title.split('\n').join(' / '));
`
	if got := node(t, js); !strings.HasPrefix(got, "Task T-2 / Open") || !strings.Contains(got, "Builder is building.") || !strings.Contains(got, "From schedule S-1") {
		t.Errorf("got %s", got)
	}
}

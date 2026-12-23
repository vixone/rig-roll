package web

import (
	"regexp"
	"strings"
	"testing"
)

// openListJS is the task list and every way of opening a task, cut from the
// page (T-172). The team: the Lead has a task in each state; Builder's tasks
// are all finished.
func openListJS(t *testing.T) string {
	src := pageScript(t)
	keys := regexp.MustCompile(`(?s)\ndocument\.addEventListener\('keydown', \(ev\) => \{.*?\n\}\);\n`).FindString(src)
	newLink := regexp.MustCompile(`onclick: (\(\) => \{[^\n]*?pickItem\(it\.parent\); \} \}), style`).FindStringSubmatch(src)
	if keys == "" || newLink == nil {
		t.Fatal("the page lacks the keys or the Part of link")
	}
	js := wrapJS
	for _, f := range []string{"listFilter", "openHolds", "shownItems", "findOpened", "firstShown", "lineOrder", "lineTag", "listPane",
		"pickMember", "pickItem", "showColumns", "openItem", "openFactory", "readAddress", "address", "syncAddress", "viewOf",
		"loadFactory", "openBoardChat", "closeBoardChat", "showOlder", "openOlder", "send"} {
		js += fn(t, src, f)
	}
	return js + `
const part = (id) => { const members = () => MS, it = { parent: id }; return (` + newLink[1] + `)(); };
let keydown; const document = { addEventListener: (_, f) => { keydown = f; }, getElementById: () => null, querySelector: () => null };
` + keys + `
const VIEWS = [['tasks'], ['board'], ['chat']];
const location = { pathname: '/', search: '' };
const history = { pushState: () => {}, replaceState: () => {} };
const slOf = (it) => [it.state === 'waiting' ? 'Waiting on you' : 'Open', '#fff', '#000'];
const MS = [{ name: 'lead', displayName: 'Lead', lead: true }, { name: 'builder', displayName: 'Builder' }];
const task = (id, member, state, phase) => ({ id, member, state, phase });
const ITEMS = () => [
	task('T-1', 'lead', 'open', 'backlog'), task('T-2', 'lead', 'open', 'running'), task('T-3', 'lead', 'waiting', 'owner'), task('T-4', 'lead', 'done', 'done'),
	task('S-1', 'builder', 'done', 'done'), task('S-2', 'builder', 'done', 'done'),
];
const S = { view: 'factory', fid: 'a', m: 'lead', mode: 'tasks', filter: '', open: {}, items: {}, fac: null, drafts: {}, atts: {}, copySel: {} };
const members = () => MS, lead = () => 'lead', cur = () => MS.find((m) => m.name === S.m), curOpenId = () => S.open[S.m] || '';
const itemsOf = (m) => ((S.fac && S.fac.items) || []).filter((it) => it.member === m);
let sent = null;
const api = async (method) => method === 'POST' ? sent : { members: MS, items: ITEMS() };
const render = () => {}, loadItem = () => {}, newConversation = () => {}, enter = () => {}, loadApp = () => {}, syncBox = () => {}, loadPrompt = () => {};
const promptKeep = () => false, hubLead = () => 'lead', toast = (m) => console.log('toast ' + m), focusAfterDraw = () => {}, loadOlder = () => {};
const fresh = () => { Object.assign(S, { view: 'factory', fid: 'a', m: 'lead', mode: 'tasks', filter: '', open: {}, opened: '', reveal: '', boardOpen: '', app: 1, fac: { members: MS, items: ITEMS() } }); };
fresh();
const draw = () => listPane(cur(), { color: '#fff', list: 'Tasks' });
const all = (n, pred, out = []) => { if (n && typeof n === 'object') { if (pred(n)) out.push(n); n.kids.forEach((k) => all(k, pred, out)); } return out; };
const pillNodes = (p) => all(p, (n) => n.tag === 'button' && /border-radius: 999px/.test(style(n)));
const pills = (p) => pillNodes(p).map((n) => n.attrs['aria-pressed'] === 'true' ? '[' + n.kids[0] + ']' : n.kids[0]).join(' ');
const pressed = (p) => pillNodes(p).find((n) => n.attrs['aria-pressed'] === 'true').kids[0];
const rows = (p) => all(p, (n) => n.attrs['data-item']).map((n) => n.attrs['data-item']).join(' ');
const press = (label) => { pillNodes(draw()).find((n) => n.kids[0] === label).attrs.onclick(); return draw(); };
const empty = () => all(draw(), (n) => n.tag === 'p').map((n) => n.kids[0]).join('|');
const state = () => pressed(draw()) + ' ' + curOpenId() + ': ' + rows(draw());
const key = (k) => keydown({ key: k, target: {}, preventDefault: () => {} });
`
}

// Open is first and pressed, and holds every unfinished task outside the
// Backlog, the ones waiting on the owner first. The others are as before.
func TestTheListOpensOnOpen(t *testing.T) {
	js := openListJS(t) + `
console.log(pills(draw()) + ': ' + rows(draw()));
for (const l of ['All', 'Waiting', 'Backlog', 'Done']) console.log(l, rows(press(l)));
`
	want := "[Open] All Waiting Backlog Done: T-3 T-2\n" +
		"All T-3 T-1 T-2 T-4\nWaiting T-3\nBacklog T-1\nDone T-4"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Opening a team (first load) or choosing a member presses Open and opens
// the first task of the list; with none, what it opened before, and the list
// says so and names All. A second visit stays on Open.
func TestChoosingAMemberStaysOnOpen(t *testing.T) {
	js := openListJS(t) + `
(async () => {
openFactory('b', '', ''); S.fac = null; await loadFactory(); console.log(state());
press('Done'); pickMember('builder'); console.log(state(), empty(), pills(draw()));
pickMember('lead'); console.log(state());
pickMember('builder'); console.log(state());
openFactory('a', 'builder', ''); await loadFactory(); console.log(state());
})();
`
	// Builder's tasks are all finished: the first of them opens, as before.
	nothing := "Open S-1: "
	want := strings.Join([]string{
		"Open T-3: T-3 T-2",
		nothing + " Nothing open. All shows the finished ones. [Open] All Waiting Done",
		"Open T-3: T-3 T-2",
		nothing,
		strings.TrimSpace(nothing),
	}, "\n")
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// An empty Open names All; a member with no task at all keeps the old words.
func TestAnEmptyOpenList(t *testing.T) {
	js := openListJS(t) + `
S.fac.items = [task('T-4', 'lead', 'done', 'done')]; console.log(empty()); console.log(rows(press('All')));
fresh(); S.fac.items = [task('T-4', 'lead', 'done', 'done'), task('T-1', 'lead', 'open', 'backlog')]; console.log(empty());
fresh(); S.fac.items = []; console.log(empty());
`
	want := "Nothing open. All shows the finished ones.\nT-4\nNothing open. All shows the rest.\n" +
		"Nothing here yet. Ask Lead for something in the box in the middle."
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A task Open does not hold, opened from a link, the address, a card, the
// board or the thread, moves the list to All; one it holds does not.
func TestOpeningATaskOpenDoesNotHoldGoesToAll(t *testing.T) {
	js := openListJS(t) + `
const show = (name, f) => { fresh(); f(); console.log(name, pressed(draw()), curOpenId(), rows(draw()).split(' ').includes(curOpenId()), S.reveal); };
for (const id of ['T-4', 'T-1', 'T-2']) {
	show('sign ' + id, () => openItem('lead', id));
	show('link ' + id, () => openFactory('a', '', id));
	show('address ' + id, () => { location.pathname = '/f/a'; location.search = '?m=lead&open=' + id; readAddress(); });
	show('thread ' + id, () => pickItem(id));
}
show('part of', () => { S.m = 'builder'; S.filter = 'done'; part('T-1'); });
show('finished member', () => openItem('builder', 'S-2'));
show('card', () => { S.mode = 'board'; openBoardChat({ id: 'T-4' }); closeBoardChat(); pickMember('lead'); });
show('card open', () => { S.mode = 'board'; openBoardChat({ id: 'T-1' }); pickMember('lead'); });
`
	want := []string{}
	for _, c := range []struct{ id, pill string }{{"T-4", "All"}, {"T-1", "All"}, {"T-2", "Open"}} {
		for _, way := range []string{"sign", "link", "address", "thread"} {
			reveal := c.id
			if way == "thread" && c.pill == "Open" {
				reveal = ""
			}
			if c.pill == "Open" && way == "address" {
				reveal = ""
			}
			want = append(want, way+" "+c.id+" "+c.pill+" "+c.id+" true "+reveal)
		}
	}
	want = append(want, "part of All T-1 true T-1", "finished member All S-2 true S-2", "card All T-4 true T-4", "card open All T-1 true T-1")
	if got := node(t, js); got != strings.TrimSpace(strings.Join(want, "\n")) {
		t.Errorf("got\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

// A task that loads after it was opened is found when it comes; a pill the
// owner pressed stays; another team or member by address presses Open.
func TestAPressedPillStaysAndALateTaskIsFound(t *testing.T) {
	js := openListJS(t) + `
openItem('lead', 'T-9'); console.log(pressed(draw()));
S.fac.items.push(task('T-9', 'lead', 'done', 'done')); console.log(state());
for (const l of ['Waiting', 'Open', 'Done']) { fresh(); press(l); pickItem('T-1'); console.log(pressed(draw())); }
location.pathname = '/f/a'; location.search = '?m=builder'; readAddress(); console.log(pressed(draw()));
press('All'); location.search = '?m=builder&view=chat'; readAddress(); console.log(pressed(draw()));
location.pathname = '/f/b'; readAddress(); S.fac = { items: [] }; console.log(pressed(draw()));
`
	want := "Open\nAll T-9: T-3 T-1 T-2 T-4 T-9\nWaiting\nOpen\nDone\nOpen\nAll\nOpen"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A new task stays on Open; one kept for the Backlog goes to All once it is
// there. All stays All.
func TestSendingANewTask(t *testing.T) {
	js := openListJS(t) + `
(async () => {
const make = async (phase) => { S.open.lead = ''; S.drafts['c:lead'] = 'do it'; sent = { item: 'T-9' }; await send('reply'); console.log(pressed(draw())); S.fac.items.push(task('T-9', 'lead', 'open', phase)); console.log(state()); };
loadFactory = () => {};
await make('not-started');
fresh(); await make('backlog');
fresh(); press('All'); await make('not-started');
fresh(); press('Done'); await make('not-started');
})();
`
	want := strings.Join([]string{
		"Open", "Open T-9: T-3 T-2 T-9",
		"Open", "All T-9: T-3 T-1 T-2 T-4 T-9",
		"All", "All T-9: T-3 T-1 T-2 T-4 T-9",
		"Open", "Open T-9: T-3 T-2 T-9",
	}, "\n")
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// j and k walk the list shown, and Show older still lands on Done.
func TestKeysWalkTheShownListAndShowOlderLandsOnDone(t *testing.T) {
	js := openListJS(t) + `
const walk = (keys) => keys.split('').map((k) => { key(k); return curOpenId(); }).join(' ');
pickMember('lead'); console.log(walk('jjk'), pressed(draw()));
press('All'); console.log(walk('jjj'));
pickMember('builder'); console.log(walk('jk'), pressed(draw()));
S.mode = 'board'; S.open.lead = 'T-4'; showOlder(); console.log(state());
S.mode = 'board'; openBoardChat({ id: 'T-1' }); showOlder(); console.log(pressed(draw()), rows(draw()));
`
	// Builder's Open is empty: j and k have nothing to walk.
	want := "T-2 T-2 T-3 Open\nT-1 T-2 T-4\nS-1 S-1 Open\nDone T-4: T-4\nDone T-4"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

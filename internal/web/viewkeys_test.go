package web

import (
	"regexp"
	"strings"
	"testing"
)

// viewKeysJS is the page's key listener and view switch on a team's page
// (T-234). press answers the view after a key, with "+new" for a new task,
// "+say" for the cursor in the message box, "+addr" for a new history entry
// and "-" for a key the page leaves alone.
func viewKeysJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	keys := regexp.MustCompile(`(?s)\ndocument\.addEventListener\('keydown', \(ev\) => \{.*?\n\}\);\n`).FindString(src)
	if keys == "" {
		t.Fatal("the page lacks the keys")
	}
	return treeJS + viewsJS(t, src) + fn(t, src, "keyRows") + fn(t, src, "openJump") + fn(t, src, "pref") + fn(t, src, "setPref") + `
const store = {}, localStorage = { getItem: (k) => k in store ? store[k] : null, setItem: (k, v) => { store[k] = v; } };
const planEscape = () => false, moreEscape = () => false, pickEscape = () => false, memberEscape = () => false, promptKeep = () => false;
let keydown; const document = { addEventListener: (_, f) => { keydown = f; } };
` + keys + `
let made = 0, pushed = 0, hit = false;
const S = { view: 'factory', fid: 'team', m: '', open: {}, mode: 'tasks' }; // m: the Lead, as lead() here says
const boardKey = () => false, members = () => [], walkRows = () => [], newConversation = () => { made++; };
let said = 0, focused = '';
const focusSay = () => { said++; }, focusAfterDraw = (id) => { focused = id; };
const render = () => {}, loadBoard = () => {}, anEnter = () => {}, syncAddress = (push) => { if (push) pushed++; };
const press = (key, more) => {
  const was = [made, pushed, S.mode]; hit = false; said = 0;
  keydown(Object.assign({ key, target: {}, preventDefault: () => { hit = true; } }, more));
  return hit ? S.mode + (made > was[0] ? '+new' : '') + (said ? '+say' : '') + (S.mode !== was[2] && pushed > was[1] ? '+addr' : '') : '-';
};
const views = VIEWS.map((v) => v[0]);
`
}

// T goes to Tasks from every other view and starts a task only there; C goes
// to Chat, and in the Lead's chat puts the cursor in the message box; B and A go to their
// view and stay on it; F works in Chat only, where it keeps the view.
func TestKeysGoToTheFourViews(t *testing.T) {
	js := viewKeysJS(t) + `
for (const k of ['t', 'T', 'c', 'b', 'a', 'f']) console.log(k, views.map((v) => { S.mode = v; return press(k); }).join(' '));
S.mode = 'board'; console.log(press('t'), press('t'));
`
	want := "t tasks+new tasks+addr tasks+addr tasks+addr\n" +
		"T tasks+new tasks+addr tasks+addr tasks+addr\n" +
		"c chat+addr chat+say chat+addr chat+addr\n" +
		"b board+addr board+addr board board+addr\n" +
		"a analytics+addr analytics+addr analytics+addr analytics\n" +
		"f - chat - -\n" +
		"tasks+addr tasks+new"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// F shows the chat alone, and F or Esc brings the bars back. The choice holds
// for the Chat view only, and is still there on the way back to it. Esc first
// leaves the message box, and "/" opens Jump to a task until Esc.
func TestFShowsTheChatAlone(t *testing.T) {
	js := viewKeysJS(t) + `
const say = (w) => console.log(w, chatAlone(), S.modal === 'jump', JSON.stringify(store));
S.mode = 'chat'; say('at first'); press('f'); say('F'); press('f'); say('F again'); press('F');
for (const v of ['tasks', 'board', 'analytics']) { S.mode = v; press('f'); say(v); }
S.mode = 'chat'; say('back in chat');
press('/'); say('/'); press('Escape'); say('Esc');
let left = 0; press('Escape', { target: { tagName: 'TEXTAREA', blur: () => { left++; } } }); say('Esc in the box ' + left);
press('Escape'); say('Esc');
press('/'); press('f'); say('F under the window'); press('Escape'); say('Esc');
press('f', { target: { tagName: 'TEXTAREA' } }); press('f', { metaKey: true }); S.modal = 'new'; press('f'); S.modal = null; say('typing, Cmd+F, a window');
`
	want := `at first false false {}
F true false {"rigroll.chatAlone":"1"}
F again false false {"rigroll.chatAlone":"0"}
tasks false false {"rigroll.chatAlone":"1"}
board false false {"rigroll.chatAlone":"1"}
analytics false false {"rigroll.chatAlone":"1"}
back in chat true false {"rigroll.chatAlone":"1"}
/ true true {"rigroll.chatAlone":"1"}
Esc true false {"rigroll.chatAlone":"1"}
Esc in the box 1 true false {"rigroll.chatAlone":"1"}
Esc false false {"rigroll.chatAlone":"0"}
F under the window false true {"rigroll.chatAlone":"0"}
Esc false false {"rigroll.chatAlone":"0"}
typing, Cmd+F, a window false false {"rigroll.chatAlone":"0"}`
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// None of the view keys acts in a text box, with a modifier or under a window.
func TestViewKeysWaitWhileTyping(t *testing.T) {
	js := viewKeysJS(t) + `
const out = [];
for (const k of ['t', 'c', 'b', 'a']) {
  for (const tagName of ['INPUT', 'TEXTAREA', 'SELECT']) out.push(press(k, { target: { tagName } }));
  for (const m of ['metaKey', 'ctrlKey', 'altKey']) out.push(press(k, { [m]: true }));
  S.modal = 'new'; out.push(press(k)); S.modal = null;
}
console.log(out.join(''), S.mode, made);
`
	if got, want := node(t, js), "---------------------------- tasks 0"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// "/" puts the cursor in the box that jumps to a task, on every view; a
// focus that waits is dropped when the view changes, so the cursor does not
// land in a message box.
func TestChangingViewPutsNoCursorInABox(t *testing.T) {
	js := viewKeysJS(t) + `
console.log(views.map((v) => { S.mode = v; S.modal = null; focused = ''; return press('/') + ':' + focused; }).join(' ') + ' ' + S.modal);
S.modal = null;
S.mode = 'board'; S.focusNext = 'say'; press('c'); console.log(S.mode + ' [' + S.focusNext + ']');
`
	if got, want := node(t, js), "tasks:jump chat:jump board:jump analytics:jump jump\nchat []"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Each view button shows its key and names it for a screen reader, and the
// list in Settings says what the keys do.
func TestViewKeysAreNamed(t *testing.T) {
	js := viewKeysJS(t) + `
console.log(viewSwitch().kids.map((b) => [text(b), b.props.title, b.props['aria-keyshortcuts']].join('|')).join(', '));
for (const r of keyRows().kids) { const [key, does] = r.kids.map(text); if (['T', 'C', 'B', 'A', '/', 'F'].includes(key)) console.log(key + ': ' + does); }
`
	want := "Chat|Chat (C)|C, Board|Board (B)|B, Analytics|Analytics (A)|A\n" +
		"T: Go to Tasks; on Tasks, start a new task with the Lead\n" +
		"C: Go to the Lead's chat; there, write a message. Other members: the keys 1 to 9, the strip at the right, or the team list in the open bar\n" +
		"F: On Chat, full screen: only the chat, without the bars at both sides; again to bring them back\n" +
		"B: Go to Board\n" +
		"A: Go to Analytics\n" +
		"/: Jump to a task (on the Board: only the cards it finds stay; on All factories: find a factory)"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// While the chat stands alone the page draws no team and no right bar and
// hides the thin bar; the sign for what waits on the owner stands in the
// header. The other views keep the right bar, and in a narrow window Chat and
// Tasks the strip of seats.
func TestTheChatAloneKeepsWhatWaitsInSight(t *testing.T) {
	src := pageScript(t)
	js := treeJS + `
const S = { fac: { name: 'Notes', status: 'waiting', pill: 'Waiting on you · 1 decision', pillItem: 'T-8', open: 1, done: 0 }, m: 'lead', chatAlone: true };
const cur = () => ({ name: 'lead', displayName: 'Lead', lead: true }), lead = () => 'lead', memberLook = () => ({}), curOpenId = () => '', an = () => ({ seat: '' });
const railBar = () => h('nav', { id: 'rail' }), headBar = (f, where, extra) => h('header', null, extra), seatStrip = () => h('aside', { id: 'team' }), setupBanner = () => null;
const boardView = () => null, analyticsView = () => null, chatPane = () => null, centrePane = () => null, openItem = (m, id) => { console.log('open', m, id); };
let wide = true;
const barWide = () => wide, barUp = () => wide && !chatAlone(), seeTeam = () => 0, barButton = () => null, footBar = () => null, rightBar = () => barUp() ? h('aside', { id: 'bar' }) : null;
` + fn(t, src, "chatAlone") + fn(t, src, "ownerSign") + fn(t, src, "viewFactory") + `
const has = (v, id) => all(v, (n) => n.props.id === id).length;
for (const mode of ['chat', 'tasks', 'board', 'analytics']) {
  S.mode = mode; const v = viewFactory();
  console.log(mode, v.props.class, v.kids[1].props.class, 'sign', has(v, 'owner-sign'), 'bar', has(v, 'bar'), 'team', has(v, 'team'));
}
S.mode = 'chat'; all(viewFactory(), (n) => n.props.id === 'owner-sign')[0].props.onclick();
S.chatAlone = false; const v = viewFactory(); console.log(v.props.class, v.kids[1].props.class, 'sign', has(v, 'owner-sign'));
wide = false; for (const mode of ['chat', 'tasks', 'board']) { S.mode = mode; const n = viewFactory(); console.log(mode, n.kids[1].props.class, 'team', has(n, 'team')); }
`
	want := `chat shell alone fgrid sign 1 bar 0 team 0
tasks shell fgrid withbar sign 0 bar 1 team 0
board shell fgrid withbar sign 0 bar 1 team 0
analytics shell fgrid withbar sign 0 bar 1 team 0
open lead T-8
shell fgrid withbar sign 0
chat fgrid withstrip team 1
tasks fgrid withstrip team 1
board fgrid team 0`
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(string(page), ".shell.alone>.lbar{display:none}") {
		t.Error("the thin bar is not hidden while the chat stands alone")
	}
}

package web

import (
	"regexp"
	"testing"
)

// viewKeysJS is the page's key listener and view switch on a team's page
// (T-234). press answers the view after a key, with "+new" for a new task,
// "+addr" for a new history entry and "-" for a key the page leaves alone.
func viewKeysJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	keys := regexp.MustCompile(`(?s)\ndocument\.addEventListener\('keydown', \(ev\) => \{.*?\n\}\);\n`).FindString(src)
	if keys == "" {
		t.Fatal("the page lacks the keys")
	}
	return treeJS + viewsJS(t, src) + fn(t, src, "isMac") + fn(t, src, "keyRows") + `
let keydown; const document = { addEventListener: (_, f) => { keydown = f; } };
` + keys + `
let made = 0, pushed = 0, hit = false;
const S = { view: 'factory', fid: 'team', m: 'lead', open: {}, mode: 'tasks' };
const boardKey = () => false, members = () => [], shownItems = () => [], newConversation = () => { made++; };
const render = () => {}, loadBoard = () => {}, anEnter = () => {}, syncAddress = (push) => { if (push) pushed++; };
const press = (key, more) => {
  const was = [made, pushed, S.mode]; hit = false;
  keydown(Object.assign({ key, target: {}, preventDefault: () => { hit = true; } }, more));
  return hit ? S.mode + (made > was[0] ? '+new' : '') + (S.mode !== was[2] && pushed > was[1] ? '+addr' : '') : '-';
};
const views = VIEWS.map((v) => v[0]);
`
}

// T goes to Tasks from every other view and starts a task only there; C, B
// and A go to their view and stay on it; F does nothing.
func TestKeysGoToTheFourViews(t *testing.T) {
	js := viewKeysJS(t) + `
for (const k of ['t', 'T', 'c', 'b', 'a', 'f']) console.log(k, views.map((v) => { S.mode = v; return press(k); }).join(' '));
S.mode = 'board'; console.log(press('t'), press('t'));
`
	want := "t tasks+new tasks+addr tasks+addr tasks+addr\n" +
		"T tasks+new tasks+addr tasks+addr tasks+addr\n" +
		"c chat+addr chat chat+addr chat+addr\n" +
		"b board+addr board+addr board board+addr\n" +
		"a analytics+addr analytics+addr analytics+addr analytics\n" +
		"f - - - -\n" +
		"tasks+addr tasks+new"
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

// A "/" on a view with no chat box leaves a focus waiting; changing the view
// drops it, so the cursor does not land in a message box.
func TestChangingViewPutsNoCursorInABox(t *testing.T) {
	js := viewKeysJS(t) + `
S.mode = 'board'; S.focusNext = 'say'; press('c'); console.log(S.mode + ' [' + S.focusNext + ']');
`
	if got, want := node(t, js), "chat []"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Each view button names its key, with no new word on the button, and the
// list in Settings says what the keys do.
func TestViewKeysAreNamed(t *testing.T) {
	js := viewKeysJS(t) + `
console.log(viewSwitch().kids.map((b) => [text(b), b.props.title, b.props['aria-keyshortcuts']].join('|')).join(', '));
for (const r of keyRows().kids) { const [key, does] = r.kids.map(text); if (['T', 'C', 'B', 'A', 'F'].includes(key)) console.log(key + ': ' + does); }
`
	want := "Tasks|Tasks (T)|T, Chat|Chat (C)|C, Board|Board (B)|B, Analytics|Analytics (A)|A\n" +
		"T: Go to Tasks; on Tasks, start a new task with the Lead\n" +
		"C: Go to Chat\n" +
		"B: Go to Board\n" +
		"A: Go to Analytics"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

package web

import (
	"strings"
	"testing"
)

// wrapJS draws parts of the page with a stub h() that keeps the tree, and
// finds nodes by their text.
const wrapJS = `
const h = (tag, attrs, ...kids) => ({ tag, attrs: attrs || {}, kids: kids.flat(Infinity).filter((k) => k !== null && k !== undefined && k !== false) });
const icon = () => null, I = {};
function find(n, pred, up) {
  if (!n || typeof n !== 'object') return null;
  if (pred(n)) return n;
  for (const k of n.kids || []) { const r = find(k, pred, n); if (r) return r; }
  return null;
}
function parentOf(root, child) {
  if (!root || typeof root !== 'object') return null;
  for (const k of root.kids || []) { if (k === child) return root; const r = parentOf(k, child); if (r) return r; }
  return null;
}
const hasText = (s) => (n) => (n.kids || []).some((k) => k === s);
const style = (n) => (n && n.attrs && n.attrs.style) || '';
const long = 'Fix the flaky test ' + 'TestAMessageToARoleReachesTheCopyOnTheTask'.padEnd(80, 'X') + ' now';
`

// A task title with an 80-character word wraps in the task list, and the
// list scrolls up and down only.
func TestALongTaskTitleWrapsInTheList(t *testing.T) {
	src := pageScript(t)
	js := wrapJS + fn(t, src, "listPane") + fn(t, src, "lineTag") + `
const item = { id: 'T-9', title: long, summary: 'short', state: 'open' };
const S = { filter: 'all', fac: null };
const shownItems = () => [item], curOpenId = () => '', slOf = () => ['Open', '#fff', '#000'];
const newConversation = () => {}, pickItem = () => {}, mailbox = () => null;
const pane = listPane({ lead: true, displayName: 'Lead' }, { color: '#fff', list: 'Tasks' });
const title = find(pane, hasText(long));
const row = parentOf(pane, title), list = parentOf(pane, row);
console.log(/overflow-wrap: anywhere/.test(style(title)));
console.log(list.attrs.id, /overflow-x: hidden/.test(style(list)), /overflow-y: auto/.test(style(list)), /(^|; )overflow: auto/.test(style(list)));
`
	got := node(t, js)
	if got != "true\ntask-list true true false" {
		t.Errorf("got %q", got)
	}
}

// The Lead's Mailbox wraps a long task title and scrolls up and down only.
func TestALongTitleWrapsInTheMailbox(t *testing.T) {
	src := pageScript(t)
	js := wrapJS + fn(t, src, "waitedFor") + fn(t, src, "mailRows") + fn(t, src, "mailbox") + `
const box = mailbox({ leadQueue: [{ turn: 'L-1', task: 'T-9', words: long, at: '' }] });
const what = find(box, hasText('T-9 ' + long));
console.log(/overflow-wrap: anywhere/.test(style(what)), /ellip/.test(what.attrs.class || ''));
console.log(/overflow-x: hidden/.test(style(box)), /overflow-y: auto/.test(style(box)));
`
	if got := node(t, js); got != "true false\ntrue true" {
		t.Errorf("got %q", got)
	}
}

// A team card on the home page wraps a long word in its activity line and
// cannot widen its grid column.
func TestALongTitleWrapsOnATeamCard(t *testing.T) {
	src := pageScript(t)
	js := wrapJS + fn(t, src, "factoryCard") + `
const statusOf = () => ['Working', '#fff', '#000'], openFactory = () => {}, connector = () => null, linkMarks = () => null, memberLook = () => ({ color: '#fff', tint: '#000' });
const card = factoryCard({ id: 'a', name: 'A', project: '/p', open: 1, done: 0, status: 'working', activity: 'Builder works on T-9 ' + long, members: [] }, 0, {});
const act = find(card, hasText('Builder works on T-9 ' + long));
console.log(/overflow-wrap: anywhere/.test(style(act)), /min-width: 0/.test(style(card)));
`
	if got := node(t, js); got != "true true" {
		t.Errorf("got %q", got)
	}
}

// The Waiting-for-you strip and the task's header in the centre wrap a long
// title too.
func TestALongTitleWrapsInTheStripAndTheHeader(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{
		"h('span', { class: 'wait-question', title: w.question, style: 'font-weight: 600; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden' }, w.question)",
		"h('h1', { id: 'item-title', style: 'margin: 0; font-size: 24px; font-weight: 600; letter-spacing: -0.01em; overflow-wrap: anywhere' }, it.title)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

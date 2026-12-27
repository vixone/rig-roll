package web

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// wrapJS draws parts of the page with a stub h() that keeps the tree, and
// finds nodes by their text.
const wrapJS = `
const h = (tag, attrs, ...kids) => ({ tag, attrs: attrs || {}, kids: kids.flat(Infinity).filter((k) => k !== null && k !== undefined && k !== false) });
const icon = () => null, I = {}, glyph = () => null, ring = () => null;
let seatRing = () => null;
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

// A task title with an 80-character word stays on the list's one line, cut,
// with the whole title as its hint; the list scrolls up and down only.
func TestALongTaskTitleStaysInTheList(t *testing.T) {
	js := openListJS(t) + `
S.fac.items[1].title = long;
const row = all(draw(), (n) => n.attrs['data-item'] === 'T-2')[0], title = find(row, hasText(long));
console.log(/\bellip\b/.test(title.attrs.class), /min-width: 0/.test(style(title)), row.attrs.title.startsWith(long), by(draw(), 'task-list').attrs.class);
`
	if got := node(t, js); got != "true true true sb-list" {
		t.Errorf("got %q", got)
	}
	src, _ := os.ReadFile("page.html")
	for _, rule := range []string{`\.ellip\{white-space:nowrap;overflow:hidden;text-overflow:ellipsis\}`, `\.sb-list\{[^}]*overflow-x:hidden;overflow-y:auto`} {
		if !regexp.MustCompile(rule).Match(src) {
			t.Errorf("the page's styles lack %s", rule)
		}
	}
}

// A team card on the home page wraps a long word in its activity line and
// cannot widen its grid column.
func TestALongTitleWrapsOnATeamCard(t *testing.T) {
	src := pageScript(t)
	js := wrapJS + fn(t, src, "statusSign") + fn(t, src, "factoryCard") + `
const S = {};
const statusOf = () => 'Working', openFactory = () => {}, connector = () => null, linkMarks = () => null, memberLook = () => ({ color: '#fff', tint: '#000' }), homePath = (p) => p;
const card = factoryCard({ id: 'a', name: 'A', project: '/p', open: 1, done: 0, status: 'working', activity: 'Builder works on T-9 ' + long, members: [] }, 0, {});
const act = find(card, hasText('Builder works on T-9 ' + long));
console.log(/overflow-wrap: anywhere/.test(style(act)), card.attrs.class.split(' ')[0]);
`
	if got := node(t, js); got != "true fcard" {
		t.Errorf("got %q", got)
	}
	if page, _ := os.ReadFile("page.html"); !regexp.MustCompile(`\n\.fcard\{[^}]*min-width:0`).Match(page) {
		t.Error("a team card can widen its column")
	}
}

// The Waiting-for-you strip and the task's header in the centre wrap a long
// title too.
func TestALongTitleWrapsInTheStripAndTheHeader(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{
		"h('span', { class: 'wait-question', title: w.question, style: 'min-width: 0; font-weight: 500; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden' }, w.question)",
		"h('h1', { id: 'item-title', style: 'margin: 0; font-size: 22px; font-weight: 600; letter-spacing: -0.015em; line-height: 1.28; overflow-wrap: anywhere; text-wrap: pretty' }, it.title)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

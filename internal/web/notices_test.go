package web

import (
	"strings"
	"testing"
)

// The notices in the page (T-309): a card that waits on the owner is called
// out in the open page, whatever the browser allows.

func noticesJS(t *testing.T) string {
	src := pageScript(t)
	js := `
const store = {};
const localStorage = { getItem: (k) => (k in store ? store[k] : null), setItem: (k, v) => { store[k] = v; } };
const h = (tag, props, ...kids) => ({ tag, props: props || {}, kids: kids.flat(9).filter((k) => k != null && k !== false) });
const all = (n, ok) => !n || typeof n !== 'object' ? [] : (ok(n) ? [n] : []).concat(n.kids.flatMap((k) => all(k, ok)));
const text = (n) => typeof n !== 'object' ? String(n) : n.kids.map(text).join(' ');
const rows = () => all(viewNotices(), (n) => n.props.class === 'notice');
const shown = () => rows().map((n) => text(n).trim()).join(' | ');
function render() {} function icon() { return null; } const I = {};
let letGo = 0; const el_ = { blur: () => { letGo++; } };
let opened = []; function openFactory(f, m, item) { opened.push(f + ' ' + item); }
let innerWidth = 1440, innerHeight = 900;
const card = (factory, decision, item, question) => ({ factory, factoryName: factory.toUpperCase(), decision, item, question });
const S = { hub: { waiting: [card('a', 'D-1', 'T-1', 'Merge T-1?')] } };
const seenCards = new Set(); let cardsKnown = false, closedHeld = [];
`
	for _, n := range []string{"serverOf", "pref", "setPref", "notifyWaiting", "mergeServers", "cardKey", "closedCards", "keepClosed", "closeNotice", "pruneClosed", "waitingNotices", "openNotice", "viewNotices", "sawCard"} {
		js += fn(t, src, n)
	}
	return js
}

func TestAWaitingCardShowsAsANoticeInThePage(t *testing.T) {
	out := node(t, noticesJS(t)+`
for (const perm of ['granted', 'denied', 'default', 'unsupported']) {
  global.Notification = { permission: perm };
  notifyWaiting();
  console.log(perm + ': ' + shown()); // there when the page opens
}
const hub = { waiting: [card('a', 'D-1', 'T-1', 'Merge T-1?')], servers: [{ id: 's', name: 'Box', state: 'ok', waiting: [card('b', 'D-2', 'T-2', 'Build it?')] }] };
mergeServers(hub); S.hub = hub; setPref('notify', false); notifyWaiting();
console.log(shown()); // the newest first, the switch off
all(rows()[0], (n) => n.props.class === 'ngo')[0].props.onclick({}, el_);
console.log('opened ' + opened.join() + ': ' + shown());
all(rows()[0], (n) => n.props.class === 'nx')[0].props.onclick({}, el_);
console.log('closed, opened ' + opened.length + ': ' + shown() + viewNotices());
console.log('let go of ' + letGo); // the button must not become the next card's
`)
	want := `granted: A · T-1 Merge T-1?
denied: A · T-1 Merge T-1?
default: A · T-1 Merge T-1?
unsupported: A · T-1 Merge T-1?
B (Box) · T-2 Build it? | A · T-1 Merge T-1?
opened s~b T-2: A · T-1 Merge T-1?
closed, opened 1: null
let go of 2`
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

func TestAClosedNoticeStaysClosed(t *testing.T) {
	out := node(t, noticesJS(t)+`
S.hub = { waiting: [card('a', 'D-1', 'T-1', 'one'), card('a', 'D-2', 'T-2', 'two'), card('s~b', 'D-3', 'T-3', 'far')], servers: [{ id: 's', state: 'ok' }] };
closeNotice('a/D-1'); closeNotice('s~b/D-3');
closedHeld = []; // the page is loaded again
console.log(shown() + ' / ' + closedCards().join());
// The server is away, its cards gone from the list: what was closed is kept.
S.hub = { waiting: [card('a', 'D-2', 'T-2', 'two')], servers: [{ id: 's', state: 'down' }] }; pruneClosed();
console.log(shown() + ' / ' + closedCards().join());
// Answered, on the phone or anywhere: the notice goes.
S.hub = { waiting: [], servers: [{ id: 's', state: 'ok' }] }; pruneClosed();
console.log(shown() + ' / ' + closedCards().join());
// A browser that keeps nothing still closes it for this page.
localStorage.setItem = () => { throw new Error('full'); }; delete store['rigroll.closedCards'];
S.hub = { waiting: [card('a', 'D-4', 'T-4', 'four')] }; closeNotice('a/D-4');
console.log('[' + shown() + ']');
`)
	want := `A · T-2 two / a/D-1,s~b/D-3
A · T-2 two / s~b/D-3
 / 
[]`
	if out != strings.TrimSpace(want) {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

func TestManyNoticesAreHeldToAFew(t *testing.T) {
	out := node(t, noticesJS(t)+`
S.hub = { waiting: [1, 2, 3, 4, 5].map((n) => card('a', 'D-' + n, 'T-' + n, 'q' + n)) };
notifyWaiting();
const more = () => all(viewNotices(), (n) => n.props.id === 'notice-more').map(text).join();
for (const w of [1440, 1125]) {
  innerWidth = w; S.allNotices = false;
  console.log(rows().length + ' ' + more() + ' ' + text(rows()[0]).trim());
  all(viewNotices(), (n) => n.props.id === 'notice-more')[0].props.onclick();
  console.log(rows().length + ' ' + more());
}
`)
	want := `3 2 more waiting A · T-5 q5
5 Show fewer
1 4 more waiting A · T-5 q5
5 Show fewer`
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

func TestACardInViewNeedsNoNotice(t *testing.T) {
	out := node(t, noticesJS(t)+`
let top_ = 300;
const box = (top, bottom) => ({ getBoundingClientRect: () => ({ top, bottom }) });
const el = { getAttribute: () => 'D-1', getBoundingClientRect: () => ({ top: top_, bottom: top_ + 400 }) };
let strip = null; // the notices, stuck over the bottom where the page flows
const document = { hidden: false, querySelector: (s) => s === '.notices' ? strip : s === '.footbar' ? null : el, getElementById: () => box(60, 900) };
Object.assign(S, { view: 'factory', fid: 'a' });
const tryIt = (why) => { closedHeld = []; delete store['rigroll.closedCards']; sawCard(); console.log(why + ': ' + rows().length); };
tryIt('in view');
top_ = 700; strip = box(750, 900); tryIt('behind the strip'); strip = null;
top_ = 880; tryIt('below the fold'); top_ = -380; tryIt('scrolled past'); top_ = 300;
document.hidden = true; tryIt('tab hidden'); document.hidden = false;
S.settings = 'keys'; tryIt('under a window'); S.settings = null;
S.fid = 'b'; tryIt('another team');
`)
	want := `in view: 0
behind the strip: 1
below the fold: 1
scrolled past: 1
tab hidden: 1
under a window: 1
another team: 1`
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

func TestSettingsSaysWhatTheBrowserAllows(t *testing.T) {
	src := pageScript(t)
	js := noticesJS(t) + `
function keyRows() { return null; }
const window = { focus() {} };
let asked = 0, sent = 0;
class Notification { constructor() { sent++; } static requestPermission() { asked++; return Promise.resolve(); } }
` + fn(t, src, "setKeys") + fn(t, src, "testNotification") + `
const find = (id) => all(setKeys(), (n) => n.props.id === id)[0];
const say = (perm) => {
  if (perm) { window.Notification = Notification; Notification.permission = perm; } else delete window.Notification;
  console.log((perm || 'unsupported') + ' [' + (find('notify-test') ? 'test' : '') + (find('notify-ask') ? 'ask' : '') + '] ' + text(setKeys()));
};
say('granted'); find('notify-test').props.onclick();
say('denied'); say('default'); find('notify-ask').props.onclick(); say('');
setPref('notify', false); say('granted');
console.log(sent + ' ' + asked);
`
	lines := strings.Split(node(t, js), "\n")
	if len(lines) != 6 {
		t.Fatalf("%q", lines)
	}
	for i, want := range [][]string{
		{"granted [test]", "On:", "If nothing appears, your computer's own notification settings hold it back."},
		{"denied []", "Blocked:", "site settings for this page"},
		{"default [ask]", "Not asked, or not answered yet.", "If no question appears"},
		{"unsupported []", "This browser has no desktop notifications."},
		{"granted []", "Allowed by the browser, switched off here."},
	} {
		for _, w := range append(want, "A notice in the page shows for each card") {
			if !strings.Contains(lines[i], w) {
				t.Errorf("line %d lacks %q: %s", i, w, lines[i])
			}
		}
	}
	if lines[5] != "1 1" {
		t.Errorf("sent and asked: %s", lines[5])
	}
}

// The strip takes room from the view above it: nothing lies under a notice.
func TestNoticesLieOverNoContent(t *testing.T) {
	var rules []string
	for l := range strings.SplitSeq(string(page), "\n") {
		if i := strings.Index(l, ".notices{"); i >= 0 {
			rule, _, _ := strings.Cut(l[i:], "}")
			rules = append(rules, rule)
		}
	}
	all := strings.Join(rules, " ")
	for _, bad := range []string{"position:fixed", "position:absolute"} {
		if strings.Contains(all, bad) {
			t.Errorf("the notices float: %s", all)
		}
	}
	if len(rules) == 0 || !strings.Contains(rules[0], "flex:none") || !strings.Contains(rules[0], "background:var(--bg)") {
		t.Errorf("the notices have no room of their own: %s", all)
	}
}

// The page is drawn a quarter larger, so .root's least height is more window
// than it looks: with the strip under the view it must still fit a laptop.
func TestNoticesFitAShortWindow(t *testing.T) {
	src := pageScript(t)
	out := node(t, fn(t, src, "draw")+`
let tree, strip = null;
const app = { firstChild: {} };
const document = { getElementById: (id) => id === 'app' ? app : null, querySelector: () => null, documentElement: { style: {} } };
const S = { view: 'home', items: {}, open: {} };
const h = (tag, props) => ({ props: props || {} });
function behind(v) { return v; } function viewHome() {} function viewFactory() {} function viewLinking() {} function viewNotices() { return strip; }
function keepChosen(f) { f(); } function keepFocus(f) { f(); } function morph(a, b) { tree = b; }
function fitBoxes() {} function evenHeads() {} function planPlace() {} function anAfter() {} function sawCard() {} function curOpenId() {} function pref() {}
let queued;
for (const n of [null, {}]) { strip = n; draw(); console.log(/min-height: (\d+)px/.exec(tree.props.style)[1]); }
`)
	// In the chat the feed gives way and a long message scrolls in its box.
	for _, rule := range []string{".root:has(>.notices) [id=feed]{min-height:0 !important", ".root:has(>.notices) #say{max-height:"} {
		if !strings.Contains(string(page), rule) {
			t.Errorf("no rule %s", rule)
		}
	}
	// 640 without notices, as before; with them it fits a 650px window.
	if out != "640\n480" {
		t.Fatalf("got %q", out)
	}
}

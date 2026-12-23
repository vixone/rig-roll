package web

import (
	"regexp"
	"strings"
	"testing"
)

// treeJS is an h() that keeps the tree, so a test can find a button and
// click it; text() prints it with its marks.
const treeJS = `
function h(tag, props, ...kids) { return { tag, props: props || {}, kids: kids.flat(Infinity).filter((k) => k != null && k !== false) }; }
function icon() { return null; } const I = {};
function all(n, ok, out = []) { if (n && typeof n === 'object') { if (ok(n)) out.push(n); n.kids.forEach((k) => all(k, ok, out)); } return out; }
function text(n) { return n && typeof n === 'object' ? n.kids.map(text).join('') : String(n); }
`

// viewsJS is the switch's code cut from the page.
func viewsJS(t *testing.T, src string) string {
	t.Helper()
	v := regexp.MustCompile(`(?m)^const VIEWS = .*$`).FindString(src)
	if v == "" {
		t.Fatal("the page has no VIEWS")
	}
	return v + "\n" + fn(t, src, "viewOf") + fn(t, src, "setMode") + fn(t, src, "viewSwitch") + fn(t, src, "fullButton") + fn(t, src, "address") + fn(t, src, "readAddress") + fn(t, src, "an") + fn(t, src, "curOpenId")
}

// The switch beside the team's name has the words Tasks, Board, Chat and
// Analytics, marks the chosen one, and a click on it changes the
// view and the address.
func TestTheViewSwitchHasWordsAndMarksTheView(t *testing.T) {
	src := pageScript(t)
	js := treeJS + viewsJS(t, src) + `
let draws = 0, pushed = [], boards = 0;
function render() { draws++; }
function loadBoard() { boards++; }
const location = { pathname: '/f/team', search: '' };
function syncAddress(push) { pushed.push(address() + (push ? ' push' : '')); }
const S = { view: 'factory', fid: 'team', m: 'lead', open: { lead: 'T-3' }, mode: 'tasks' };
const marks = () => all(viewSwitch(), (n) => n.tag === 'button').map((b) => text(b) + '=' + b.props['aria-pressed']).join(',');
const sw = viewSwitch();
console.log(sw.props.role + ' ' + sw.props['aria-label'] + ' | ' + marks());
all(sw, (n) => n.tag === 'button' && text(n) === 'Chat')[0].props.onclick();
console.log(S.mode + ' ' + draws + ' ' + pushed.join(';') + ' | ' + marks());
all(viewSwitch(), (n) => n.tag === 'button' && text(n) === 'Board')[0].props.onclick();
console.log(S.mode + ' ' + boards + ' ' + pushed[1] + ' | ' + marks());
all(viewSwitch(), (n) => n.tag === 'button' && text(n) === 'Tasks')[0].props.onclick();
console.log(S.mode + ' ' + pushed[2]);
`
	got := strings.Split(node(t, js), "\n")
	want := []string{
		"group View | Tasks=true,Board=false,Chat=false,Analytics=false",
		"chat 1 /f/team?m=lead&open=T-3&view=chat push | Tasks=false,Board=false,Chat=true,Analytics=false",
		"board 1 /f/team?m=lead&open=T-3&view=board push | Tasks=false,Board=true,Chat=false,Analytics=false",
		"tasks /f/team?m=lead&open=T-3 push",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Loading an address with the view opens that view; without one, or with a
// name the page does not know, it opens Tasks.
func TestLoadingTheAddressOpensItsView(t *testing.T) {
	src := pageScript(t)
	js := treeJS + viewsJS(t, src) + `
const location = { pathname: '/f/team', search: '' };
const S = { view: 'home', fid: '', m: '', open: {}, mode: 'tasks' };
const out = [];
for (const q of ['?m=lead&view=chat', '?m=lead&open=T-3', '?view=nope', '?view=chat', '?view=board', '?view=analytics']) {
  location.search = q; readAddress(); out.push(S.view + ':' + S.mode);
}
// Analytics keeps the seat, its conversation and the request in the address;
// a request without a conversation, or a conversation without a seat, is dropped.
for (const q of ['?m=lead&view=analytics&seat=builder&conv=team-builder-T-7&req=12', '?m=lead&view=analytics&seat=builder', '?m=lead&view=analytics&conv=x&req=3', '?m=lead&view=analytics']) {
  location.search = q; readAddress(); const A = S.an; out.push([A.seat, A.conv, A.req].join('/') + '>' + address().replace(/^.*view=analytics/, ''));
}
location.search = '?m=lead&view=chat&seat=builder'; readAddress(); out.push(address());
console.log(out.join(' '));
`
	if got := node(t, js); got != "factory:chat factory:tasks factory:tasks factory:chat factory:board factory:analytics builder/team-builder-T-7/11>&seat=builder&conv=team-builder-T-7&req=12 builder//>&seat=builder //> //> /f/team?m=lead&open=T-3&view=chat" {
		t.Fatalf("views read from the address: %s", got)
	}
}

// The chat panel's own header keeps a full-screen button in both views. A
// click changes the view, the switch's mark and the address, and keeps the
// typed text, which lives in S.drafts.
func TestTheChatHeaderHasAFullScreenButton(t *testing.T) {
	src := pageScript(t)
	js := treeJS + viewsJS(t, src) + `
function render() {}
const location = { pathname: '/f/team', search: '' };
let addr = '';
function syncAddress() { addr = address(); }
const S = { view: 'factory', fid: 'team', m: 'builder', open: {}, mode: 'tasks', drafts: { builder: 'half a sentence' } };
const mark = () => all(viewSwitch(), (n) => n.props['aria-pressed'] === 'true').map(text).join();
const out = [];
for (let i = 0; i < 2; i++) {
  const b = fullButton(S.mode === 'chat');
  out.push(b.props.id + ' "' + b.props.title + '"');
  b.props.onclick();
  out.push(S.mode + ' ' + mark() + ' ' + addr + ' ' + S.drafts.builder);
}
console.log(out.join('\n'));
`
	want := `chat-full "Full screen"
chat Chat /f/team?m=builder&view=chat half a sentence
chat-full "Back to tasks"
tasks Tasks /f/team?m=builder half a sentence`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(fn(t, src, "chatPane"), "fullButton(full)") {
		t.Error("the chat panel's header has no full-screen button")
	}
}

// The Scaling sign shows only while scaling holds work back or is off.
func TestTheScalingSignShowsOnlyWhenItHoldsOrIsOff(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "scaleShown") + `
console.log([null, 'on', 'fixed', 'noroom', 'held', 'off'].map((s) => s ? s + '=' + scaleShown({ state: s }) : 'none=' + scaleShown(null)).join(' '));
`
	if got := node(t, js); got != "none=false on=false fixed=false noroom=false held=true off=true" {
		t.Fatalf("got %s", got)
	}
	if !strings.Contains(fn(t, src, "viewFactory"), "scaleShown(f.scaling) ? h('button', { class: 'hv ellip', id: 'scale-sign'") {
		t.Error("the top bar does not ask scaleShown before it draws the sign")
	}
}

// The top bar: the switch right after the team's name, no icon buttons and
// no address pill, and the right side in the owner's order.
func TestTheTopBarOrder(t *testing.T) {
	src := pageScript(t)
	for _, gone := range []string{"Show or hide the list", "Show or hide the chat", "'Chat full screen'", "S.chatFull", "S.showList", "S.showChat"} {
		if strings.Contains(src, gone) {
			t.Errorf("the page still has %q", gone)
		}
	}
	vf := fn(t, src, "viewFactory")
	hdr := vf[strings.Index(vf, "h('header'"):strings.Index(vf, "h('nav'")]
	if strings.Contains(hdr, "class: 'addr") || strings.Contains(hdr, "location.host") {
		t.Error("the team's top bar still has the address pill")
	}
	order := []string{"f.name, icon(I.down", "viewSwitch()", "h('div', { style: 'flex: 1' })", "ownerSign(f),", "id: 'held-line'", "id: 'auto-toggle'", "money(f.spend) + ' today'", "appButton(),", "'aria-label': 'Settings'"}
	at := -1
	for _, w := range order {
		i := strings.Index(hdr, w)
		if i < 0 {
			t.Fatalf("the top bar lacks %q", w)
		}
		if i < at {
			t.Errorf("%q is out of order", w)
		}
		at = i
	}
}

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
// The marks of the look: they carry no words, so the tests leave them out.
function glyph() { return null; } function ring() { return null; } function seatRing() { return null; }
function all(n, ok, out = []) { if (n && typeof n === 'object') { if (ok(n)) out.push(n); n.kids.forEach((k) => all(k, ok, out)); } return out; }
function text(n) { return n && typeof n === 'object' ? n.kids.map(text).join('') : String(n); }
`

// viewStubs stand in for the tasks of the team, which the views ask for.
const viewStubs = "\nconst itemsOf = () => [], lead = () => '', loadItem = () => {};\n"

// viewsJS is the switch's code cut from the page.
func viewsJS(t *testing.T, src string) string {
	t.Helper()
	v := regexp.MustCompile(`(?m)^const VIEWS = .*$`).FindString(src)
	if v == "" {
		t.Fatal("the page has no VIEWS")
	}
	marks := regexp.MustCompile(`(?m)^const VIEW_ICON = .*$`).FindString(src)
	if marks == "" {
		t.Fatal("the page has no VIEW_ICON")
	}
	return v + "\n" + marks + viewStubs + fn(t, src, "viewOf") + fn(t, src, "setMode") + fn(t, src, "viewButton") + fn(t, src, "viewSwitch") + fn(t, src, "chatAlone") + fn(t, src, "setAlone") + fn(t, src, "firstShown") + fn(t, src, "lineOrder") + fn(t, src, "openHolds") + fn(t, src, "fullButton") + fn(t, src, "address") + fn(t, src, "readAddress") + fn(t, src, "an") + fn(t, src, "curOpenId")
}

// allViews is every way to a view: the heading over the tasks, and the rows
// of the sidebar.
const allViews = `
const viewButtons = () => all(h('div', null, viewButton(VIEWS[0], 'sb-title', 'Tasks'), viewSwitch()), (n) => n.tag === 'button');
const marks = () => viewButtons().map((b) => b.props['data-view'] + '=' + b.props['aria-pressed']).join(',');
const goTo = (id) => viewButtons().find((b) => b.props['data-view'] === id).props.onclick();
`

// The sidebar has the views Chat, Board and Analytics as rows, and Tasks as
// the heading over the tasks; it marks the chosen one, and a click on one
// changes the view and the address.
func TestTheViewSwitchHasWordsAndMarksTheView(t *testing.T) {
	src := pageScript(t)
	js := treeJS + viewsJS(t, src) + allViews + `
let draws = 0, pushed = [], boards = 0;
function render() { draws++; }
function loadBoard() { boards++; }
const location = { pathname: '/f/team', search: '' };
function syncAddress(push) { pushed.push(address() + (push ? ' push' : '')); }
const S = { view: 'factory', fid: 'team', m: 'lead', open: { lead: 'T-3' }, items: { 'T-3': {} }, mode: 'tasks' };
const sw = viewSwitch();
console.log(sw.props.role + ' ' + sw.props['aria-label'] + ' | ' + sw.kids.map(text).join(',') + ' | ' + marks());
goTo('chat'); console.log(S.mode + ' ' + draws + ' ' + pushed.join(';') + ' | ' + marks());
goTo('board'); console.log(S.mode + ' ' + boards + ' ' + pushed[1] + ' | ' + marks());
goTo('tasks'); console.log(S.mode + ' ' + pushed[2]);
`
	got := strings.Split(node(t, js), "\n")
	want := []string{
		"group View | ChatC,BoardB,AnalyticsA | tasks=true,chat=false,board=false,analytics=false",
		"chat 1 /f/team?m=lead&open=T-3&view=chat push | tasks=false,chat=true,board=false,analytics=false",
		"board 1 /f/team?m=lead&open=T-3&view=board push | tasks=false,chat=false,board=true,analytics=false",
		"tasks /f/team?m=lead&open=T-3 push",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(fn(t, src, "sideTasks"), "viewButton(VIEWS[0], 'sb-title', 'Tasks'") {
		t.Error("the heading over the tasks does not open Tasks")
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

// The Board's panel has a full-screen button. A click opens the same chat in
// the Chat view, with its mark and address, and keeps the typed text, which
// lives in S.drafts. There the same button leaves full screen again.
func TestTheBoardsChatOpensFullScreen(t *testing.T) {
	src := pageScript(t)
	js := treeJS + viewsJS(t, src) + allViews + `
function render() {}
const setPref = () => {};
const location = { pathname: '/f/team', search: '' };
let addr = '';
function syncAddress() { addr = address(); }
const S = { view: 'factory', fid: 'team', m: 'builder', open: {}, mode: 'board', drafts: { builder: 'half a sentence' } };
const b = fullButton();
console.log(b.props.id + ' "' + b.props.title + '"');
b.props.onclick();
console.log(S.mode + ' ' + marks() + ' ' + addr + ' ' + S.drafts.builder);
const own = () => { const x = fullButton(true); return chatAlone() + ' "' + x.props.title + '" ' + x.props['aria-pressed']; };
console.log(own()); fullButton(true).props.onclick(); console.log(S.mode, own());
`
	want := `chat-full "Full screen"
chat tasks=false,chat=true,board=false,analytics=false /f/team?m=builder&view=chat half a sentence
true "Leave full screen (F)" true
chat false "Full screen (F)" false`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(fn(t, src, "panelWho"), "fullButton(!!own),") {
		t.Error("a chat's row has no full-screen button")
	}
}

// The Scaling sign shows only while scaling holds work back, or tasks wait
// because it is off.
func TestTheScalingSignShowsOnlyWhenItHoldsOrIsOff(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "scaleShown") + `
console.log([null, 'on', 'fixed', 'noroom', 'held', 'off'].map((s) => s ? s + '=' + scaleShown({ state: s }) : 'none=' + scaleShown(null)).join(' '));
`
	if got := node(t, js); got != "none=false on=false fixed=false noroom=false held=true off=false" {
		t.Fatalf("got %s", got)
	}
	if !strings.Contains(fn(t, src, "headBar"), "scaleShown(f.scaling) ? h('button', { class: 'hv ellip', id: 'scale-sign'") {
		t.Error("the top bar does not ask scaleShown before it draws the sign")
	}
}

// The header of a page: where you are on the left, then what needs a look,
// then Auto, the spend and Rebuild, always at the same place. The sidebar
// holds the rest: the team's name, the views, the tasks, and at its foot
// All factories and Settings.
func TestTheHeaderAndTheSidebarsOrder(t *testing.T) {
	src := pageScript(t)
	for _, gone := range []string{"Show or hide the list", "Show or hide the chat", "'Chat full screen'", "S.chatFull", "S.showList", "S.showChat"} {
		if strings.Contains(src, gone) {
			t.Errorf("the page still has %q", gone)
		}
	}
	for name, order := range map[string][]string{
		"headBar": {"'aria-label': 'Where you are'", "h('div', { style: 'flex: 1' })", "lateSign(f),", "id: 'scale-sign'", "id: 'held-line'", "id: 'auto-toggle'", "id: 'spend-open'", "appButton()"},
		"sideBar": {"id: 'fac-switch'", "ownerSign(f),", "jumpBox(),", "viewSwitch()", "sideTasks(),", "id: 'go-home'", "id: 'open-settings'"},
	} {
		body, at := fn(t, src, name), -1
		if strings.Contains(body, "location.host") {
			t.Errorf("%s shows the page's address", name)
		}
		for _, w := range order {
			i := strings.Index(body, w)
			if i < 0 {
				t.Fatalf("%s lacks %q", name, w)
			}
			if i < at {
				t.Errorf("%s: %q is out of order", name, w)
			}
			at = i
		}
	}
}

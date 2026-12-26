package web

import (
	"strings"
	"testing"
)

// panelJS is the board with the real chat pane and its parts (T-112):
// the chat's own deeper pieces (a feed entry, the files row) are stubs.
func panelJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	code := boardJS(t)
	for _, name := range []string{"chatPane", "ctxMeter", "feedRows", "stepsBox", "attachButton", "copyChips", "copyChip", "scaleChoice", "isOff", "offText", "openSeatCopies"} {
		code += fn(t, src, name)
	}
	return code + `
const SCALE_DECIDES = 'rig-roll decides';
Date.now = () => NOW;
function feedEntry(e) { return h('p', { class: 'entry' }, e.text); }
function attRow() { return null; }
function md(x) { return x; }
function send() {} function stopMember() {} function syncBox() {} function fitBox() {} function pasteFiles() {} function addFiles() {}
function scaleEditor(m) { return h('div', { class: 'scale-ctl' }); }
Object.assign(S, { feeds: {}, partial: {}, atts: {}, drafts: {}, sending: false, scaleDraft: {}, fac: {} });
const BUILDER = { name: 'builder', displayName: 'Builder', status: 'working', model: 'anthropic/claude-opus-5-5', lowest: 2, highest: 4, running: true,
  context: { tokens: 12000, window: 1000000, percent: 1 }, handoverTokens: 175000,
  copies: [{ name: 'builder-1', displayName: 'Builder-1', task: 'T-5', stage: 'build', status: 'working', running: true },
    { name: 'builder-2', displayName: 'Builder-2', task: 'T-6', stage: 'build', status: 'working', running: true },
    { name: 'builder-3', displayName: 'Builder-3', task: '', status: 'idle', running: true },
    { name: 'builder-4', displayName: 'Builder-4', task: '', status: 'idle', running: true }] };
MEMBERS[1] = BUILDER;
MEMBERS[0].handoverTokens = 175000;
const LK = { color: '#3DD6C3' };
const panelOf = (mem) => find(boardView(mem, LK), (n) => n.props.id === 'board-panel');
const labelled = (n, re) => all(n, (x) => re.test(x.props['aria-label'] || ''));
`
}

// The Board's task panel: two rows, then the chat. No copy chips, no
// "Copies of …", no scale control, no Settings button under the box; the
// feed shows only the copy on this task.
func TestTheBoardPanelHasTwoRowsThenTheChat(t *testing.T) {
	js := panelJS(t) + `
S.feeds.builder = [{ copy: 'builder-1', text: 'mine' }, { copy: 'builder-2', text: 'other' }, { text: 'shared' }];
boardCard(BOARD.tasks[0], NOW).props.onclick();
const p = panelOf(BUILDER);
console.log(p.kids.length + ' ' + p.kids.slice(0, 2).map((k) => k.props['data-row']).join(','));
const pane = find(p.kids[2], (n) => n.tag === 'section');
console.log(pane.kids[0].props.id);
const row1 = p.kids[0], row2 = p.kids[1];
console.log(text(row1) + ' | ' + all(row1, (n) => n.tag === 'button').map((b) => b.props.id).join(','));
console.log(text(row2));
console.log(labelled(p, /^Copies of/).length + ' ' + all(p, (n) => /scale/.test(n.props.class || '')).length + ' ' + all(pane, (n) => n.tag === 'button' && text(n) === 'Settings').length + ' ' + text(p).includes('Show in Tasks'));
console.log(all(find(pane, (n) => n.props.id === 'feed'), (n) => n.props.class === 'entry').map(text).join(','));
console.log(text(find(pane, (n) => n.props.class === 'live')));
BUILDER.context.tokens = 150000;
console.log(find(panelOf(BUILDER), (n) => n.props.class === 'panel-ctx').props.style);
BUILDER.runsOn = 'Runs on sonnet until 14:00.';
const pane2 = find(panelOf(BUILDER).kids[2], (n) => n.tag === 'section');
console.log(pane2.kids[0].props.class + ' ' + pane2.kids[1].props.id);
`
	want := "3 task,who\n" +
		"feed\n" +
		"T-5Make the parser <b>fast</b>Open | panel-open,board-close\n" +
		"Builder-1building · 2 hopus-5-5 · 12k of 1M\n" +
		"0 0 0 false\n" +
		"mine,shared\n" +
		"Builder-1 is working\n" +
		"color: var(--you)\n" +
		"runs-on feed"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The More menu holds Open the task, Change model, Compact and Fresh start
// (on while the copy works too, with the fresh-start figure) and Settings
// for the seat. Each does what it says and closes the menu first; Escape
// and a press outside close it; the arrow keys move in it.
func TestTheMoreMenuOfTheBoardPanel(t *testing.T) {
	js := panelJS(t) + `
boardCard(BOARD.tasks[0], NOW).props.onclick();
const more = () => find(panelOf(BUILDER), (n) => n.props.id === 'more-btn');
console.log(more().props['aria-haspopup'] + ' ' + more().props['aria-expanded'] + ' ' + !!find(panelOf(BUILDER), (n) => n.props.id === 'more-menu'));
more().props.onclick();
console.log(S.moreOpen + ' ' + focused + ' ' + more().props['aria-expanded']);
const menu = () => find(panelOf(BUILDER), (n) => n.props.id === 'more-menu');
const items = () => all(menu(), (n) => n.props.role === 'menuitem');
console.log(menu().props.role + ' | ' + items().map((b) => text(b) + (b.props['aria-disabled'] ? ' (off)' : '')).join(' | '));
// Pressed while the copy works, they ask too (T-284).
items()[2].props.onclick();
console.log(actions.join(',') + ' ' + S.moreOpen);
actions.length = 0;
BUILDER.status = 'idle';
const pick = (i) => { S.moreOpen = true; const b = items()[i]; b.props.onclick(); return text(b.kids[0]) + ' -> ' + S.moreOpen; };
console.log(pick(2) + ' ' + actions.join(','));
console.log(pick(3) + ' ' + actions.join(','));
console.log(pick(1) + ' ' + settings.join(',') + ' ' + S.revealNext);
S.settings = null;
console.log(pick(4) + ' ' + settings.join(','));
S.settings = null;
console.log(pick(0) + ' ' + opened.join(',') + ' [' + S.boardOpen + ']');
// Escape, then a press outside, then a press inside.
boardCard(BOARD.tasks[0], NOW).props.onclick();
S.moreOpen = true; focused = '';
console.log(moreEscape() + ' ' + S.moreOpen + ' ' + focused + ' ' + moreEscape());
const at = (inside) => ({ target: { closest: () => inside } });
S.moreOpen = true; moreOutside(at(true)); console.log(S.moreOpen);
moreOutside(at(false)); console.log(S.moreOpen);
// The arrow keys move through the entries and wrap.
const els = ['a', 'b', 'c'].map((id) => ({ id, focus() { document.activeElement = this; } }));
const box = { querySelectorAll: () => els };
let stopped = 0;
const key = (k) => { moreKey({ key: k, preventDefault() {}, stopImmediatePropagation() { stopped++; } }, box); return document.activeElement.id; };
document.activeElement = els[0];
console.log([key('ArrowDown'), key('ArrowDown'), key('ArrowDown'), key('ArrowUp'), key('End'), key('Home')].join('') + ' ' + stopped);
`
	want := "menu false false\n" +
		"true more-0 true\n" +
		"menu | Open the task | Change modelclaude-opus-5-5 | Compact12k of 1M used · fresh start at 175k | Fresh start | Settings for Builder\n" +
		"compact false\n" +
		"Compact -> false compact\n" +
		"Fresh start -> false compact,fresh\n" +
		"Change model -> false agent model-q\n" +
		"Settings for Builder -> false agent,agent\n" +
		"Open the task -> false lead T-5 []\n" +
		"true false more-btn false\n" +
		"true\nfalse\n" +
		"bcacca 6"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	src := pageScript(t)
	esc := src[strings.Index(src, "if (ev.key === 'Escape') {"):]
	if a, b := strings.Index(esc, "moreEscape()"), strings.Index(esc, "closeBoardChat()"); a < 0 || a > b {
		t.Error("Escape does not close the More menu before the panel")
	}
	if !strings.Contains(src, "document.addEventListener('pointerdown', moreOutside, true);") {
		t.Error("a press outside does not close the More menu")
	}
}

// The scale control lives in Settings, Members only: a seat's row opens
// its window at its value, one at a time, and no chat pane has one. A seat's
// chat keeps the chips of its several copies; How many copies in its More
// menu opens Members with that seat's window open; a hold adds one line.
// The Lead has no such row and no editor.
func TestTheScaleControlLivesOnlyInMembers(t *testing.T) {
	src := pageScript(t)
	js := panelJS(t) + fn(t, src, "setPicker") + fn(t, src, "setMembers") + fn(t, src, "memberFresh") + fn(t, src, "memberCopies") + fn(t, src, "freshWords") + fn(t, src, "freshNever") + fn(t, src, "scaleHeadline") + fn(t, src, "draftChanged") + `
const SET_HELP = '', THINK_ALL = ['low', 'high'];
function fallbackRows() { return null; } function cfgStep() { return null; } function removeSeat() {} function patchMember() {} function modelPicker() { return h('div', { class: 'model-pick' }); } function pickKey() {}
S.scale = { roles: [{ name: 'builder', waiting: 2 }], notes: [], tasks: [], holds: [], entries: [] };
S.models = [{ provider: 'anthropic', id: 'claude-opus-5-5' }];
const REVIEWER = { name: 'reviewer', displayName: 'Reviewer', lowest: 1, highest: 2, copies: [], context: {} };
MEMBERS.push(REVIEWER);
const editors = () => all(setMembers(), (n) => n.props.class === 'seat-card').map((c) => c.props.id + ':' + all(c, (n) => n.props.class === 'scale-ctl').length).join(' ');
console.log(editors());
S.cell = 'ms-builder'; console.log(editors() + ' | ' + text(find(setMembers(), (n) => n.props.class === 'seat-now')));
S.cell = 'ms-lead'; console.log(editors());
S.cell = '';
const LEAD = MEMBERS[0];
S.m = 'builder'; S.mode = 'chat';
for (const mem of [BUILDER, LEAD]) {
  const pane = chatPane(mem, LK, true);
  console.log(mem.name + ': ' + all(pane, (n) => n.props.class === 'scale-ctl').length + ' ' + labelled(pane, /^Copies of/).length);
}
const row = copyChips(BUILDER, '16px');
console.log(text(find(row, (n) => n.props.class === 'copies-row')) + ' | ' + all(row, (n) => n.props.class === 'seat-hold').length);
moreEntries(BUILDER, {}).find((e) => e.label === 'How many copies').act();
console.log(settings.join(',') + ' ' + S.settings + ' ' + S.cell + ' ' + S.seatNext);
BUILDER.pin = { n: 3, by: 'owner' };
console.log(moreEntries(BUILDER, {}).find((e) => e.label === 'How many copies').small);
BUILDER.hold = { wait: 'Held: 3 is Builder\'s highest.', kind: 'highest' };
let hold = find(copyChips(BUILDER, '16px'), (n) => n.props.class === 'seat-hold');
console.log(text(hold) + ' ' + hold.props.style.includes('var(--you)'));
BUILDER.hold.kind = 'failing';
hold = find(copyChips(BUILDER, '16px'), (n) => n.props.class === 'seat-hold');
console.log(hold.props.style.includes('var(--bad)') + ' ' + String(copyChips(LEAD, '16px')));
`
	want := "seat-lead:0 seat-builder:0 seat-reviewer:0\n" +
		"seat-lead:0 seat-builder:1 seat-reviewer:0 | 4 copies now · 2 stages wait\n" +
		"seat-lead:0 seat-builder:0 seat-reviewer:0\n" +
		"builder: 0 1\n" +
		"lead: 0 0\n" +
		"All copiesBuilder-1 · T-5 buildBuilder-2 · T-6 buildBuilder-3 · idleBuilder-4 · idle | 0\n" +
		"members members ms-builder builder\n" +
		"Fixed at 3 by you\n" +
		"Held: 3 is Builder's highest. true\n" +
		"true null"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	for _, gone := range []string{"function scaleControl(", "scaleOpen", "scaleEditor(mem, 'tab')"} {
		if strings.Contains(src, gone) {
			t.Errorf("the page still has %q", gone)
		}
	}
	if strings.Count(src, "scaleEditor(") != 2 { // the definition and the Copies window
		t.Errorf("scaleEditor is used %d times", strings.Count(src, "scaleEditor("))
	}
	if !strings.Contains(src, "if (S.seatNext && S.settings === 'members') { const el = document.getElementById('seat-' + S.seatNext); if (el) { el.scrollIntoView(") {
		t.Error("Members does not bring the seat's row into view")
	}
}

package web

import (
	"testing"
)

// panelJS is the real chat pane and its parts, with the board's code:
// the chat's own deeper pieces (a feed entry, the files row) are stubs.
func panelJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	code := boardJS(t)
	for _, name := range []string{"chatPane", "chatBox", "composer", "isHeld", "liveLine", "ctxMeter", "fullPoint", "titleCase", "feedRows", "stepsBox", "attachButton", "chatMore", "appNews", "chatWho", "chatSet", "chatMine", "autoButton", "chatDoes", "copyTask", "copyStrip", "holdLine", "showItem", "scaleChoice", "isOff", "offText", "openSeatCopies"} {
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
const labelled = (n, re) => all(n, (x) => re.test(x.props['aria-label'] || ''));
`
}

// The More menu closes on Escape and on a press outside it, and the arrow keys
// move in it.
func TestTheMoreMenusKeysAndPresses(t *testing.T) {
	js := panelJS(t) + `
S.boardOpen = 'T-5'; S.moreOpen = true; focused = '';
console.log(moreEscape() + ' ' + S.moreOpen + ' ' + focused + ' ' + moreEscape());
const at = (inside) => ({ target: { closest: () => inside } });
S.moreOpen = true; moreOutside(at(true)); console.log(S.moreOpen);
moreOutside(at(false)); console.log(S.moreOpen);
const els = ['a', 'b', 'c'].map((id) => ({ id, focus() { document.activeElement = this; } }));
const box = { querySelectorAll: () => els };
let stopped = 0;
const key = (k) => { moreKey({ key: k, preventDefault() {}, stopImmediatePropagation() { stopped++; } }, box); return document.activeElement.id; };
document.activeElement = els[0];
console.log([key('ArrowDown'), key('ArrowDown'), key('ArrowDown'), key('ArrowUp'), key('End'), key('Home')].join('') + ' ' + stopped);
`
	want := "true false more-btn false\n" +
		"true\nfalse\n" +
		"bcacca 6"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The scale control lives in Settings, Members only: a seat's row opens
// its window at its value, one at a time, and no chat pane has one. A seat's
// chat keeps the strip of its several copies; How many copies in its More
// menu opens Members with that seat's window open; a copy that cannot start
// adds one line.
// The Lead has no such row and no editor.
func TestTheScaleControlLivesOnlyInMembers(t *testing.T) {
	src := pageScript(t)
	js := panelJS(t) + fn(t, src, "setPicker") + fn(t, src, "setMembers") + fn(t, src, "memberFresh") + fn(t, src, "memberCopies") + fn(t, src, "freshWords") + fn(t, src, "freshNever") + fn(t, src, "fullPoint") + fn(t, src, "draftChanged") + `
const SET_HELP = '', THINK_ALL = ['low', 'high'];
function fallbackRows() { return null; } function cfgStep() { return null; } function removeSeat() {} function patchMember() {} function modelPicker() { return h('div', { class: 'model-pick' }); } function pickKey() {}
S.scale = { roles: [{ name: 'builder', waiting: 2 }], notes: [], tasks: [], holds: [], entries: [] };
S.models = [{ provider: 'anthropic', id: 'claude-opus-5-5' }];
const REVIEWER = { name: 'reviewer', displayName: 'Reviewer', lowest: 1, highest: 2, copies: [], context: {} };
MEMBERS.push(REVIEWER);
const editors = () => all(setMembers(), (n) => n.props.class === 'seat-card').map((c) => c.props.id + ':' + all(c, (n) => n.props.class === 'scale-ctl').length).join(' ');
console.log(editors());
S.cell = 'ms-builder'; console.log(editors());
S.cell = 'ms-lead'; console.log(editors());
S.cell = '';
const LEAD = MEMBERS[0];
S.m = 'builder'; S.mode = 'chat';
for (const mem of [BUILDER, LEAD]) {
  const pane = chatPane(mem, LK);
  console.log(mem.name + ': ' + all(pane, (n) => n.props.class === 'scale-ctl').length + ' ' + labelled(pane, /^Copies of/).length);
}
console.log(all(copyStrip(BUILDER), (n) => n.tag === 'button').map(text).join(','));
moreEntries(BUILDER, BUILDER.copies[0]).find((e) => e.label === 'How many copies').act();
console.log(settings.join(',') + ' ' + S.settings + ' ' + S.cell + ' ' + S.seatNext);
BUILDER.pin = { n: 3, by: 'owner' };
console.log(moreEntries(BUILDER, BUILDER.copies[0]).find((e) => e.label === 'How many copies').small);
BUILDER.hold = { wait: 'Held: 3 is Builder\'s highest.', kind: 'highest' };
console.log(String(holdLine(BUILDER)));
BUILDER.hold.kind = 'failing';
console.log(text(holdLine(BUILDER)) + ' ' + String(copyStrip(LEAD)));
`
	want := "seat-lead:0 seat-builder:0 seat-reviewer:0\n" +
		"seat-lead:0 seat-builder:1 seat-reviewer:0\n" +
		"seat-lead:0 seat-builder:0 seat-reviewer:0\n" +
		"builder: 0 1\n" +
		"lead: 0 0\n" +
		"All,1,2,3,4\n" +
		"members members ms-builder builder\n" +
		"Fixed at 3 by you\n" +
		"null\n" +
		"Held: 3 is Builder's highest. null"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

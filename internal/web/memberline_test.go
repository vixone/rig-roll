package web

import (
	"strings"
	"testing"
)

// Settings, Members: each member is one line, and a value opens a small
// window where it is changed (T-298).

// memberLineJS is Members with its windows; the pickers and fields inside
// them are stubs.
func memberLineJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	js := panelJS(t)
	for _, name := range []string{"setMembers", "memberCopies", "freshWords", "freshNever", "memberFresh", "memberClose", "memberEscape", "memberOutside",
		"scaleHeadline", "draftChanged", "scaleBase", "scaleDraftOf", "scaleChecks", "scaleBody", "saveScale"} {
		js += fn(t, src, name)
	}
	return js + `
const THINK_ALL = ['off', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'];
function fallbackRows() { return null; } function cfgStep(o) { return h('input', { id: o.id }); } function removeSeat() {} function patchMember() {}
function modelPicker() { return h('div', { class: 'model-pick' }); } function pickKey() {} function loadFactory() {} function soon() {}
S.models = [{ provider: 'anthropic', id: 'claude-opus-5-5', contextWindow: 1000000 }, { provider: 'anthropic', id: 'small', contextWindow: 100000 }];
S.settings = 'members';
S.scale = { roles: [{ name: 'builder', waiting: 2 }] };
Object.assign(BUILDER, { role: 'implement', thinking: 'high', thinkingLevels: ['off', 'high'], removable: true });
const REVIEWER = { name: 'reviewer', role: 'review', displayName: 'Reviewer', model: 'anthropic/claude-opus-5-5', lowest: 1, highest: 1, copies: [], context: {}, handoverTokens: 0 };
MEMBERS.push(REVIEWER);
const byId = (id) => find(setMembers(), (n) => n.props.id === id);
const click = (id) => byId(id).props.onclick();
const wins = () => all(setMembers(), (n) => /(^| )mwin( |$)/.test(n.props.class || ''));
const rows = () => all(setMembers(), (n) => n.props.class === 'seat-card');
`
}

func TestAMemberIsOneLineOfValues(t *testing.T) {
	js := memberLineJS(t) + `
console.log(['mm-builder', 'mt-builder', 'ms-builder', 'mfb-builder', 'ms-reviewer', 'mfb-reviewer'].map((id) => text(byId(id))).join('|'));
console.log(!!byId('ms-lead') + ' ' + text(rows()[0]).includes('Always one') + ' ' + rows().length + ' ' + wins().length);
console.log([{ lead: true }, { pin: { n: 2 }, lowest: 1, highest: 6 }, { lowest: 1, highest: 1 }, { lowest: 3, highest: 3 }, { lowest: 0, highest: 4 }].map(memberCopies).join('|'));
console.log([0, 175000, 175500, 900, 1000000].map(freshWords).join('|'));
`
	want := "claude-opus-5-5|high|2 to 4|175k|Always one|Never\n" +
		"false true 3 0\n" +
		"Always one|Fixed at 2|Always one|Always 3|0 to 4\n" +
		"Never|175k|175.5k|900|1000k"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestOneMemberWindowIsOpenAtATimeAndHoldsItsExplanation(t *testing.T) {
	js := memberLineJS(t) + `
const state = () => S.cell + ' ' + wins().length + ' ' + S.focusNext;
click('mm-builder'); console.log(state() + ' ' + byId('mm-builder').props['aria-expanded']);
console.log(text(wins()[0]));
console.log(text(wins()[0]).includes('--review-model'));
click('mm-reviewer'); console.log(text(wins()[0]).includes('--review-model'));
S.models = null; console.log(text(wins()[0]).startsWith('Asking Pi which models it can reach…') + ' ' + !!find(setMembers(), (n) => n.props.class === 'model-pick') + ' ' + !!byId('mm-reviewer').props.disabled);
S.models = [];
click('mt-builder'); console.log(S.cell + ' ' + wins().length + ' ' + S.pickFocus + ' ' + all(wins()[0], (n) => n.props.role === 'option').map((n) => text(n) + (n.props['aria-selected'] === 'true' ? '*' : '')).join(','));
click('ms-builder'); console.log(state());
console.log(text(wins()[0]) + ' ' + !!find(wins()[0], (n) => n.props.class === 'scale-ctl'));
click('mfb-builder'); console.log(state() + ' ' + !!find(wins()[0], (n) => n.props.id === 'mf-builder'));
console.log(text(wins()[0]));
click('mfb-builder'); console.log(S.cell + '.' + wins().length);
`
	want := "mm-builder 1 model-q true\n" +
		"The models are the ones Pi can reach with the account it is signed in to. A change applies at once and is kept across restarts.\n" +
		"false\n" +
		"true\n" +
		"true false false\n" +
		"mt-builder 1 true off,high*\n" +
		"ms-builder 1 sc-size-auto-builder\n" +
		"4 copies now · 2 stages waitrig-roll decides, 2 to 4Remove this seat true\n" +
		"mfb-builder 1 mf-builder true\n" +
		"Fresh start atWhen a session holds more tokens than this, the member writes a handover note and continues in a fresh session. 0 for never.How sessions workWorking members start a new Pi session for each task; the Lead keeps one.The Lead, or a member in its own chat, that ends a turn past its number starts fresh by itself while idle, so its next turn starts at once.Below that number, Pi summarises older messages on its own when the context is nearly full.\n" +
		".0"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTheAmberLinesUnderAMember(t *testing.T) {
	js := memberLineJS(t) + `
const lines = () => rows().map((r) => all(r, (n) => /mhint/.test(n.props.class || '')).map(text).join(' + ')).map((t, i) => i + ':' + t).join('\n');
console.log(lines());
BUILDER.line = 'opus'; REVIEWER.line = 'opus'; BUILDER.model = 'anthropic/small';
console.log(lines());
delete BUILDER.line; delete REVIEWER.line; REVIEWER.model = 'openai/gpt';
console.log(lines());
`
	same := "Reviewer reviews on the same provider (anthropic) as Builder. A review is more independent on another one."
	never := "This model holds 100k tokens, so the fresh start will not come. Pi's own compaction applies."
	want := "0:\n1:\n2:" + same + "\n" +
		"0:\n1:" + never + "\n2:\n" +
		"0:\n1:" + never + "\n2:"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	src := pageScript(t)
	body := fn(t, src, "setMembers")
	for _, gone := range []string{"members-help", "var(--you-tint)", "SET_HELP"} {
		if strings.Contains(body, gone) {
			t.Errorf("Members still has %q", gone)
		}
	}
}

func TestAMemberWindowClosesByEscapeOrAPressOutside(t *testing.T) {
	js := memberLineJS(t) + `
console.log(memberEscape());
click('ms-builder'); S.focusNext = '';
console.log(memberEscape() + ' [' + S.cell + '] ' + S.focusNext + ' ' + wins().length);
// A number typed and not entered goes with the window.
click('mfb-builder'); S['mf:team:builder'] = '9'; document.activeElement = { id: 'mf-builder', value: '9' };
memberEscape(); console.log(S['mf:team:builder'] + ' ' + document.activeElement.value + ' ' + S.focusNext);
const at = (inside) => ({ target: { closest: () => inside } });
BUILDER.handoverTokens = 175000;
click('mt-builder'); S.focusNext = '';
memberOutside(at(true)); console.log(S.cell);
memberOutside(at(false)); console.log('[' + S.cell + '] [' + S.focusNext + ']');
// A question that comes after the window was closed opens it again.
(async () => {
  answers = [{ error: 'x', confirm: 'Past Highest?' }];
  await saveScale(BUILDER);
  console.log(S.cell);
  S.cell = 'mm-lead'; answers = [{ error: 'No.' }];
  await saveScale(BUILDER);
  console.log(S.cell);
})();
`
	want := "false\n" +
		"true [] ms-builder 0\n" +
		"null 175000 mfb-builder\n" +
		"mt-builder\n" +
		"[] []\n" +
		"ms-builder\n" +
		"mm-lead"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	src := pageScript(t)
	for _, want := range []string{"else if (memberEscape()) ev.preventDefault();\n    else if (pickEscape())", "document.addEventListener('pointerdown', memberOutside, true);"} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

package web

import "testing"

// A goal at its limits (T-257): the card at the spending cap asks for one new
// cap, and the plan card warns when today's spend limit is below the cap.
func TestTheCapCardAndThePlanCardsWarning(t *testing.T) {
	src := pageScript(t)
	js := treeJS + paneJS(t, src) + fn(t, src, "planDraft") + fn(t, src, "planNumbers") + fn(t, src, "planSent") + fn(t, src, "money") + `
const S = { critOpen: {}, items: {}, otherText: '', fac: { spendLimit: 50 } };
const sent = [];
function answer(...a) { sent.push(a); } function render() {}
function numField(o) { return h('input', { id: o.id, value: o.value, onSet: o.onSet }); }
function decHead() { return 'card'; } function nameOf(x) { return x; } function linkify(x) { return x; }
const cap = { id: 'D-2', kind: 'cap', question: 'Raise?', evidence: [], plan: { workers: 6, cap: 200 } };
const draw = (c) => decisionCard(c, { id: 'T-1', state: 'open' }, true);
const fields = (c) => all(draw(c), (n) => n.tag === 'input').map((n) => n.props.id + '=' + n.props.value).join(' ');
const buttons = (c) => all(draw(c), (n) => n.props['data-answer']).map(text).join(', ');
const warning = (c) => all(draw(c), (n) => n.props.id === 'plan-warn').map(text).join('');
const yes = (c) => { all(draw(c), (n) => n.props['data-answer'] === 'yes')[0].props.onclick(); console.log(JSON.stringify(sent.pop())); };
console.log(fields(cap));
console.log(buttons(cap));
yes(cap);
console.log('[' + warning(cap) + ']');
const plan = { id: 'D-1', kind: 'plan', question: 'Start?', evidence: [], plan: { workers: 6, cap: 100 } };
console.log(warning(plan));
for (const limit of [100, 150, 0]) { S.fac.spendLimit = limit; console.log('[' + warning(plan) + ']'); }
S.fac.spendLimit = 50;
all(draw(plan), (n) => n.props.id === 'plan-cap')[0].props.onSet('40');
console.log('[' + warning(plan) + ']');
`
	want := `plan-cap=200
Raise the cap, Stop the goal
["D-2","yes","",false,{"workers":6,"cap":200}]
[]
Today's spend limit is $50.00, lower than this cap: rig-roll asks you about that limit first.
[]
[]
[]
[]`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The goal's own page says in full why the goal or a piece waits; the top
// bar's line is cut off on a narrow screen.
func TestATaskHeldAtALimitSaysWhyOnItsPage(t *testing.T) {
	src := pageScript(t)
	js := treeJS + paneJS(t, src) + `
const LEAD = { name: 'lead', lead: true, displayName: 'Lead', copies: [] }, lead = () => 'lead';
const S = { m: 'lead', critOpen: {}, items: {}, otherText: '', fac: { items: [] } };
function curOpenId() { return 'T-1'; } function members() { return [LEAD]; }
function slOf() { return ['Blocked', '', '']; } function memberLook() { return { color: '', tint: '' }; }
function blockColor() { return ''; } function blockTo() { return ''; } function nameOf(x) { return x; }
function canEditTask() { return false; } function canRenameTask() { return false; } function lineMoves() { return {}; } function stateButton() { return ''; }
function criteriaBox() { return null; } function metWords() { return ''; }
function doneForGood() { return false; } function linkify(x) { return x; } function md(x) { return x; }
S.items['T-1'] = { id: 'T-1', kind: 'conversation', member: 'lead', title: 'x', state: 'open', lane: 'blocked', run: { step: 'goal' }, blocks: [] };
const show = (limit) => { S.fac.items = [{ id: 'T-1', limit }]; return all(centrePane(LEAD, { color: '' }), (n) => n.props.id === 'limit-why').map(text).join() || '-'; };
console.log([show('Resting until 14:00: <b>x</b>.'), show(undefined)].join('\n'));
`
	if got, want := node(t, js), "Resting until 14:00: <b>x</b>.\n-"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

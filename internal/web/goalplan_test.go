package web

import "testing"

// A goal's plan card has the two numbers the owner can change, and its Yes
// takes what they show. A card of another kind has no such fields.
func TestThePlanCardsNumbersGoWithItsYes(t *testing.T) {
	src := pageScript(t)
	js := treeJS + paneJS(t, src) + fn(t, src, "planDraft") + fn(t, src, "planNumbers") + fn(t, src, "planSent") + fn(t, src, "mergeAsk") + fn(t, src, "cardButtons") + `
const S = { fid: 'a', critOpen: {}, items: {}, otherText: '' };
const sent = [];
function answer(...a) { sent.push(a); } function render() {}
function numField(o) { return h('input', { id: o.id, value: o.value, min: o.min, max: o.max, onSet: o.onSet }); }
function decHead() { return 'card'; } function nameOf(x) { return x; } function linkify(x) { return x; }
const card = { id: 'D-1', kind: 'plan', question: 'Start?', evidence: ['p1 · <b>one</b>'], plan: { workers: 6, cap: 100 } };
const draw = () => decisionCard(card, { id: 'T-1', state: 'open' }, true);
const fields = () => all(draw(), (n) => n.tag === 'input').map((n) => n.props.id + '=' + n.props.value);
const yes = () => all(draw(), (n) => n.props['data-answer'] === 'yes')[0].props.onclick();
const set = (id, v) => all(draw(), (n) => n.props.id === id)[0].props.onSet(v);
const out = () => console.log(JSON.stringify(sent.pop()));
console.log(fields().join(' '));
yes(); out();
set('plan-workers', '3'); set('plan-cap', '12.5');
console.log(fields().join(' '));
yes(); out();
set('plan-workers', '2.5'); set('plan-cap', '');
yes(); out();
S.fid = 'another-team';
console.log(fields().join(' '));
console.log(all(decisionCard({ id: 'D-2', kind: 'gate', question: 'Go?' }, { id: 'T-1' }, true), (n) => n.tag === 'input').length);
`
	want := `plan-workers=6 plan-cap=100
["D-1","yes","",false,{"workers":6,"cap":100},"a"]
plan-workers=3 plan-cap=12.5
["D-1","yes","",false,{"workers":3,"cap":12.5},"a"]
["D-1","yes","",false,{"workers":0,"cap":-1},"a"]
plan-workers=6 plan-cap=100
0`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

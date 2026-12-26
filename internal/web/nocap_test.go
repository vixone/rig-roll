package web

import "testing"

// A goal can run without a spending cap (T-307): 0 on a card means no limit,
// an empty field or no number never counts as 0.
func TestZeroAsAGoalsCapMeansNoLimit(t *testing.T) {
	src := pageScript(t)
	js := treeJS + paneJS(t, src) + fn(t, src, "planDraft") + fn(t, src, "planNumbers") + fn(t, src, "planSent") + fn(t, src, "goalLine") + fn(t, src, "money") + `
const S = { critOpen: {}, items: {}, otherText: '', fac: { spendLimit: 50 } };
function render() {}
function numField(o) { return h('input', { id: o.id, value: o.value, onSet: o.onSet }); }
const plan = { id: 'D-1', kind: 'plan', plan: { workers: 6, cap: 100 } }, cap = { id: 'D-2', kind: 'cap', plan: { workers: 6, cap: 200 } };
const hinted = (c) => text(planNumbers(c)).includes('0 means no limit');
const warning = (c) => all(planNumbers(c), (n) => n.props.id === 'plan-warn').map(text).join('');
console.log(hinted(plan) + ' ' + hinted(cap));
for (const v of ['0', '', ' ', 'ten', '-5', '1e999']) {
  all(planNumbers(plan), (n) => n.props.id === 'plan-cap')[0].props.onSet(v);
  console.log(JSON.stringify(v) + ' sends ' + planSent(plan).cap + ' [' + warning(plan) + ']');
}
S.fac.spendLimit = 0;
all(planNumbers(plan), (n) => n.props.id === 'plan-cap')[0].props.onSet('0');
console.log('[' + warning(plan) + ']');
console.log(goalLine({ done: 1, total: 4, spent: 4.1, cap: 0 }));
`
	want := `true true
"0" sends 0 [Today's spend limit is $50.00, and it still holds this goal with no cap: rig-roll asks you about that limit first.]
"" sends -1 []
" " sends -1 []
"ten" sends -1 []
"-5" sends -5 []
"1e999" sends -1 [Today's spend limit is $50.00, lower than this cap: rig-roll asks you about that limit first.]
[]
1 of 4 done · $4.10, no spending cap`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

package web

import (
	"testing"
)

// Alone in its team, the Lead goes by its name in the page's own words
// (T-288); any other team reads "the Lead".
func TestATeamOfOneIsCalledByItsName(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "theLead") + fn(t, src, "decHead") + `
const solo = { displayName: 'Solo' }, two = [solo, { displayName: 'Builder' }];
let S;
for (const fac of [{ members: [solo] }, { members: two }, { members: [solo], report: true }]) {
  S = { fac };
  console.log([theLead(), decHead({ kind: 'merge', to: 'lead' }, true), decHead({ kind: 'merge', passed: true }, true)].join('; '));
}
`
	want := "Solo; Decision, waiting on Solo; Decision for you, handed on by Solo\n" +
		"the Lead; Decision, waiting on the Lead; Decision for you, handed on by the Lead\n" +
		"the Lead; Decision, waiting on the Lead; Decision for you, handed on by the Lead"
	if got := node(t, js); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

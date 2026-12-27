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

// Alone in its team, the line above the owner's Pi extensions speaks of no
// member (T-288).
func TestTheExtensionsLineOfATeamOfOneSpeaksOfNoMember(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "theLead") + fn(t, src, "setTools") + fn(t, src, "skillsGroup") + fn(t, src, "rowCard") + fn(t, src, "toolsButton") + fn(t, src, "setSwitch") + fn(t, src, "ownRow") + `
const h = (tag, attrs, ...kids) => ({ tag, attrs: attrs || {}, kids: kids.flat(Infinity) });
const solo = { displayName: 'Solo' };
let S;
const I = {}, TOOLS = [], SET_HELP = '', memberLook = () => ({ color: 'red' }), icon = () => null;
const text = (n) => (typeof n === 'string' ? n : !n ? '' : n.kids.map(text).join(' '));
for (const members of [[solo], [solo, { displayName: 'Builder' }]]) {
  S = { toolView: 'names', fac: { members } };
  const out = text(setTools({ name: 'solo', displayName: 'Solo', toolsOff: [], tools: [], own: [{ id: 'x', name: 'x', from: 'x', on: false }] }));
  console.log(/An extension is [^.]*\./.exec(out)[0]);
}
`
	want := "An extension is a program that runs with your rights, and can add tools that write.\n" +
		"An extension is a program that runs with your rights, and can give a member that only reads a tool that writes."
	if got := node(t, js); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

package web

import (
	"strings"
	"testing"
)

// A member's Tools and skills page has a row for each of the owner's Pi
// extensions: its switch, its tools with their own, and what is wrong. Its
// tools are not listed a second time.
func TestThePageShowsTheOwnersExtensions(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "theLead") + fn(t, src, "setTools") + fn(t, src, "skillsGroup") + fn(t, src, "rowCard") + fn(t, src, "toolsButton") + fn(t, src, "setSwitch") + fn(t, src, "ownRow") + `
const S = { toolView: 'names', openTools: { 'own:/x/kit': true } };
const TOOLS = [], SET_HELP = '';
let sent;
const memberLook = () => ({ color: 'red' }), patchMember = (name, patch) => { sent = JSON.stringify(patch); }, render = () => {};
const tool = (name, source) => ({ name: name, source: source, active: true, description: 'Says ' + name + '.' });
const out = setTools({ name: 'reviewer', displayName: 'Reviewer', toolsOff: [], tools: [tool('read', 'builtin'), tool('greet', 'extension'), tool('log_add', 'rigroll')], own: [
  { id: '/x/kit', name: 'kit', from: 'your Pi\'s extensions folder', on: true, tools: ['greet'] },
  { id: 'npm:tail', name: 'tail', from: 'npm:tail 1.0 · from your Pi', on: false, fault: 'It did not load.', tools: null },
  { id: '/x/new', name: 'new', from: '/x/new', on: true, tools: null }] });
const words = (n) => (typeof n === 'string' ? n : !n ? '' : n.kids.map(words).join(' ')); // text() with spaces
const rows = all(out, (n) => n.props['data-own']);
for (const r of rows) console.log(r.props['data-own'], all(r, (n) => n.props.role === 'switch').map((s) => s.props['aria-label'] + '=' + s.props['aria-checked']).join(','), '|', words(r).replace(/\s+/g, ' '));
console.log('greet shown', all(out, (n) => n.props['aria-label'] === 'greet').length);
console.log(words(out).includes('An extension is a program that runs with your rights'), words(out).includes('From Pi extensions'), /Team\s+log_add/.test(words(out)));
all(rows[1], (n) => n.props.id === 'sw-own:npm:tail')[0].props.onclick();
console.log(sent);`
	got := node(t, js)
	for _, want := range []string{
		"/x/kit kit=true,greet=true | kit Tools: 1 of 1 on your Pi's extensions folder greet",
		"npm:tail tail=false | tail npm:tail 1.0 · from your Pi It did not load.",
		"/x/new new=true | new /x/new Its tools show after Reviewer's next start.",
		"greet shown 1\ntrue false true",
		`{"extensions":["/x/kit","/x/new","npm:tail"]}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}

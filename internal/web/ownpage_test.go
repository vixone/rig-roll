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
	js := fn(t, src, "theLead") + fn(t, src, "setTools") + fn(t, src, "skillsGroup") + fn(t, src, "rowCard") + fn(t, src, "toolsButton") + fn(t, src, "setSwitch") + fn(t, src, "ownRow") + `
const h = (tag, attrs, ...kids) => ({ tag, attrs: attrs || {}, kids: kids.flat(Infinity) });
const S = { toolView: 'names', openTools: { 'own:/x/kit': true } };
const I = {}, TOOLS = [], SET_HELP = '';
let sent;
const memberLook = () => ({ color: 'red' }), icon = () => null, patchMember = (name, patch) => { sent = JSON.stringify(patch); }, render = () => {};
const tool = (name, source) => ({ name: name, source: source, active: true, description: 'Says ' + name + '.' });
const out = setTools({ name: 'reviewer', displayName: 'Reviewer', toolsOff: [], tools: [tool('read', 'builtin'), tool('greet', 'extension'), tool('log_add', 'rigroll')], own: [
  { id: '/x/kit', name: 'kit', from: 'your Pi\'s extensions folder', on: true, tools: ['greet'] },
  { id: 'npm:tail', name: 'tail', from: 'npm:tail 1.0 · from your Pi', on: false, fault: 'It did not load.', tools: null },
  { id: '/x/new', name: 'new', from: '/x/new', on: true, tools: null }] });
const all = (n, ok) => (!n || !n.attrs ? [] : (ok(n) ? [n] : []).concat(n.kids.flatMap((k) => all(k, ok))));
const text = (n) => (typeof n === 'string' ? n : !n ? '' : n.kids.map(text).join(' '));
const rows = all(out, (n) => n.attrs['data-own']);
for (const r of rows) console.log(r.attrs['data-own'], all(r, (n) => n.attrs.role === 'switch').map((s) => s.attrs['aria-label'] + '=' + s.attrs['aria-checked']).join(','), '|', text(r).replace(/\s+/g, ' '));
console.log('greet shown', all(out, (n) => n.attrs['aria-label'] === 'greet').length);
console.log(text(out).includes('An extension is a program that runs with your rights'), text(out).includes('From Pi extensions'), /Team\s+log_add/.test(text(out)));
all(rows[1], (n) => n.attrs.id === 'sw-own:npm:tail')[0].attrs.onclick();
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

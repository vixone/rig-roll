package web

import (
	"strings"
	"testing"
)

// Before Launch every member on the New factory card opens to its whole
// prompt, its tools and extras and its stages (T-233).

func TestTheCardOpensEveryMember(t *testing.T) {
	src := pageScript(t)
	words := "const SEAT_EXTRAS = " + strings.SplitN(strings.SplitN(src, "\nconst SEAT_EXTRAS = ", 2)[1], "\n", 2)[0] + "\n"
	js := words + fn(t, src, "proposalCard") + fn(t, src, "seatDetail") + fn(t, src, "copiesText") + fn(t, src, "titleCase") + `
const h = (tag, attrs, ...kids) => ({ tag, attrs: attrs || {}, kids: kids.flat().filter((k) => k !== null && k !== undefined && k !== false) });
const icon = () => ({ tag: 'svg', attrs: {}, kids: [] }), I = {}, look = () => ({}), seatPreview = () => null, nfTemplates = () => [], bdConfirm = () => {};
const S = { bd: { chat: { id: 'c' }, name: 'n' }, nf: { folder: '/x', provider: '' } };
const all = (n, f, out = []) => { if (n && typeof n === 'object') { if (f(n)) out.push(n); n.kids.forEach((k) => all(k, f, out)); } return out; };
const text = (n) => typeof n === 'object' ? n.kids.map(text).join('\n') : String(n);
const card = () => proposalCard({ custom: true, name: 'n', members: [
  { name: 'lead', job: 'leads', lowest: 1, highest: 1, prompt: '## Role\n\n<b>You lead.</b>', tools: ['read', 'grep'], extras: ['writing', 'shell'] },
  { name: 'writer', job: 'writes', lowest: 1, highest: 1, prompt: '## Role\n\nYou write.', steps: [{ name: 'draft', prompt: 'Draft it.', ask: 'Good?' }, { name: 'check', prompt: 'Check it.', back: 'draft' }] },
], stages: [{ name: 'draft' }, { name: 'check', back: 'draft' }] });
const open = () => all(card(), (n) => n.tag === 'details');
console.log(open().length, open().map((d) => d.attrs.open).join());
for (const d of open()) console.log(text(d));
const d = open()[1];
d.attrs.ontoggle({ target: { open: true } }); console.log(open().map((x) => x.attrs.open).join());
console.log(all(card(), (n) => n.tag === 'span' && text(n).startsWith('Order: ')).map(text).join());
console.log(all(proposalCard({ members: [{ name: 'lead', job: 'leads', lowest: 1, highest: 1 }], template: 'x' }), (n) => n.tag === 'details').length);
`
	got := node(t, js)
	for _, want := range []string{
		"2 false,false\n",
		"<b>You lead.</b>",
		"Tools: read, grep. It cannot edit or write files.",
		"Extras: the guide for writing tasks, a shell for commands",
		"Tools: all of Pi's, so it can edit and write files and run commands.",
		"Extras: none",
		"Stage: draft\nDraft it.",
		"Then asks you: Good?",
		"Can send work back to draft.",
		"false,true\n",
		"Order: draft → check (can send back to draft)\n0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the card lacks %q:\n%s", want, got)
		}
	}
}

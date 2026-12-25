package web

import (
	"strings"
	"testing"
)

// The New factory window shows each member's model and, with several
// providers, a choice of one; what it shows is what Launch asks for.
func TestThePageShowsTheModelsBeforeLaunch(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "titleCase") + fn(t, src, "nfProvider") + fn(t, src, "seatPreview") + `
const S = { nf: { provider: '', seats: null, seatsKey: '' } };
let ask = null; function soon(k, f) { ask = f; }
function render() {}
const asked = [];
async function api(m, p, body) { asked.push(p + ' ' + JSON.stringify(body)); return { provider: 'anthropic', makers: [{ key: 'anthropic', name: 'Anthropic' }, { key: 'chatgpt', name: 'ChatGPT' }], seats: [{ name: 'lead', words: 'Latest Opus (now 5.6)', model: 'anthropic/claude-opus-5-6' }] }; }
(async () => {
  const before = seatPreview({ template: 'starter' });
  await ask(); ask = null;
  const out = String(seatPreview({ template: 'starter' }));
  console.log([before === null, ask === null, nfProvider(), /Latest Opus \(now 5.6\)/.test(out), /Anthropic/.test(out) && /ChatGPT/.test(out), asked[0]].join('|'));
})();
`
	want := `true|true|anthropic|true|true|/api/factories/preview {"template":"starter"}`
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, want := range []string{"provider: nfProvider()", "seatPreview({ chat: bd.chat.id", "m.latest || shortModel(m.model)", "!(b.line && m.line)"} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

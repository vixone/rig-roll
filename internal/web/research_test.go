package web

import (
	"strings"
	"testing"
)

// Before Launch a research team's window says that web search is missing and
// offers the install; once it is there the box is gone.
func TestThePageOffersWebSearchBeforeAResearchTeam(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "titleCase") + fn(t, src, "nfPath") + fn(t, src, "seatPreview") + fn(t, src, "nfWebBox") + `
const S = { nf: { provider: '', seats: null, seatsKey: '' } };
let ask = null; function soon(k, f) { ask = f; }
function render() {}
function nfInstallWeb() {}
let web = { title: 'Web search', ready: false, state: 'none', text: 'Free search.', from: 'pi-web-access 1 · not installed' };
async function api() { return { makers: [], seats: [], web }; }
(async () => {
  const look = async () => { S.nf.seatsKey = ''; seatPreview({ template: 'research' }); await ask(); return String(seatPreview({ template: 'research' })); };
  const missing = await look();
  web = { title: 'Web search', ready: true, state: 'installed', text: '', from: '' };
  const there = await look();
  console.log([/web search is not installed/.test(missing), /Install web search/.test(missing), /id="nf-web"/.test(there)].join('|'));
})();
`
	if got, want := node(t, js), "true|true|false"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	for _, want := range []string{
		"disabled: !!(nf.seats && nf.seats.web && !nf.seats.web.ready)",
		"disabled: bd.busy || !!(S.nf.seats && S.nf.seats.web && !S.nf.seats.web.ready)",
		"'/offered/web/install'",
		"'Schedule: ' + p.schedule.words",
		"zone: Intl.DateTimeFormat().resolvedOptions().timeZone",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

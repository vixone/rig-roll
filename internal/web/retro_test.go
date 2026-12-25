package web

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// "Retro now" asks for one retro; a second click while it is with the Lead
// is refused in plain words. The Lead's tool does the same, and the setting
// goes through the config route and the Lead's team_settings.
func TestRetroNowByRouteAndTool(t *testing.T) {
	e := startLead(t)
	pitest.Use(t, pitest.Rule{Match: "Look back at how the team worked", Reply: "Hm.", DelayMs: 60000})
	path := "/api/f/" + e.id
	if resp, b := e.do("POST", path+"/retro", e.origin(), nil, nil); resp.StatusCode != 200 || !strings.Contains(string(b), "Retro 1 waits for the Lead") {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("POST", path+"/retro", e.origin(), nil, nil); resp.StatusCode != 409 || !strings.Contains(string(b), "with the Lead already") {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	e.refused("team_settings", map[string]any{"action": "retro", "reason": "the owner asked"}, "with the Lead already")
	if resp, b := e.do("PATCH", path+"/config", e.origin(), map[string]any{"retroEvery": -1}, nil); resp.StatusCode != 400 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	e.lead("team_settings", map[string]any{"action": "set", "retroEvery": 5, "reason": "the owner asked"})
	e.activity("retro after 5 merged tasks")
	if n := e.f().Summary().RetroEvery; n != 5 {
		t.Fatalf("every %d", n)
	}
}

// The row on the Flow page says when a retro comes, and its button waits
// while one is with the Lead.
func TestTheRetroRowOnTheFlowPage(t *testing.T) {
	js := tagJS + fn(t, pageScript(t), "retroRow") + `
function retroNow() {}
const S = { fac: { retroEvery: 20, leadQueue: [{ kind: 'route' }] } };
console.log(retroRow());
S.fac.retroEvery = 0; console.log(retroRow());
S.fac.leadQueue.push({ kind: 'retro' }); console.log(retroRow());
S.fac.leadQueue[1].running = true; console.log(retroRow());
`
	got := strings.Split(node(t, js), "\n")
	for i, want := range []string{"after every 20 merged tasks", "By itself it is off", "A retro waits for the Lead", "is holding a retro now"} {
		if !strings.Contains(got[i], want) || strings.Contains(got[i], "disabled") != (i > 1) {
			t.Errorf("row %d lacks %q: %s", i, want, got[i])
		}
	}
}

// A proposal's card offers Yes and No with a reason, and no Other; the
// reason goes with the No and belongs to that card only.
func TestAProposalsCard(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "decHead") + fn(t, src, "noReason") + `
const S = { noText: { id: 'D-1', text: 'too dear' } };
console.log([decHead({ kind: 'retro' }, true, (x) => x), noReason('D-1'), noReason('D-2') === ''].join('|'));
`
	if got := node(t, js); got != "Retro proposal, for you to decide|too dear|true" {
		t.Fatalf("got %s", got)
	}
	for _, want := range []string{
		"answer(dec.id, 'no', dec.kind === 'retro' ? noReason(dec.id) : '')", "const plain = dec.kind === 'look' || dec.kind === 'schedule' || dec.kind === 'retro';", "plain ? null : h('button', { class: 'gbtn', 'data-answer': 'other'",
		"!plain && S.otherOpen ?", "id: 'no-reason'", "cfgStep({ id: 'cfg-retro'", "patch: (n) => ({ retroEvery: n })",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

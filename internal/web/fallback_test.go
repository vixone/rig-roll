package web

import (
	"strings"
	"testing"
)

// The Lead sets the Fable fallback with team_settings model_fallback, the
// owner reads it in the activity, and the hub keeps the extension's
// readings it is posted.
func TestTheLeadSetsTheModelFallback(t *testing.T) {
	e := startLead(t)
	e.lead("team_settings", map[string]any{"action": "model_fallback", "reason": "Fable nears its limit",
		"modelFallback": map[string]any{"model": "anthropic/claude-fable-5-2", "fallback": "anthropic/claude-opus-5-5", "percent": 95, "on": true}})
	e.activity("The Lead changed the model fallback (fallback for anthropic/claude-fable-5-2 to anthropic/claude-opus-5-5 at 95%, on): Fable nears its limit.")
	fb := e.f().Fallbacks()
	if len(fb) != 1 || fb[0].Fallback != "anthropic/claude-opus-5-5" || fb[0].Percent != 95 || !fb[0].On {
		t.Fatalf("rules %+v", fb)
	}
	if c, b := e.call("lead", "team_settings", map[string]any{"action": "model_fallback", "reason": "try",
		"modelFallback": map[string]any{"model": "openai/gpt-5", "fallback": "anthropic/claude-opus-5-5"}}); c == 200 || !strings.Contains(b, "only for Anthropic") {
		t.Fatalf("gpt rule: %d %s", c, b)
	}
	// The extension posts the headers; only Fable's own scope is kept.
	scopes := `{"claimed":{"usage_scope":"264d05e766ec","utilization":0.58,"resets_at":1798286400,"at_limit":false},"others":{}}`
	if c, b := e.call("builder", "limit_seen", map[string]any{"provider": "anthropic", "model": "claude-fable-5-2", "status": 200,
		"headers": map[string]string{"anthropic-ratelimit-unified-usage-scopes": scopes, "anthropic-ratelimit-unified-5h-utilization": "0.26"}}); c != 200 {
		t.Fatalf("limit_seen: %d %s", c, b)
	}
	if fb := e.f().Fallbacks(); fb[0].Used != 58 {
		t.Fatalf("reading %+v", fb[0])
	}
}

// Settings > Members shows one row per rule, with the fallback in the
// page's own picker, the percent, the switch and the last reading; no
// rule, no row.
func TestTheTeamModelsPageShowsTheFallbackRow(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "shortModel") + fn(t, src, "scaleTime") + fn(t, src, "stepEnds") + fn(t, src, "numField") + fn(t, src, "setHead") + fn(t, src, "setRow") + fn(t, src, "setSwitch") + fn(t, src, "setPicker") + fn(t, src, "fallbackUse") + fn(t, src, "fallbackRows") + `
function patchConfig() {} function render() {} function soon() {} function icon() { return ''; } function pickKey() {}
const SET_HELP = '', I = {};
const S = { pick: 'fb-to-0', fac: { fallbacks: [] }, models: [{ provider: 'anthropic', id: 'claude-fable-5-2' }, { provider: 'anthropic', id: 'claude-opus-5-5' }, { provider: 'openai', id: 'gpt-5' }] };
console.log(String(fallbackRows()));
S.fac.fallbacks = [{ model: 'anthropic/claude-fable-5-2', fallback: 'anthropic/claude-opus-5-5', percent: 95, on: true, fromSpec: true, used: 58.4, resetAt: '' }];
console.log(fallbackRows());
`
	got := node(t, js)
	first, rest, _ := strings.Cut(got, "\n")
	if first != "null" {
		t.Fatalf("a row with no rule: %s", first)
	}
	for _, want := range []string{"Near a usage limit", "claude-fable-5-2", `aria-label="Fallback for claude-fable-5-2: claude-opus-5-5"`, `role="option" tabindex="-1" aria-selected="true"`, `role="option" tabindex="-1" aria-selected="false"`,
		`id="fb-pct-0"`, `value="95"`, `id="fb-on-0" role="switch" aria-checked="true"`, "Now at 58% of its own limit.", "From the team's definition."} {
		if !strings.Contains(rest, want) {
			t.Errorf("the row lacks %q:\n%s", want, rest)
		}
	}
	if strings.Contains(rest, "<select") {
		t.Error("the fallback is a native select")
	}
	if strings.Contains(rest, "gpt-5") {
		t.Error("an OpenAI model is offered as a fallback")
	}
	if !strings.Contains(src, "mem.runsOn ? h('div', { class: 'runs-on'") || !strings.Contains(src, "fallbackRows());") {
		t.Fatal("the tab line or the Members block is not on the page")
	}
}

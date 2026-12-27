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
	fb := e.f().Summary().Fallbacks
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
	if fb := e.f().Summary().Fallbacks; fb[0].Used != 58 {
		t.Fatalf("reading %+v", fb[0])
	}
}

// Settings > Members, under Limits, has a line for each rule: what is used,
// and a window with the switch, the page's own picker and the percent. No
// rule, no line.
func TestLimitsShowTheModelFallback(t *testing.T) {
	wantSaid(t, settingsMembersJS+`
const rule = (more) => ({ fallbacks: [Object.assign({ model: 'anthropic/claude-fable-5-2', fallback: 'anthropic/claude-opus-5-5', percent: 95, on: true, fromSpec: true, used: 58.4, resetAt: '' }, more)] });
const models = [{ provider: 'anthropic', id: 'claude-fable-5-2' }, { provider: 'anthropic', id: 'claude-opus-5-5' }, { provider: 'openai', id: 'gpt-5' }];
page({ models }); say(!!$('set-fb-0'));
page({ models }, rule()); say(used(3), '#', $('set-fb-0').textContent);
page({ models }, rule({ used: 96 })); say(used(3));
page({ models }, rule({ used: -1, on: false })); say(used(3), '#', $('set-fb-0').textContent); open('set-fb-0'); say(!!$('fb-to-0'), !!$('fb-pct-0'));
calls.length = 0; click($('fb-on-0')); say(sent());
page({ models }, rule()); open('set-fb-0'); say(q('.mwin').textContent.includes("From the team's definition."), $('fb-on-0').getAttribute('aria-checked'), $('fb-pct-0').value);
calls.length = 0; click($('fb-pct-0').parentNode.querySelectorAll('button').pop()); await due(); say(sent());
open('fb-to-0'); say('in sight', q('.mwin .set-pick-list').scrolled); say(q('.mwin').querySelectorAll('[role="option"]').map((x) => x.textContent + ' ' + x.getAttribute('aria-selected')).join(), !!q('select'));
calls.length = 0; click(q('.mwin').querySelectorAll('[role="option"]')[0]); say(sent());
`, `false
58%of its own limit # Moves to claude-opus-5-5 at 95%
96%of its own limit, near it
not known yet # Stays on it
false false
PATCH /api/f/team/config {"modelFallback":{"model":"anthropic/claude-fable-5-2","on":true}}
true true 95
PATCH /api/f/team/config {"modelFallback":{"model":"anthropic/claude-fable-5-2","percent":96}}
in sight 1
claude-fable-5-2 false,claude-opus-5-5 true false
PATCH /api/f/team/config {"modelFallback":{"model":"anthropic/claude-fable-5-2","fallback":"anthropic/claude-fable-5-2"}}`)
}

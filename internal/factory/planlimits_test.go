package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/plan"
)

// planTeam is a team that writes to a plan store, signed in to nothing:
// only what its members' answers tell is shown.
func planTeam(t *testing.T) (*Factory, *plan.Store) {
	t.Helper()
	dir := t.TempDir()
	s := plan.Open(filepath.Join(dir, "plan.json"), dir, nil)
	s.Now = func() time.Time { return time.Unix(1797879939, 0) }
	t.Setenv("ANTHROPIC_OAUTH_TOKEN", "t")
	t.Setenv("OPENAI_API_KEY", "")
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	f.mu.Lock() // the loops that open started read it
	f.opt.Plan = s
	f.mu.Unlock()
	return f, s
}

// planFigures is one provider's limits, one word each: label=percent@reset.
func planFigures(s *plan.Store, id string) string {
	var out []string
	for _, p := range s.View().Providers {
		for _, l := range p.Limits {
			if p.ID != id {
				continue
			}
			v := "?"
			if l.Percent != nil {
				v = fmt.Sprintf("%g@%s", *l.Percent, l.ResetAt)
			}
			out = append(out, l.Label+"="+v)
		}
	}
	return strings.Join(out, " ")
}

func TestAMembersAnswerGivesAllThreeAnthropicLimits(t *testing.T) {
	f, s := planTeam(t)
	h5, d7 := time.Unix(1797892800, 0).UTC().Format(time.RFC3339), time.Unix(1798286400, 0).UTC().Format(time.RFC3339)
	want := fmt.Sprintf("5-hour=26@%s Weekly=56@%s Fable=58@%s", h5, d7, d7)
	if _, err := f.LimitSeen("analyst", limitSample(t, "fable-200.json")); err != nil {
		t.Fatal(err)
	}
	if got := planFigures(s, plan.Anthropic); got != want {
		t.Fatalf("after Fable: %s", got)
	}
	// An Opus answer tells Fable's limit too, under the scope learned.
	h := limitSample(t, "opus-200.json")
	h.Headers["anthropic-ratelimit-unified-usage-scopes"] = `{"others":{"264d05e766ec":{"utilization":0.61,"resets_at":1798286400},"ffff":{"utilization":0.9,"resets_at":1798286400}}}`
	h.Headers["anthropic-ratelimit-unified-5h-status"] = "rejected"
	f.LimitSeen("analyst", h)
	want = fmt.Sprintf("5-hour=100@%s Weekly=56@%s Fable=61@%s", h5, d7, d7)
	if got := planFigures(s, plan.Anthropic); got != want {
		t.Fatalf("after Opus: %s", got)
	}
}

func TestWithoutTheScopesHeaderTheModelsWindowIsItsLimit(t *testing.T) {
	f, s := planTeam(t)
	h := limitSample(t, "fable-200.json")
	delete(h.Headers, "anthropic-ratelimit-unified-usage-scopes")
	f.LimitSeen("analyst", h)
	if got := planFigures(s, plan.Anthropic); !strings.Contains(got, "Fable=58@") {
		t.Fatal(got)
	}
}

func TestAMembersAnswerGivesChatGPTsLimits(t *testing.T) {
	f, s := planTeam(t)
	t.Setenv("ANTHROPIC_OAUTH_TOKEN", "")
	// The store reads the sign-in itself; without one, nothing is shown.
	in := LimitHeaders{Provider: plan.Codex, Model: "gpt-6", Status: 200, Headers: map[string]string{
		"x-codex-primary-used-percent": "12", "x-codex-primary-window-minutes": "300", "x-codex-primary-reset-at": "1797892800",
		"X-Codex-Secondary-Used-Percent": "44.5", "x-codex-secondary-window-minutes": "10080", "x-codex-secondary-reset-at": "1798286400",
		"x-codex-bengal-primary-used-percent": "3", "x-codex-bengal-primary-window-minutes": "10080", "x-codex-bengal-limit-name": "Spark",
		"x-codex-gone-primary-used-percent": "0", "x-codex-gone-primary-window-minutes": "0",
	}}
	f.LimitSeen("analyst", in)
	writeAuth(t, s, `{"openai-codex":{"type":"oauth","access":"t","expires":99999999999999}}`)
	got := planFigures(s, plan.Codex)
	for _, w := range []string{"5-hour=12@", "Weekly=44.5@", "Weekly · Spark=3@"} {
		if !strings.Contains(got, w) {
			t.Errorf("%q misses %q", got, w)
		}
	}
	if strings.Count(got, "=") != 3 {
		t.Errorf("limits: %q", got)
	}
}

func TestTheExtensionSendsOnlyTheLimitsNumbers(t *testing.T) {
	got := extRun(t, "", `
const on = {}, sent = [];
pi.on = (n, h) => { (on[n] ||= []).push(h); };
globalThis.fetch = async (url, o) => { sent.push(JSON.parse(o.body)); return { ok: true, status: 200, json: async () => ({ text: "Kept." }), text: async () => "{}" }; };
mod.default(pi);
const res = (provider, headers) => on.after_provider_response.forEach((h) => h({ status: 200, headers }, { model: { provider, id: "m" } }));
res("openai-codex", { "x-codex-primary-used-percent": "12", "x-codex-bengal-limit-name": "Spark", "x-codex-turn-state": "secret", authorization: "secret" });
res("google", { "x-codex-primary-used-percent": "12" });
let waited = 0;
const event = (provider, data) => on.provider_stream_event.forEach((h) => { if (h({ provider, model: "gpt", data }) !== undefined) waited++; });
event("openai-codex", { type: "response.output_text.delta", delta: "secret" });
event("openai", { type: "codex.rate_limits", rate_limits: { primary: { used_percent: 1 } } });
event("openai-codex", { type: "codex.rate_limits", plan_type: "secret", rate_limits: { primary: { used_percent: 7, window_minutes: 300, reset_at: 1797892800 }, secondary: null } });
event("openai-codex", { type: "codex.rate_limits", metered_limit_name: "codex_spark", limit_name: "Spark", rate_limits: { secondary: { used_percent: 9, window_minutes: 10080, reset_after_seconds: 60 } } });
console.log(JSON.stringify({ sent, waited }));`)
	if strings.Contains(got, "secret") || !strings.Contains(got, `"waited":0`) {
		t.Fatal(got)
	}
	for _, w := range []string{
		`"x-codex-primary-used-percent":"12","x-codex-bengal-limit-name":"Spark"`,
		`"x-codex-primary-used-percent":"7","x-codex-primary-window-minutes":"300","x-codex-primary-reset-at":"1797892800"`,
		`"x-codex-codex-spark-limit-name":"Spark","x-codex-codex-spark-secondary-used-percent":"9","x-codex-codex-spark-secondary-window-minutes":"10080","x-codex-codex-spark-secondary-reset-at":"`,
	} {
		if !strings.Contains(got, w) {
			t.Errorf("%s\nmisses %s", got, w)
		}
	}
	if strings.Count(got, `"provider"`) != 3 {
		t.Errorf("sent: %s", got)
	}
}

func writeAuth(t *testing.T, s *plan.Store, auth string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.AuthDir(), "auth.json"), []byte(auth), 0o600); err != nil {
		t.Fatal(err)
	}
}

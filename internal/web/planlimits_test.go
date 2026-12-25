package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/plan"
)

// The plan limits (T-229): one record for the hub, shown the same in every
// team, asked for by the page's POST and by team_read.
func TestPlanLimitsAreOneForAllTeams(t *testing.T) {
	for _, k := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY"} {
		t.Setenv(k, "")
	}
	e := start(t)
	one := &leadEnv{env: e, id: e.create("One")}
	two := &leadEnv{env: e, id: e.create("Two")}

	// A member of one team answers: both teams' Leads see the figures.
	auth := `{"anthropic":{"type":"oauth","access":"sk-secret-a","expires":99999999999999},"openai-codex":{"type":"oauth","access":"sk-secret-c","expires":99999999999999,"accountId":"acc-secret"}}`
	if err := os.WriteFile(filepath.Join(e.hub.AgentDir(), "auth.json"), []byte(auth), 0o600); err != nil {
		t.Fatal(err)
	}
	// The provider answers only when the test lets it: nobody waits for it.
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-gate
		w.Write([]byte(`{"rate_limit":{"primary_window":{"used_percent":83,"limit_window_seconds":604800}}}`))
	}))
	defer srv.Close()
	p := e.hub.Plan()
	p.AnthropicURL, p.CodexURL = srv.URL, srv.URL
	reset := time.Now().Add(time.Hour).Unix()
	one.call("analyst", "limit_seen", map[string]any{"provider": "anthropic", "model": "claude-opus-5-5", "status": 200, "headers": map[string]string{
		"anthropic-ratelimit-unified-5h-utilization": "0.26", "anthropic-ratelimit-unified-5h-reset": strconvI(reset),
		"anthropic-ratelimit-unified-7d-utilization": "0.56", "anthropic-ratelimit-unified-representative-claim": "secret-header"}})
	got := two.lead("team_read", map[string]any{"what": "money"})
	for _, w := range []string{`"spentToday"`, `"label":"5-hour"`, `"percent":26`, `"percent":56`, `"kind":"plan"`} {
		if !strings.Contains(got, w) {
			t.Errorf("team_read money misses %s:\n%s", w, got)
		}
	}
	close(gate)

	// The page's POST asks and answers with what came.
	var view plan.View
	waitPlan := time.Now().Add(20 * time.Second)
	for {
		resp, b := e.do("POST", "/api/limits", e.origin(), map[string]any{}, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("POST /api/limits: %d %s", resp.StatusCode, b)
		}
		json.Unmarshal(b, &view)
		if strings.Contains(string(b), `"percent":83`) || time.Now().After(waitPlan) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if view.WarnAt != 80 || len(view.Providers) != 2 || view.Providers[1].Limits[0].Percent == nil || *view.Providers[1].Limits[0].Percent != 83 {
		t.Errorf("view %+v", view)
	}

	// The same is in the overview both pages read, with no token or header.
	_, hubPage := e.do("GET", "/api/hub", "", nil, nil)
	file, _ := os.ReadFile(filepath.Join(filepath.Dir(e.hub.AgentDir()), "plan.json"))
	for _, w := range []string{`"plan":{"providers":[`, `"percent":26`, `"percent":83`} {
		if !strings.Contains(string(hubPage), w) {
			t.Errorf("overview misses %s: %s", w, hubPage)
		}
	}
	for _, secret := range []string{"sk-secret", "acc-secret", "secret-header"} {
		if strings.Contains(got+string(hubPage)+string(file), secret) {
			t.Errorf("%s got out", secret)
		}
	}

	if resp, _ := e.do("POST", "/api/limits", "http://evil.example", map[string]any{}, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("another origin: %d", resp.StatusCode)
	}
}

func strconvI(n int64) string { b, _ := json.Marshal(n); return string(b) }

package plan

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const token = "sk-secret-token"

var t0 = time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)

// open is a store on its own folders, with auth as its auth.json and a
// clock the test moves.
func open(t *testing.T, auth string) (*Store, *time.Time) {
	t.Helper()
	for _, k := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "ANTHROPIC_OAUTH_TOKEN"} {
		t.Setenv(k, "")
	}
	dir := t.TempDir()
	if auth != "" {
		os.WriteFile(filepath.Join(dir, "auth.json"), []byte(auth), 0o600)
	}
	s := Open(filepath.Join(dir, "plan.json"), dir, nil)
	now := t0
	s.Now = func() time.Time { return now }
	// Nothing in a test reaches the real addresses.
	s.AnthropicURL, s.CodexURL = "http://127.0.0.1:1/a", "http://127.0.0.1:1/c"
	return s, &now
}

func oauth(expires time.Time) string {
	e := fmt.Sprintf(`{"type":"oauth","access":%q,"refresh":"r-secret","expires":%d,"accountId":"acc-1"}`, token, expires.UnixMilli())
	return `{"anthropic":` + e + `,"openai-codex":` + e + `}`
}

func provider(t *testing.T, s *Store, id string) Provider {
	t.Helper()
	for _, p := range s.View().Providers {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no provider %s", id)
	return Provider{}
}

// figures is one line per limit: label, percent or "?".
func figures(p Provider) string {
	var out []string
	for _, l := range p.Limits {
		v := "?"
		if l.Percent != nil {
			v = fmt.Sprintf("%g", *l.Percent)
		}
		out = append(out, l.Label+" "+v)
	}
	return strings.Join(out, ", ")
}

func TestNothingKnownIsNotZero(t *testing.T) {
	s, _ := open(t, oauth(t0.Add(time.Hour)))
	for id, want := range map[string]string{"anthropic": "5-hour ?, Weekly ?, Fable ?", "openai-codex": "Weekly ?"} {
		p := provider(t, s, id)
		if p.Kind != "plan" || figures(p) != want || p.Seen != "" {
			t.Errorf("%s: %s %q %q", id, p.Kind, figures(p), p.Seen)
		}
	}
	if s.View().WarnAt != 80 {
		t.Error("warns at", s.View().WarnAt)
	}
}

func TestKeysAreNoPlan(t *testing.T) {
	s, _ := open(t, `{"anthropic":{"type":"api_key","key":"k"}}`)
	t.Setenv("OPENAI_API_KEY", "k2")
	s.AnthropicURL = serve(t, 200, `{}`, nil)
	s.Refresh(context.Background())
	for _, id := range []string{"anthropic", "openai-codex"} {
		if p := provider(t, s, id); p.Kind != "key" || len(p.Limits) != 0 || p.Note != "" {
			t.Errorf("%s: %+v", id, p)
		}
	}
	s, _ = open(t, "")
	if p := provider(t, s, "anthropic"); p.Kind != "none" {
		t.Errorf("signed out: %+v", p)
	}
	t.Setenv("ANTHROPIC_OAUTH_TOKEN", "x")
	if p := provider(t, s, "anthropic"); p.Kind != "plan" {
		t.Errorf("token in the environment: %+v", p)
	}
}

func TestTheOtherChatGPTSignInIsNotAsked(t *testing.T) {
	s, _ := open(t, `{"openai":{"type":"oauth","access":"a","expires":99999999999999}}`)
	s.CodexURL = serve(t, 200, `{}`, func(*http.Request) { t.Error("asked") })
	s.Refresh(context.Background())
	p := provider(t, s, "openai-codex")
	if p.Kind != "plan" || figures(p) != "Weekly ?" || p.Note == "" {
		t.Errorf("%+v", p)
	}
}

func TestReadingsMergeAgeAndReset(t *testing.T) {
	s, now := open(t, oauth(t0.Add(48*time.Hour)))
	s.Seen("anthropic", []Reading{
		{Label: "5-hour", Percent: 26, ResetAt: t0.Add(time.Hour)},
		{Label: "Weekly", Percent: 56, ResetAt: t0.Add(24 * time.Hour)},
		{Scope: "abc", Percent: 10}, // a scope nobody has named yet
	})
	p := provider(t, s, "anthropic")
	if figures(p) != "5-hour 26, Weekly 56, Fable ?" || p.Seen != t0.Format(time.RFC3339) {
		t.Fatalf("%q %q", figures(p), p.Seen)
	}
	*now = t0.Add(time.Minute)
	s.Seen("anthropic", []Reading{{Label: "Fable", Scope: "abc", Percent: 58, ResetAt: t0.Add(24 * time.Hour)}})
	s.Seen("anthropic", []Reading{{Scope: "abc", Percent: 59, ResetAt: t0.Add(24 * time.Hour)}, {Scope: "zzz", Percent: 1}})
	p = provider(t, s, "anthropic")
	// The age is the oldest figure's.
	if figures(p) != "5-hour 26, Weekly 56, Fable 59" || p.Seen != t0.Format(time.RFC3339) {
		t.Fatalf("%q %q", figures(p), p.Seen)
	}
	*now = t0.Add(time.Hour)
	p = provider(t, s, "anthropic")
	if figures(p) != "5-hour ?, Weekly 56, Fable 59" || p.Limits[0].ResetAt == "" || p.Seen != t0.Format(time.RFC3339) {
		t.Fatalf("after the reset: %q %+v", figures(p), p)
	}
	// Kept over a restart.
	again := Open(s.file, s.authDir, nil)
	again.Now = s.Now
	if got := figures(provider(t, again, "anthropic")); got != "5-hour ?, Weekly 56, Fable 59" {
		t.Errorf("after a restart: %q", got)
	}
}

func TestChangesAreTold(t *testing.T) {
	s, now := open(t, oauth(t0.Add(time.Hour)))
	told := 0
	s.onChange = func() { told++ }
	r := []Reading{{Label: "Weekly", Percent: 5}}
	s.Seen("openai-codex", r)
	s.Seen("openai-codex", r)
	if told != 1 {
		t.Errorf("told %d times for one figure", told)
	}
	*now = t0.Add(2 * time.Minute)
	s.Seen("openai-codex", r)
	if told != 2 {
		t.Errorf("a newer age is told: %d", told)
	}
}

// serve answers every request with status and body, after look.
func serve(t *testing.T, status int, body string, look func(*http.Request)) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if look != nil {
			look(r)
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

const anthropicBody = `{"five_hour":{"utilization":1,"resets_at":"2030-01-02T14:00:00.5+00:00"},
"limits":[
 {"kind":"session","percent":27,"resets_at":"2030-01-02T14:00:00.123456+00:00","scope":null},
 {"kind":"weekly_all","percent":57,"resets_at":"2030-01-05T12:00:00Z"},
 {"kind":"weekly_scoped","percent":61,"resets_at":"2030-01-05T12:00:00Z","scope":{"model":{"display_name":"Fable"}}},
 {"kind":"something_new","percent":3}]}`

const codexBody = `{"plan_type":"pro","rate_limit":{
 "primary_window":{"used_percent":12,"limit_window_seconds":18000,"reset_at":1893607200},
 "secondary_window":{"used_percent":44,"limit_window_seconds":604800,"reset_after_seconds":3600}},
 "additional_rate_limits":[{"limit_name":"Spark","metered_feature":"codex_spark","rate_limit":{"primary_window":{"used_percent":3,"limit_window_seconds":604800,"reset_at":1893607200}}}]}`

func TestBothAddressesAreRead(t *testing.T) {
	s, now := open(t, oauth(t0.Add(48*time.Hour)))
	// Both addresses are asked at once, so the counts are atomic.
	var askedA, askedC atomic.Int32
	s.AnthropicURL = serve(t, 200, anthropicBody, func(r *http.Request) {
		askedA.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("anthropic-beta") != "oauth-2025-04-20" || r.Header.Get("User-Agent") != "rig-roll" {
			t.Errorf("anthropic was asked with %v", r.Header)
		}
	})
	s.CodexURL = serve(t, 200, codexBody, func(r *http.Request) {
		askedC.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("chatgpt-account-id") != "acc-1" {
			t.Errorf("chatgpt was asked with %v", r.Header)
		}
	})
	s.Refresh(context.Background())
	if got := figures(provider(t, s, "anthropic")); got != "5-hour 27, Weekly 57, Fable 61" {
		t.Errorf("anthropic: %q", got)
	}
	c := provider(t, s, "openai-codex")
	if got := figures(c); got != "5-hour 12, Weekly 44, Weekly · Spark 3" {
		t.Errorf("chatgpt: %q", got)
	}
	if c.Limits[1].ResetAt != t0.Add(time.Hour).Format(time.RFC3339) {
		t.Errorf("reset after: %q", c.Limits[1].ResetAt)
	}
	// Fresh figures are not asked for again, stale ones are.
	*now = t0.Add(4 * time.Minute)
	s.Refresh(context.Background())
	if askedA.Load() != 1 || askedC.Load() != 1 {
		t.Errorf("asked again while fresh: anthropic %d, chatgpt %d", askedA.Load(), askedC.Load())
	}
	*now = t0.Add(6 * time.Minute)
	s.Refresh(context.Background())
	if askedA.Load() != 2 || askedC.Load() != 2 {
		t.Errorf("not asked when old: anthropic %d, chatgpt %d", askedA.Load(), askedC.Load())
	}
	// Only the numbers are kept.
	b, err := os.ReadFile(s.file)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := json.Marshal(s.View())
	for _, secret := range []string{token, "r-secret", "acc-1", "something_new", "plan_type"} {
		if strings.Contains(string(b)+string(v), secret) {
			t.Errorf("%q is kept or shown", secret)
		}
	}
}

func TestMembersFiguresSaveTheCall(t *testing.T) {
	s, _ := open(t, oauth(t0.Add(time.Hour)))
	s.AnthropicURL = serve(t, 200, anthropicBody, func(*http.Request) { t.Error("asked for what the members' answers gave") })
	s.Seen("anthropic", []Reading{{Label: "5-hour", Percent: 1}, {Label: "Weekly", Percent: 2}, {Label: "Fable", Percent: 3}})
	s.Refresh(context.Background())
}

func TestAFailedRequestIsSaidAndTriedOnceInFiveMinutes(t *testing.T) {
	old := timeout
	timeout = 200 * time.Millisecond
	t.Cleanup(func() { timeout = old })
	elsewhere := serve(t, 200, anthropicBody, func(*http.Request) { t.Error("the redirect was followed") })
	for name, url := range map[string]func(look func(*http.Request)) string{
		"401":     func(look func(*http.Request)) string { return serve(t, 401, `{"error":"`+token+`"}`, look) },
		"garbage": func(look func(*http.Request)) string { return serve(t, 200, "<html>", look) },
		"empty":   func(look func(*http.Request)) string { return serve(t, 200, "{}", look) },
		"redirect": func(look func(*http.Request)) string {
			return serve(t, 302, "", func(r *http.Request) { look(r) })
		},
		"timeout": func(look func(*http.Request)) string {
			done := make(chan struct{})
			srv := serve(t, 200, anthropicBody, func(r *http.Request) { look(r); <-done })
			t.Cleanup(func() { close(done) })
			return srv
		},
	} {
		s, now := open(t, oauth(t0.Add(time.Hour)))
		var calls atomic.Int32 // no answer orders a timed-out handler before the test
		s.AnthropicURL = url(func(*http.Request) { calls.Add(1) })
		if name == "redirect" {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				http.Redirect(w, r, elsewhere, http.StatusFound)
			}))
			t.Cleanup(srv.Close)
			s.AnthropicURL = srv.URL
		}
		s.Refresh(context.Background())
		p := provider(t, s, "anthropic")
		if figures(p) != "5-hour ?, Weekly ?, Fable ?" || p.Note == "" || strings.Contains(p.Note, token) {
			t.Errorf("%s: %q %q", name, figures(p), p.Note)
		}
		*now = t0.Add(4 * time.Minute)
		s.Refresh(context.Background())
		if calls.Load() != 1 {
			t.Errorf("%s: asked %d times in 4 minutes", name, calls.Load())
		}
	}
}

func TestAnExpiredTokenIsNotUsed(t *testing.T) {
	s, now := open(t, oauth(t0.Add(-time.Minute)))
	s.AnthropicURL = serve(t, 200, anthropicBody, func(*http.Request) { t.Error("an expired token was sent") })
	auth := filepath.Join(s.authDir, "auth.json")
	before, _ := os.ReadFile(auth)
	s.Refresh(context.Background())
	p := provider(t, s, "anthropic")
	if !strings.Contains(p.Note, "expired") || figures(p) != "5-hour ?, Weekly ?, Fable ?" {
		t.Errorf("%q %q", p.Note, figures(p))
	}
	if after, _ := os.ReadFile(auth); string(after) != string(before) {
		t.Error("auth.json was written")
	}
	// Once Pi has renewed it, it is asked at once.
	os.WriteFile(auth, []byte(oauth(t0.Add(time.Hour))), 0o600)
	asked := false
	s.AnthropicURL = serve(t, 200, anthropicBody, func(*http.Request) { asked = true })
	*now = t0.Add(time.Second)
	s.Refresh(context.Background())
	if !asked || provider(t, s, "anthropic").Note != "" {
		t.Error("not asked after the sign-in was renewed")
	}
}

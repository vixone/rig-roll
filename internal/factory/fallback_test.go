package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
)

const (
	fable = "anthropic/claude-fable-5-2"
	opus  = "anthropic/claude-opus-5-5"
	// fable429 is the error a real member got when Fable's limit was hit
	// (a Pi session of Dec 13).
	fable429 = `429 {"type":"error","error":{"type":"rate_limit_error","message":"This request would exceed your account's rate limit. Please try again later."},"request_id":"req_011Chz8"}`
)

// limitSample is a real response's rate-limit headers (testdata/limits),
// taken from one Fable and one Opus 5.5 turn through Pi on Dec 21.
func limitSample(t *testing.T, name string) LimitHeaders {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "limits", name))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Model   string
		Headers map[string]string
	}
	json.Unmarshal(b, &s)
	return LimitHeaders{Provider: "anthropic", Model: s.Model, Headers: s.Headers}
}

// atUse is a sample with Fable's own limit at use (0-1), resetting at reset.
func atUse(t *testing.T, use float64, reset time.Time) LimitHeaders {
	h := limitSample(t, "fable-200.json")
	b, _ := json.Marshal(map[string]any{"claimed": map[string]any{"usage_scope": "264d05e766ec", "utilization": use, "resets_at": reset.Unix(), "at_limit": use >= 1}, "others": map[string]any{}})
	h.Headers["anthropic-ratelimit-unified-usage-scopes"] = string(b)
	return h
}

// setClock stops the limits' clock at a time for this test. The team's loops
// read the clock, so limitClock itself is never swapped.
func setClock(t *testing.T, at time.Time) time.Time {
	clockAt.Store(&at)
	t.Cleanup(func() { clockAt.Store(nil) })
	return at
}

func fallbackTeam(t *testing.T, rules ...pitest.Rule) (*Factory, string) {
	t.Helper()
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, rules...)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, DefaultModel: fable})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	on := true
	if err := f.PatchConfig(ConfigPatch{ModelFallback: &FallbackPatch{Model: fable, Fallback: ptr(opus), On: &on}}); err != nil {
		t.Fatal(err)
	}
	return f, log
}

// modelsSent are the set_model commands one member's Pi got, in order,
// with "prompt" where a prompt came between them.
func modelsSent(t *testing.T, log, member string) []string {
	t.Helper()
	b, _ := os.ReadFile(log)
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		sess, _, _ := strings.Cut(line, " ")
		if sess != "test-"+member && !strings.Contains(sess, "-"+member+"-") && !strings.HasSuffix(sess, "-"+member) {
			continue
		}
		var c map[string]any
		json.Unmarshal([]byte(line[strings.IndexByte(line, ' ')+1:]), &c)
		switch c["type"] {
		case "set_model":
			out = append(out, c["provider"].(string)+"/"+c["modelId"].(string))
		case "prompt":
			out = append(out, "prompt")
		}
	}
	return out
}

func TestTheRealHeadersGiveFablesOwnLimit(t *testing.T) {
	at := time.Unix(1797879939, 0)
	own, _ := readLimit(limitSample(t, "fable-200.json").Headers, at)
	if own == nil || own.Percent != 58 || own.Scope != "264d05e766ec" || own.ResetAt != time.Unix(1798286400, 0).UTC().Format(time.RFC3339) {
		t.Fatalf("fable reading %+v", own)
	}
	// An Opus response has no limit of its own, but still tells Fable's.
	own, others := readLimit(limitSample(t, "opus-200.json").Headers, at)
	if own != nil || others["264d05e766ec"].Percent != 58 {
		t.Fatalf("opus reading %+v %+v", own, others)
	}
	// Without the scopes header, the window of the model's own (7d_oi).
	h := limitSample(t, "fable-200.json").Headers
	delete(h, "anthropic-ratelimit-unified-usage-scopes")
	if own, _ := readLimit(h, at); own == nil || own.Percent != 58 {
		t.Fatalf("7d_oi reading %+v", own)
	}
}

func TestAMemberAtThePercentTakesItsNextTurnOnTheFallback(t *testing.T) {
	f, log := fallbackTeam(t)
	now := setClock(t, time.Now())
	reset := now.Add(2 * time.Hour)
	if _, err := f.LiveModel("analyst"); err != nil {
		t.Fatal(err)
	}
	// Below the percent: it stays.
	f.LimitSeen("analyst", atUse(t, 0.94, reset))
	if _, _, err := f.Member("analyst").ask("First job"); err != nil {
		t.Fatal(err)
	}
	if got := modelsSent(t, log, "analyst"); strings.Join(got, " ") != "prompt" {
		t.Fatalf("below the percent: %v", got)
	}
	f.LimitSeen("analyst", atUse(t, 0.95, reset))
	if _, _, err := f.Member("analyst").ask("Second job"); err != nil {
		t.Fatal(err)
	}
	if got := modelsSent(t, log, "analyst"); strings.Join(got, " ") != "prompt "+opus+" prompt" {
		t.Fatalf("at 95%%: %v", got)
	}
	want := "Analyst now runs on Opus 5.5: Fable 5.2 is at 95% of its limit, back at " + clockWords(reset, now) + "."
	if !hasEvent(f, want) {
		t.Fatalf("no line %q in %v", want, notes(f))
	}
	if in := roleInfo(t, f, "analyst"); in.RunsOn == "" || in.Model != fable {
		t.Fatalf("tab: runsOn %q model %q", in.RunsOn, in.Model)
	}
	// It stays on the fallback without a new set_model.
	f.Member("analyst").ask("Third job")
	if got := modelsSent(t, log, "analyst"); len(got) != 4 {
		t.Fatalf("third: %v", got)
	}
	// The limit resets: back on Fable at the next turn.
	setClock(t, reset.Add(time.Minute))
	f.Member("analyst").ask("Fourth job")
	if got := modelsSent(t, log, "analyst"); strings.Join(got[4:], " ") != fable+" prompt" {
		t.Fatalf("after the reset: %v", got)
	}
	if !hasEvent(f, "Analyst is back on Fable 5.2.") {
		t.Fatal("no line for the way back")
	}
	if in := roleInfo(t, f, "analyst"); in.RunsOn != "" {
		t.Fatalf("still says %q", in.RunsOn)
	}
}

func TestALowerReadingSeenOnTheFallbackBringsItBack(t *testing.T) {
	f, log := fallbackTeam(t)
	now := setClock(t, time.Now())
	f.LiveModel("analyst")
	f.LimitSeen("analyst", atUse(t, 0.97, now.Add(time.Hour)))
	f.Member("analyst").ask("One")
	// On Opus, a response says Fable's scope is lower now.
	h := limitSample(t, "opus-200.json")
	f.LimitSeen("analyst", h)
	f.Member("analyst").ask("Two")
	if got := modelsSent(t, log, "analyst"); strings.Join(got, " ") != opus+" prompt "+fable+" prompt" {
		t.Fatalf("models %v", got)
	}
}

func TestAMemberOnAnotherModelIsUntouched(t *testing.T) {
	f, log := fallbackTeam(t)
	setClock(t, time.Now())
	gpt := "openai/gpt-5"
	if err := f.PatchMember("builder", MemberPatch{Model: &gpt}); err != nil {
		t.Fatal(err)
	}
	f.LimitSeen("analyst", atUse(t, 1, time.Now().Add(time.Hour)))
	if _, _, err := f.Member("builder").ask("A job"); err != nil {
		t.Fatal(err)
	}
	if got := modelsSent(t, log, "builder"); strings.Join(got, " ") != "prompt" {
		t.Fatalf("builder %v", got)
	}
	// A rule for a model of another provider is refused.
	err := f.PatchConfig(ConfigPatch{ModelFallback: &FallbackPatch{Model: gpt, Fallback: ptr(opus)}})
	if err == nil || !strings.Contains(err.Error(), "only for Anthropic") {
		t.Fatalf("rule for gpt: %v", err)
	}
	if err := f.PatchConfig(ConfigPatch{ModelFallback: &FallbackPatch{Model: fable, Fallback: ptr(fable)}}); err == nil {
		t.Fatal("a fallback to itself was taken")
	}
	if p := 0; f.PatchConfig(ConfigPatch{ModelFallback: &FallbackPatch{Model: fable, Percent: &p}}) == nil {
		t.Fatal("percent 0 was taken")
	}
}

func TestARuleSwitchedOffKeepsTheModel(t *testing.T) {
	f, log := fallbackTeam(t)
	setClock(t, time.Now())
	off := false
	if err := f.PatchConfig(ConfigPatch{ModelFallback: &FallbackPatch{Model: fable, On: &off}}); err != nil {
		t.Fatal(err)
	}
	f.LimitSeen("analyst", atUse(t, 0.99, time.Now().Add(time.Hour)))
	f.Member("analyst").ask("A job")
	if got := modelsSent(t, log, "analyst"); strings.Join(got, " ") != "prompt" {
		t.Fatalf("off: %v", got)
	}
}

// A stage whose turn fails on Fable's limit goes on on the fallback: the
// stage ends with the fallback's answer, not as failed and not as done
// with the failure.
func TestATurnThatFailsOnTheLimitRunsAgainOnTheFallback(t *testing.T) {
	f, log := fallbackTeam(t,
		pitest.Rule{Match: `Stage "build"`, Fail: fable429, Model: fable},
		pitest.Rule{Match: "usage limit and was not answered", Reply: "Built it on Opus.", Model: opus},
	)
	now := setClock(t, time.Now())
	f.Say("lead", "Add a file", "")
	waitFor(t, "the run to finish", func() bool {
		c := item(t, f, "T-1")
		d := pending(c)
		return c.State == "done" && c.Result != nil || (d != nil && d.Kind == "merge")
	})
	ws := workItems(f, "T-1", "builder")
	if len(ws) != 1 || ws[0].Summary != "Built it on Opus." {
		t.Fatalf("work items: %+v %+v", ws[0], notes(f))
	}
	got := strings.Join(modelsSent(t, log, "builder"), " ")
	if got != "prompt "+opus+" prompt" {
		t.Fatalf("builder models %v", got)
	}
	want := "Builder now runs on Opus 5.5: Fable 5.2 hit its usage limit, tried again at " + clockWords(now.Add(limitRetryWait), now) + "."
	if !hasEvent(f, want) {
		t.Fatalf("no line %q", want)
	}
	// After the wait, Fable is tried again.
	setClock(t, now.Add(limitRetryWait+time.Minute))
	b := f.Member("builder")
	b.ask("Later job")
	if got := modelsSent(t, log, "builder"); got[len(got)-2] == opus || b.modelName() != fable {
		t.Fatalf("after the wait: %v on %s", got, b.modelName())
	}
}

// A 429 when a fresh reading says Fable's own limit is far off is the
// account's limit, which Opus shares: no switch then.
func TestTheAccountsLimitIsNotFablesOwn(t *testing.T) {
	f, log := fallbackTeam(t, pitest.Rule{Match: "A job", Fail: fable429})
	setClock(t, time.Now())
	f.LiveModel("analyst")
	f.LimitSeen("analyst", atUse(t, 0.4, time.Now().Add(time.Hour)))
	if _, _, err := f.Member("analyst").ask("A job"); err == nil {
		t.Fatal("the failed turn passed")
	}
	if got := modelsSent(t, log, "analyst"); strings.Join(got, " ") != "prompt" {
		t.Fatalf("models %v", got)
	}
}

func TestTheFallbackSettingSurvivesARestart(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	p := 90
	if err := f.PatchConfig(ConfigPatch{ModelFallback: &FallbackPatch{Model: fable, Fallback: ptr(opus), Percent: &p}}); err != nil {
		t.Fatal(err)
	}
	f.LimitSeen("analyst", atUse(t, 0.5, time.Now().Add(time.Hour)))
	f.Close()
	g := open(t, dir)
	fb := g.Fallbacks()
	if len(fb) != 1 || fb[0].Model != fable || fb[0].Fallback != opus || fb[0].Percent != 90 || !fb[0].On || fb[0].Used != 50 {
		t.Fatalf("after restart: %+v", fb)
	}
}

// The spec's rule applies until the owner changes it; his change wins.
func TestTheSpecsRuleIsUsed(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	yaml := filepath.Join(DefDir(dir), "factory.yaml")
	b, _ := os.ReadFile(yaml)
	os.WriteFile(yaml, append(b, "x-rig-roll:\n  modelFallbacks:\n    - model: "+fable+"\n      fallback: "+opus+"\n      percent: 95\n"...), 0o644)
	pitest.Use(t)
	f := open(t, dir)
	fb := f.Fallbacks()
	if len(fb) != 1 || !fb[0].FromSpec || fb[0].Percent != 95 || fb[0].Fallback != opus {
		t.Fatalf("spec rule %+v", fb)
	}
	p := 80
	f.PatchConfig(ConfigPatch{ModelFallback: &FallbackPatch{Model: fable, Percent: &p}})
	if fb := f.Fallbacks(); len(fb) != 1 || fb[0].FromSpec || fb[0].Percent != 80 || fb[0].Fallback != opus {
		t.Fatalf("owner's rule %+v", fb)
	}
}

// rig-roll's own team (factory/) has Fable fall back to Opus 5.5 at 95%.
func TestOwnTeamFallsBackFromFable(t *testing.T) {
	def, err := ofs.Load(filepath.Join("..", "..", "factory"))
	if err != nil {
		t.Fatal(err)
	}
	if len(def.ModelFallbacks) != 1 || def.ModelFallbacks[0] != (ofs.ModelFallback{Model: fable, Fallback: opus, Percent: 95}) {
		t.Fatalf("factory/ rules %+v", def.ModelFallbacks)
	}
}

func TestModelWords(t *testing.T) {
	for in, want := range map[string]string{opus: "Opus 5.5", fable: "Fable 5.2", "anthropic/claude-haiku-4-5-20251001": "Haiku 4.5", "anthropic/claude-fable-5": "Fable 5"} {
		if got := modelWords(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}

func hasEvent(f *Factory, text string) bool {
	for _, e := range f.Since(0) {
		if e.Text == text {
			return true
		}
	}
	return false
}

func notes(f *Factory) []string {
	var out []string
	for _, e := range f.Since(0) {
		if e.Kind == "note" || e.Kind == "error" {
			out = append(out, e.Copy+": "+e.Text)
		}
	}
	return out
}

// The Lead's own turns (leadq.go) go on on the fallback the same way.
func TestTheLeadsTurnGoesOnOnTheFallback(t *testing.T) {
	f, _ := fallbackTeam(t,
		pitest.Rule{Match: "Plan the week", Fail: fable429, Model: fable},
		pitest.Rule{Match: "usage limit and was not answered", Reply: "Planned it on Opus.", Model: opus},
	)
	setClock(t, time.Now())
	if _, err := f.Say("lead", "Plan the week", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the Lead's answer on Opus", func() bool { return hasEvent(f, "Planned it on Opus.") })
	waitFor(t, "the switch line", func() bool {
		for _, n := range notes(f) {
			if strings.HasPrefix(n, "lead: Lead now runs on Opus 5.5: Fable 5.2 hit its usage limit") {
				return true
			}
		}
		return false
	})
}

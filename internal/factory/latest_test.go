package factory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
	"rigroll/internal/plan"
)

// refs makes a list from "provider: id id id" lines.
func refs(lines ...string) (out []ModelRef) {
	for _, l := range lines {
		p, ids, _ := strings.Cut(l, ": ")
		for _, id := range strings.Fields(ids) {
			out = append(out, ModelRef{p, id})
		}
	}
	return out
}

// Names from Pi's own catalogue: dated copies, special editions and names
// without a version among them.
var piLists = map[string][]ModelRef{
	"anthropic": refs("anthropic: claude-fable-5-2 claude-haiku-5-5 claude-opus-4-5-20251101 claude-opus-4-8 claude-opus-5 claude-opus-5-6 claude-opus-5-5 claude-sonnet-4-6 claude-sonnet-5-6 claude-sonnet-5"),
	"chatgpt": refs("openai-codex: gpt-6-astra gpt-6.3-astra gpt-6.2-sol gpt-6.1-sol gpt-6.1-terra gpt-6-luna",
		"openai: chat-latest gpt-6.3-astra-healthcare gpt-6.4-astra gpt-6.5-sol gpt-daybreak-blue-latest"),
	"gemini": refs("google: gemini-3.1-pro-preview gemini-4-argon gemini-4-carbon gemini-4-neon gemini-helium gemini-pro-latest"),
	"grok":   refs("xai: grok-4.3 grok-4.7 grok-4.6"),
}

func TestEachProviderGetsItsNewestLines(t *testing.T) {
	want := map[string][2]string{
		"anthropic": {"anthropic/claude-opus-5-6", "anthropic/claude-sonnet-5-6"},
		"chatgpt":   {"openai-codex/gpt-6.3-astra", "openai-codex/gpt-6.2-sol"}, // the subscription before the key
		"gemini":    {"google/gemini-4-carbon", "google/gemini-4-neon"},
		"grok":      {"xai/grok-4.7", "xai/grok-4.7"},
	}
	for _, solo := range []bool{false, true} {
		workers := []string{"builder:implement", "reviewer:review"}
		if solo {
			workers = nil
		}
		for key, w := range want {
			dir := project(t, linearOf(workers), workers...)
			f, err := Open(Options{ID: "test", Name: "Test", Project: dir, Provider: key, Models: func() []ModelRef { return piLists[key] }})
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range f.Summary().Members {
				model := w[1]
				if m.Lead {
					model = w[0]
				}
				if m.Model != model || m.Line == "" || !strings.HasPrefix(m.Latest, "Latest ") {
					t.Errorf("%s %s (solo %v): %q %q %q, want %s", key, m.Name, solo, m.Model, m.Line, m.Latest, model)
				}
			}
			f.Close()
		}
	}
}

// linearOf is a blueprint that fits the workers given: the builder's one
// stage, or the Lead's in a team of one.
func linearOf(workers []string) string {
	who := "builder"
	if len(workers) == 0 {
		who = "lead"
	}
	return "  start:\n    to: build\n  stages:\n    build:\n      worker: " + who + "\n      prompt: Build it.\n      to: end\n"
}

// A provider with no model of a line keeps what counted before, and no
// version number stands in the code.
func TestNewestLine(t *testing.T) {
	if m, ok := newest(refs("anthropic: claude-opus-6 claude-opus-10 claude-opus-9-12"), "opus", nil); !ok || m.ID != "claude-opus-10" {
		t.Errorf("10 is newer than 9: %v %v", m, ok)
	}
	if _, ok := newest(refs("openrouter: claude-opus-9 anthropic/claude-opus-9"), "opus", nil); ok {
		t.Error("a reseller's model was taken")
	}
	if got := Makers(nil); got != nil {
		t.Errorf("no list, no makers: %v", got)
	}
	var keys []string
	for _, m := range Makers(append(piLists["grok"], piLists["anthropic"]...)) {
		keys = append(keys, m.Key)
	}
	if !slices.Equal(keys, []string{"anthropic", "grok"}) {
		t.Errorf("makers in order: %v", keys)
	}
}

func TestSeatStartOrder(t *testing.T) {
	list := func() []ModelRef { return append(piLists["anthropic"], ModelRef{"openai", "gpt-5"}) }
	def := &ofs.Factory{Foreman: "lead", Workers: map[string]*ofs.Worker{
		"lead":    {Name: "lead"},
		"builder": {Name: "builder", Front: map[string]any{"x-rig-roll": map[string]any{"tier": "strong"}}},
		"own":     {Name: "own", Front: map[string]any{"model": "openai/gpt-5"}},
		"gone":    {Name: "gone", Front: map[string]any{"model": "openai/not-offered"}},
	}}
	old := map[string]string{"strong": "anthropic/claude-opus-4-8"}
	for name, c := range map[string]struct {
		o        Options
		creating bool
		maker    string
		who      string
		model    string
		line     string
	}{
		"an old settings.json tier does not count": {Options{TierModels: old}, true, "anthropic", "builder", "anthropic/claude-sonnet-5-6", "sonnet"},
		"a flag on this start does":                {Options{FlagTiers: old}, true, "anthropic", "builder", "anthropic/claude-opus-4-8", ""},
		"--model does":                             {Options{DefaultModel: "openai/gpt-5"}, true, "anthropic", "lead", "openai/gpt-5", ""},
		"the folder's model":                       {Options{}, true, "anthropic", "own", "openai/gpt-5", ""},
		"a folder model Pi does not offer":         {Options{}, true, "anthropic", "gone", "anthropic/claude-sonnet-5-6", "sonnet"},
		"a member added later":                     {Options{}, false, "anthropic", "builder", "anthropic/claude-sonnet-5-6", "sonnet"},
		"a team from before":                       {Options{TierModels: old}, false, "", "builder", "anthropic/claude-opus-4-8", ""},
		"none of the four, as before":              {Options{TierModels: old}, true, "", "builder", "anthropic/claude-opus-4-8", ""},
	} {
		model, line := c.o.seatStart(def, c.who, c.creating, c.maker, list)
		if model != c.model || line != c.line {
			t.Errorf("%s: %q %q, want %q %q", name, model, line, c.model, c.line)
		}
	}
}

// A team made before keeps its models, also after a restart, and one made
// on a provider keeps its line.
func TestTeamsKeepTheirModelsAfterARestart(t *testing.T) {
	dir := project(t, linearOf([]string{"builder:implement"}), "builder:implement")
	opt := Options{ID: "test", Name: "Test", Project: dir, Models: func() []ModelRef { return piLists["anthropic"] }}
	before, err := Open(opt) // on no provider, as a team from before
	if err != nil {
		t.Fatal(err)
	}
	before.Close()
	opt.Provider = "anthropic"
	after, err := Open(opt)
	if err != nil {
		t.Fatal(err)
	}
	defer after.Close()
	for _, m := range after.Summary().Members {
		if m.Model != "" || m.Line != "" {
			t.Errorf("%s slipped onto the new rule: %q %q", m.Name, m.Model, m.Line)
		}
	}
}

// pi is a list that can gain and lose models while a team runs.
type piList struct {
	mu   sync.Mutex
	list []ModelRef
}

func (p *piList) get() []ModelRef {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.list)
}

func (p *piList) add(m ...ModelRef) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = append(p.list, m...)
}

func openLatest(t *testing.T, list *piList, rules ...pitest.Rule) *Factory {
	t.Helper()
	dir := project(t, linearOf([]string{"builder:implement"}), "builder:implement")
	pitest.Use(t, rules...)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, Provider: "anthropic", Models: list.get})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f
}

func model(f *Factory, name string) string {
	for _, m := range f.Summary().Members {
		if m.Name == name {
			return m.Model
		}
	}
	return ""
}

func feed(f *Factory) string {
	var out []string
	for _, e := range f.Since(0) {
		out = append(out, e.Kind+": "+e.Text)
	}
	return strings.Join(out, "\n")
}

// answered waits for the member's turn to end.
func turnOf(t *testing.T, m *Member, text string) {
	t.Helper()
	if _, _, err := m.ask(text); err != nil {
		t.Fatal(err)
	}
}

func liveModel(m *Member) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.liveModel == nil {
		return ""
	}
	return m.liveModel.String()
}

func TestANewerVersionIsTakenAtTheNextFreshSession(t *testing.T) {
	list := &piList{list: refs("anthropic: claude-opus-5-5 claude-sonnet-5-5")}
	f := openLatest(t, list)
	m := f.Member("builder")
	turnOf(t, m, "One")
	list.add(ModelRef{"anthropic", "claude-sonnet-5-6"})
	// The same session, also through a restart of its Pi, keeps its version.
	m.mu.Lock()
	m.needRestart = true
	m.mu.Unlock()
	turnOf(t, m, "Two")
	if got := liveModel(m); got != "anthropic/claude-sonnet-5-5" {
		t.Fatalf("it moved in the middle of a session: %s", got)
	}
	if err := m.startFresh("note"); err != nil {
		t.Fatal(err)
	}
	if got := liveModel(m); got != "anthropic/claude-sonnet-5-6" {
		t.Fatalf("the fresh session runs on %s", got)
	}
	if said := feed(f); !strings.Contains(said, "now runs on Sonnet 5.6, the newest Pi offers, in place of Sonnet 5.5.") {
		t.Fatalf("the activity does not say so:\n%s", said)
	}
}

// A task's session keeps its version through fresh starts.
func TestATaskKeepsItsVersion(t *testing.T) {
	list := &piList{list: refs("anthropic: claude-opus-5-5 claude-sonnet-5-5")}
	f := openLatest(t, list)
	m := f.Member("builder")
	m.useSession("test-builder-T-1", "", "for the task")
	turnOf(t, m, "One")
	list.add(ModelRef{"anthropic", "claude-sonnet-5-6"})
	if err := m.startFresh("note"); err != nil {
		t.Fatal(err)
	}
	if got := liveModel(m); got != "anthropic/claude-sonnet-5-5" {
		t.Fatalf("it moved in the middle of a task: %s", got)
	}
	m.useSession("test-builder-T-2", "", "the next task")
	turnOf(t, m, "Two")
	if got := liveModel(m); got != "anthropic/claude-sonnet-5-6" {
		t.Fatalf("the next task runs on %s", got)
	}
}

func TestARefusedVersionGoesBackAndTheTurnGoesOn(t *testing.T) {
	list := &piList{list: refs("anthropic: claude-opus-5-5 claude-sonnet-5-5 claude-sonnet-5-6")}
	f := openLatest(t, list, pitest.Rule{Model: "anthropic/claude-sonnet-5-6", Fail: `404 {"type":"error","error":{"type":"not_found_error","message":"model: claude-sonnet-5-6"}}`})
	m := f.Member("builder")
	turnOf(t, m, "One")
	if got := liveModel(m); got != "anthropic/claude-sonnet-5-5" || model(f, "builder") != got {
		t.Fatalf("after the refusal it runs on %s (%s)\n%s", got, model(f, "builder"), feed(f))
	}
	if said := feed(f); !strings.Contains(said, "Anthropic refused Sonnet 5.6, so Builder is back on Sonnet 5.5.") {
		t.Fatalf("the activity does not say so:\n%s", said)
	}
	// A fresh session does not try it again, a day later it does.
	if err := m.startFresh("note"); err != nil {
		t.Fatal(err)
	}
	if got := liveModel(m); got != "anthropic/claude-sonnet-5-5" {
		t.Fatalf("tried again at once: %s", got)
	}
	refusedClock = func() time.Time { return time.Now().Add(25 * time.Hour) }
	t.Cleanup(func() { refusedClock = time.Now })
	if err := m.startFresh("note"); err != nil {
		t.Fatal(err)
	}
	if got := liveModel(m); got != "anthropic/claude-sonnet-5-6" {
		t.Fatalf("not tried again after a day: %s", got)
	}
}

// A move from a subscription to the maker's paid key, and back, names what
// each model is on.
func TestAMoveToTheKeyIsNamed(t *testing.T) {
	list := &piList{list: refs("openai-codex: gpt-6.3-astra gpt-6.3-sol", "openai: gpt-6.3-astra gpt-6.3-sol")}
	dir := project(t, linearOf([]string{"builder:implement"}), "builder:implement")
	pitest.Use(t, pitest.Rule{Model: "openai-codex/gpt-6.3-sol", Fail: "model_not_found: gpt-6.3-sol"})
	auth := t.TempDir()
	if err := os.WriteFile(filepath.Join(auth, "auth.json"), []byte(`{"openai":{"type":"api_key","key":"k"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, Provider: "chatgpt", Models: list.get,
		Plan: plan.Open(filepath.Join(auth, "plan.json"), auth, nil)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	m := f.Member("builder")
	turnOf(t, m, "One")
	want := "ChatGPT refused Sol 6.3 (your ChatGPT sign-in), so Builder now runs on Sol 6.3 (your OpenAI API key, which costs extra). rig-roll tries Sol 6.3 (your ChatGPT sign-in) again in a day at the earliest."
	if said := feed(f); !strings.Contains(said, want) {
		t.Fatalf("the activity does not name the key:\n%s", said)
	}
	refusedClock = func() time.Time { return time.Now().Add(25 * time.Hour) }
	t.Cleanup(func() { refusedClock = time.Now })
	if err := m.startFresh("note"); err != nil {
		t.Fatal(err)
	}
	want = "Builder now runs on Sol 6.3 (your ChatGPT sign-in), the newest Pi offers, in place of Sol 6.3 (your OpenAI API key, which costs extra)."
	if said := feed(f); !strings.Contains(said, want) {
		t.Fatalf("the way back does not name both:\n%s", said)
	}
}

// The owner's own words are not a turn rig-roll waits for: it goes on too.
func TestARefusedSayGoesOn(t *testing.T) {
	list := &piList{list: refs("anthropic: claude-opus-5-5 claude-sonnet-5-5 claude-sonnet-5-6")}
	f := openLatest(t, list, pitest.Rule{Model: "anthropic/claude-sonnet-5-6", Fail: "model_not_found: claude-sonnet-5-6"})
	m := f.Member("builder")
	if err := m.say("Hello", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second try", func() bool {
		return !m.Busy() && liveModel(m) == "anthropic/claude-sonnet-5-5" && strings.Contains(feed(f), "Done: "+strings.Split(refusedGoOn, "\n")[0][:30])
	})
	if strings.Contains(feed(f), "handover note") {
		t.Fatalf("the second try is told as if a handover note held it:\n%s", feed(f))
	}
}

func TestWhatIsARefusal(t *testing.T) {
	for said, want := range map[string]bool{
		`404 {"type":"error","error":{"type":"not_found_error","message":"model: claude-opus-9"}}`: true,
		"The 'claude-opus-9' model is not supported when using Codex with a ChatGPT account.":      true,
		`403 permission_error: your plan does not have access to claude-opus-9`:                    true,
		`{"error":{"code":"model_not_found"}}`:                                                     true,
		`429 rate_limit_error: claude-opus-9 is not available`:                                     false,
		"529 overloaded_error: claude-opus-9 is overloaded":                                        false,
		`401 authentication_error: invalid x-api-key, claude-opus-9 is not available`:              false,
		"the tool was not found":                        false,
		"You've reached your Opus 5 usage limit.":       false,
		"500 internal server error for claude-opus-9":   false,
		"No API key found for anthropic. claude-opus-9": false,
	} {
		if got := isRefusal(said, "claude-opus-9"); got != want {
			t.Errorf("%q: %v", said, got)
		}
	}
}

// A hand pick ends the line; picking the line again brings it back, also in
// a team from before.
func TestPickingByHandEndsTheLine(t *testing.T) {
	list := &piList{list: refs("anthropic: claude-opus-5-5 claude-sonnet-5-5")}
	f := openLatest(t, list)
	m := f.Member("builder")
	turnOf(t, m, "One")
	pick := func(model string) {
		t.Helper()
		if err := f.PatchMember("builder", MemberPatch{Model: &model}); err != nil {
			t.Fatal(err)
		}
	}
	pick("anthropic/claude-opus-5-5")
	list.add(ModelRef{"anthropic", "claude-sonnet-5-6"})
	if err := m.startFresh("note"); err != nil {
		t.Fatal(err)
	}
	if got := liveModel(m); got != "anthropic/claude-opus-5-5" {
		t.Fatalf("a hand pick moved: %s", got)
	}
	pick("latest/sonnet")
	for _, mi := range f.Summary().Members {
		if mi.Name == "builder" && (mi.Line != "sonnet" || mi.Latest != "Latest Sonnet (now 5.6)") {
			t.Fatalf("%q %q", mi.Line, mi.Latest)
		}
	}
	turnOf(t, m, "Two")
	if got := liveModel(m); got != "anthropic/claude-sonnet-5-6" {
		t.Fatalf("the line runs on %s", got)
	}
	astra := "latest/astra"
	if err := f.PatchMember("builder", MemberPatch{Model: &astra}); err == nil {
		t.Fatal("a line Pi offers nothing of was taken")
	}
}

// The preview says what Open then does.
func TestPreviewIsWhatOpenDoes(t *testing.T) {
	dir := project(t, linearOf([]string{"builder:implement"}), "builder:implement")
	def, err := ofs.Load(DefDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{ID: "test", Name: "Test", Project: dir, Provider: "anthropic", Models: func() []ModelRef { return piLists["anthropic"] }}
	seats := opt.PreviewSeats(def, []string{"lead", "builder"}, dir, "anthropic", piLists["anthropic"])
	f, err := Open(opt)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, s := range seats {
		if s.Model != model(f, s.Name) || !strings.HasPrefix(s.Words, "Latest ") {
			t.Errorf("%s: previewed %q %q, got %q", s.Name, s.Model, s.Words, model(f, s.Name))
		}
	}
	if _, err := os.Stat(StateDir(dir)); err != nil {
		t.Fatal(err)
	}
	if on := LeadProvider(dir); on != "anthropic" {
		t.Errorf("the Lead runs on %q", on)
	}
}

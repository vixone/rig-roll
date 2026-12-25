package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/plan"
)

// A line picked by hand that starts on a paid key, while the owner is signed
// in to the maker's subscription, is said in the activity.
func TestAPickOnThePaidKeyIsSaid(t *testing.T) {
	const sub, key = "openai-codex: gpt-6.3-astra gpt-6.3-sol", "openai: gpt-6.3-astra gpt-6.3-sol"
	const keyOnly = `{"openai":{"type":"api_key","key":"k"}}`
	const paid = "Lead now runs on Sol 6.3 (your OpenAI API key, which costs extra), not on your ChatGPT sign-in: "
	for _, c := range []struct {
		name, auth string
		list       []ModelRef
		refuse     bool
		want       string // "" says nothing of the cost
	}{
		{"refused", keyOnly, refs(sub, key), true, paid + "ChatGPT refused Sol 6.3 there within the last day."},
		{"not on the subscription", keyOnly, refs("openai-codex: gpt-6.3-astra", key), false, paid + "Pi offers no Sol model there."},
		{"starts on the subscription", keyOnly, refs(sub, key), false, ""},
		{"only the key", keyOnly, refs(key), false, ""},
		{"openai is a sign-in", `{"openai":{"type":"oauth"}}`, refs("openai-codex: gpt-6.3-astra", key), false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			list := &piList{list: c.list}
			dir := project(t, linearOf([]string{"builder:implement"}), "builder:implement")
			var rules []pitest.Rule
			if c.refuse {
				rules = append(rules, pitest.Rule{Model: "openai-codex/gpt-6.3-sol", Fail: "model_not_found: gpt-6.3-sol"})
			}
			pitest.Use(t, rules...)
			auth := t.TempDir()
			if err := os.WriteFile(filepath.Join(auth, "auth.json"), []byte(c.auth), 0o600); err != nil {
				t.Fatal(err)
			}
			f, err := Open(Options{ID: "test", Name: "Test", Project: dir, Provider: "chatgpt", Models: list.get,
				Plan: plan.Open(filepath.Join(auth, "plan.json"), auth, nil)})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(f.Close)
			if c.refuse {
				turnOf(t, f.Member("builder"), "One")
			}
			line := "latest/sol"
			if err := f.PatchMember("lead", MemberPatch{Model: &line}); err != nil {
				t.Fatal(err)
			}
			said := feed(f)
			if c.want != "" && !strings.Contains(said, c.want) {
				t.Fatalf("the activity does not say the cost:\n%s", said)
			}
			if c.want == "" && strings.Contains(said, "costs extra") {
				t.Fatalf("the activity says a cost:\n%s", said)
			}
		})
	}
}

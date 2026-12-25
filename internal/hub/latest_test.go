package hub

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// offers has the fake Pi list these models, "provider/id" each.
func offers(t *testing.T, file string, models ...string) {
	t.Helper()
	var out []map[string]any
	for _, m := range models {
		p, id, _ := strings.Cut(m, "/")
		out = append(out, map[string]any{"provider": p, "id": id})
	}
	b, _ := json.Marshal(out)
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// latestHub is a hub with the built-in starter and solo templates, whose Pi
// offers the models in the file it returns.
func latestHub(t *testing.T, opt Options, models ...string) (*Hub, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "models.json")
	offers(t, file, models...)
	t.Setenv("FAKEPI_MODELS", file)
	pitest.Use(t)
	opt.Home = t.TempDir()
	opt.Order = []string{"starter", "debug", "solo"}
	opt.Templates = map[string]fs.FS{}
	for _, id := range opt.Order {
		opt.Templates[id] = os.DirFS("../../templates/" + id)
	}
	h, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h, file
}

var both = []string{"anthropic/claude-opus-5-5", "anthropic/claude-sonnet-5-5", "openai-codex/gpt-6.3-astra", "openai-codex/gpt-6.2-sol"}

// made creates a team and returns each member's model.
func made(t *testing.T, h *Hub, req CreateRequest) (string, map[string]string) {
	t.Helper()
	if req.Name == "" {
		req.Name = "T"
	}
	req.Project = filepath.Join(t.TempDir(), "p")
	out, err := h.Create(req)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range h.Factory(out.ID).Summary().Members {
		got[m.Name] = m.Model
	}
	return out.ID, got
}

func isOn(t *testing.T, what string, got map[string]string, lead, worker string) {
	t.Helper()
	for name, model := range got {
		want := worker
		if name == "lead" || len(got) == 1 {
			want = lead
		}
		if model != want {
			t.Errorf("%s: %s is on %q, want %q", what, name, model, want)
		}
	}
}

func TestEveryTemplateStartsOnTheLatest(t *testing.T) {
	old := map[string]string{"strong": "anthropic/claude-opus-4-1", "review": "anthropic/claude-opus-4-1"}
	h, _ := latestHub(t, Options{TierModels: old}, both...)
	for _, id := range []string{"starter", "debug", "solo"} {
		_, got := made(t, h, CreateRequest{Name: id, Template: id})
		isOn(t, id, got, "anthropic/claude-opus-5-5", "anthropic/claude-sonnet-5-5")
	}
}

func TestTheOwnerChoosesTheProviderAndTheNextTeamFollows(t *testing.T) {
	h, _ := latestHub(t, Options{}, both...)
	first, err := h.Preview(CreateRequest{Template: "starter"})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Makers) != 2 || first.Provider != "anthropic" {
		t.Fatalf("preview: %+v", first)
	}
	gpt, err := h.Preview(CreateRequest{Template: "starter", Provider: "chatgpt"})
	if err != nil {
		t.Fatal(err)
	}
	_, got := made(t, h, CreateRequest{Template: "starter", Provider: "chatgpt"})
	isOn(t, "chatgpt", got, "openai-codex/gpt-6.3-astra", "openai-codex/gpt-6.2-sol")
	for _, s := range gpt.Seats {
		if s.Model != got[s.Name] || !strings.HasPrefix(s.Words, "Latest ") {
			t.Errorf("%s: shown %q %q, launched %q", s.Name, s.Model, s.Words, got[s.Name])
		}
	}
	// The newest team's Lead runs on ChatGPT, so the next one does.
	next, _ := h.Preview(CreateRequest{Template: "starter"})
	if next.Provider != "chatgpt" {
		t.Errorf("preselected %q", next.Provider)
	}
	_, got = made(t, h, CreateRequest{Name: "U", Template: "starter"})
	isOn(t, "preselected", got, "openai-codex/gpt-6.3-astra", "openai-codex/gpt-6.2-sol")
	if _, err := h.Create(CreateRequest{Name: "V", Project: filepath.Join(t.TempDir(), "p"), Provider: "grok"}); err == nil {
		t.Error("a provider with no sign-in was taken")
	}
}

func TestAFlagOfThisStartWins(t *testing.T) {
	flag := map[string]string{"strong": "anthropic/claude-opus-4-1"}
	h, _ := latestHub(t, Options{TierModels: flag, FlagTiers: flag}, append(both, "anthropic/claude-opus-4-1")...)
	_, got := made(t, h, CreateRequest{Template: "starter"})
	if got["lead"] != "anthropic/claude-opus-4-1" || got["builder"] != "anthropic/claude-sonnet-5-5" {
		t.Errorf("%v", got)
	}
}

func TestNoneOfTheFourGoesAsBefore(t *testing.T) {
	h, _ := latestHub(t, Options{}, "openrouter/anthropic/claude-opus-5")
	p, err := h.Preview(CreateRequest{Template: "solo"})
	if err != nil || len(p.Makers) != 0 || p.Provider != "" || p.Seats[0].Words != "Pi's own default" {
		t.Fatalf("preview: %+v %v", p, err)
	}
	_, got := made(t, h, CreateRequest{Template: "solo"})
	isOn(t, "no provider", got, "", "")
}

// The daily fetch reads the list anew, with no restart.
func TestANewerModelIsSeenWithoutARestart(t *testing.T) {
	h, file := latestHub(t, Options{}, both...)
	if _, err := h.Models(false); err != nil {
		t.Fatal(err)
	}
	offers(t, file, append(both, "anthropic/claude-sonnet-5-6")...)
	h.RefreshModels(context.Background())
	choices := factory.LatestChoices(h.ModelList())
	if len(choices) != 4 || choices[1].Name != "Latest Sonnet (now 5.6)" {
		t.Fatalf("%+v", choices)
	}
}

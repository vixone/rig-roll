package builder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

// offers has the fake Pi list these models, "provider/id" each.
func offers(t *testing.T, models ...string) {
	t.Helper()
	var out []map[string]any
	for _, m := range models {
		p, id, _ := strings.Cut(m, "/")
		out = append(out, map[string]any{"provider": p, "id": id})
	}
	data, _ := json.Marshal(out)
	file := filepath.Join(t.TempDir(), "models.json")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKEPI_MODELS", file)
}

// say sends one message and gives the dialog when the chat has answered.
func say(t *testing.T, b *Builder, id, text string) *Chat {
	t.Helper()
	if err := b.Say(id, text); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
		if got, _ := b.Get(id); !got.Thinking {
			return got
		}
	}
	t.Fatal("no answer")
	return nil
}

func startedOn(t *testing.T, b *Builder, id string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(b.dir, "sessions", "fake_builder-"+id+".args.json"))
	if err != nil {
		t.Fatal(err)
	}
	var started struct{ Args []string }
	json.Unmarshal(data, &started)
	for i, a := range started.Args {
		if a == "--model" && i+1 < len(started.Args) {
			return started.Args[i+1]
		}
	}
	return ""
}

var strong = []string{"anthropic/claude-opus-5-5", "anthropic/claude-opus-5-6", "anthropic/claude-sonnet-5-6", "openai-codex/gpt-6.3-astra"}

func TestTheChatRunsOnTheStrongModel(t *testing.T) {
	b, _ := newBuilder(t)
	offers(t, strong...)
	c, _ := b.Open("factory")
	say(t, b, c.ID, "A team.")
	if got := startedOn(t, b, c.ID); got != "anthropic/claude-opus-5-6" {
		t.Fatalf("the chat runs on %q", got)
	}
}

func TestTheModelFlagWinsInTheChat(t *testing.T) {
	b, _ := newBuilder(t)
	offers(t, strong...)
	pitest.Use(t, pitest.Rule{Fail: "404 model_not_found"})
	h, err := hub.New(hub.Options{Home: t.TempDir(), DefaultModel: "anthropic/claude-haiku-4-5"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	b.opt.Hub = h
	c, _ := b.Open("factory")
	got := say(t, b, c.ID, "A team.")
	if on := startedOn(t, b, c.ID); on != "anthropic/claude-haiku-4-5" {
		t.Fatalf("the chat runs on %q", on)
	}
	last := got.Messages[len(got.Messages)-1]
	if last.Who != "error" || !strings.Contains(last.Text, "another --model") {
		t.Fatalf("a refused --model: %+v", last)
	}
}

func TestARefusedModelGivesWayToTheOneBefore(t *testing.T) {
	b, _ := newBuilder(t)
	offers(t, strong...)
	pitest.Use(t, pitest.Rule{Model: "anthropic/claude-opus-5-6", Fail: "404 model_not_found"}, pitest.Rule{Reply: "Here is a team."})
	c, _ := b.Open("factory")
	got := say(t, b, c.ID, "A team.")
	if on := startedOn(t, b, c.ID); on != "anthropic/claude-opus-5-5" {
		t.Fatalf("the chat runs on %q", on)
	}
	if len(got.Messages) != 2 || got.Messages[1].Who != "builder" || got.Messages[1].Text != "Here is a team." {
		t.Fatalf("messages: %+v", got.Messages)
	}
}

func TestEveryStrongModelRefused(t *testing.T) {
	b, _ := newBuilder(t)
	offers(t, strong...)
	pitest.Use(t, pitest.Rule{Fail: "404 model_not_found"})
	c, _ := b.Open("factory")
	got := say(t, b, c.ID, "A team.")
	last := got.Messages[len(got.Messages)-1]
	if len(got.Messages) != 2 || last.Who != "error" || !strings.Contains(last.Text, "--model") || !strings.Contains(last.Text, "Anthropic refused") {
		t.Fatalf("messages: %+v", got.Messages)
	}
}

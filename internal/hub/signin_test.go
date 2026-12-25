package hub

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// A factory the hub opens says the command that signs Pi in where rig-roll
// runs: in the Docker image, or natively.
func TestAStoppedTaskNamesThisHubsSignInCommand(t *testing.T) {
	for name, docker := range map[string]string{"native": "", "Docker": "1"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RIGROLL_DOCKER", docker)
			h, a, _ := twoFactories(t, false, pitest.Rule{SignIn: filepath.Join(t.TempDir(), "auth.json")})
			command := h.CheckSetup().SignIn
			if strings.HasPrefix(command, "docker compose exec -it rig-roll pi ") != (docker == "1") {
				t.Fatalf("command: %q", command)
			}
			a.Say("lead", "First", "")
			waitFor(t, "T-1 to stop", func() bool { return item(t, a, "T-1").Lane == factory.LaneStopped })
			// The new team's Lead is on an Anthropic model, so the provider is named.
			want := "Stopped: Lead cannot work: Pi is not signed in to anthropic. To sign in, run: " + command + "."
			if it := item(t, a, "T-1"); it.Summary != want {
				t.Fatalf("summary: %q, want %q", it.Summary, want)
			}
		})
	}
}

// A linked login whose file is gone or signed out is no login.
func TestALinkToNoLoginIsNotSignedIn(t *testing.T) {
	h, _ := newHub(t)
	owner := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", owner)
	t.Setenv("RIGROLL_PI", "pi") // the real Pi: a fake one counts as signed in
	auth := filepath.Join(owner, "auth.json")
	write := func(text string) {
		if err := os.WriteFile(auth, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"anthropic":{}}`)
	if err := h.LinkLogin(); err != nil {
		t.Skip("no links here: " + err.Error())
	}
	if got := h.CheckSetup().Login; got != "linked" {
		t.Fatalf("linked: %q", got)
	}
	write("{}")
	if got := h.CheckSetup().Login; got != "none" {
		t.Errorf("signed out: %q", got)
	}
	os.Remove(auth)
	if got := h.CheckSetup().Login; got != "none" {
		t.Errorf("file gone: %q", got)
	}
}

// A team whose only sign-in is a provider's key in models.json works, so it
// is not told to sign in. Pi offers no provider without a key.
func TestAKeyInModelsJSONIsASignIn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in Pi is a shell script")
	}
	h, _ := newHub(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pi"), []byte("#!/bin/sh\necho "+TestedPi+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("RIGROLL_PI", "pi") // not a fake one: that counts as signed in
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	for _, k := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY", "T183_NO_KEY"} {
		t.Setenv(k, "")
	}
	t.Setenv("T183_KEY", "k")
	if err := os.MkdirAll(h.AgentDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	provider := func(rest string) string {
		return `{"providers": {"local": {"baseUrl": "http://localhost:1/v1"` + rest + `}}}`
	}
	ready := func(models string, want bool) {
		t.Helper()
		if models != "" {
			if err := os.WriteFile(filepath.Join(h.AgentDir(), "models.json"), []byte(models), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := h.CheckSetup().Ready; got != want {
			t.Errorf("ready with %q: %v", models, got)
		}
	}
	ready("", false)
	ready(provider(`, "apiKey": "ollama"`), true)
	// Comments and trailing commas, as Pi reads the file.
	ready("// mine\n"+provider(`, "apiKey": "!pass show key", // from the store
	`), true)
	ready(provider(`, "apiKey": "$T183_KEY"`), true)
	ready(provider(`, "apiKey": "${T183_NO_KEY}"`), false)
	ready(provider(""), false)
	ready(provider(` // "apiKey": "x"
	`), false)
	ready("not JSON", false)
}

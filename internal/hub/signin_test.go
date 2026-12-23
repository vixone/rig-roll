package hub

import (
	"os"
	"path/filepath"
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
			want := "Stopped: Lead cannot work: Pi is not signed in. To sign in, run: " + command + "."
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

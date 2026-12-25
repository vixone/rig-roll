package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/gittest"
	"rigroll/internal/hub"
	"rigroll/internal/store"
)

// stdinSays makes text what the command reads from stdin.
func stdinSays(t *testing.T, text string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = was; r.Close() })
	go func() { io.WriteString(w, text); w.Close() }()
}

func TestNewFromAGitAddressOnTheCommandLine(t *testing.T) {
	remotes, home := t.TempDir(), t.TempDir()
	gittest.Bare(t, remotes, "app.git")
	url := gittest.HTTPS(t, remotes, "s3cret-token")
	t.Setenv("HOME", home)
	t.Setenv("RIGROLL_HOME", t.TempDir())
	t.Setenv("RIGROLL_DOCKER", "")
	t.Setenv("RIGROLL_URL", "")
	token := filepath.Join(t.TempDir(), "token")
	os.WriteFile(token, []byte("s3cret-token\n"), 0o600)

	for want, args := range map[string][]string{
		"not both":                    {"--git", url + "/app.git", "--project", t.TempDir()},
		"go with --git":               {"--project", t.TempDir(), "--branch", "dev"},
		"not a git address":           {"--git", "/srv/app"},
		"--token-file or --key-file,": {"--git", url + "/app.git", "--token-file", token, "--key-file", token},
	} {
		if err := newCmd(args, false); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %q", args, err, want)
		}
	}
	if err := newCmd([]string{"--git", url + "/app.git", "--branch", "dev", "--token-file", token}, false); err != nil {
		t.Fatal(err)
	}
	var reg []hub.Entry
	store.ReadJSON(filepath.Join(hub.Home(), "registry.json"), &reg)
	dir := filepath.Join(home, "rig-roll-projects", "app")
	if len(reg) != 1 || reg[0].Project != dir || reg[0].Name != "app" || reg[0].Branch != "dev" {
		t.Fatalf("registry %+v", reg)
	}
	if _, err := os.Stat(filepath.Join(dir, "dev.txt")); err != nil {
		t.Fatal(err)
	}
	// The token from stdin, for a second repository.
	gittest.Bare(t, remotes, "two.git")
	stdinSays(t, "s3cret-token\n")
	if err := newCmd([]string{"--git", url + "/two.git", "--token-file", "-", "--name", "Two"}, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(hub.Home(), "keys", "two", "token")); string(b) != "s3cret-token" {
		t.Errorf("kept token %q", b)
	}
	for _, say := range []string{"Every member of every team", "--git"} {
		if !strings.Contains(usage, say) {
			t.Errorf("the help does not say %q", say)
		}
	}
}

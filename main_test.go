package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestTemplatesLoad checks that every template built into the binary is a
// valid factory definition with a Lead and a blueprint.
func TestTemplatesLoad(t *testing.T) {
	t.Setenv("RIGROLL_HOME", t.TempDir())
	h, err := newHub("")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, tp := range h.Templates() {
		got[tp.ID] = len(tp.Roles)
		first := "lead"
		if tp.ID == "solo" {
			first = "solo" // one member, who is its own foreman
		}
		if tp.Roles[0] != first || tp.Blurb == "" {
			t.Errorf("%s: roles %v, blurb %q", tp.ID, tp.Roles, tp.Blurb)
		}
	}
	if got["starter"] != 4 || got["debug"] != 3 || got["solo"] != 1 || got["rig-roll"] != 4 {
		t.Fatalf("templates: %v", got)
	}
}

// Port 0 gives the server a free port, and the address it reports is the
// real one (the test hub starts this way).
func TestPortZeroTakesAFreePort(t *testing.T) {
	ln, addr, err := listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if !strings.HasPrefix(addr, "127.0.0.1:") || strings.HasSuffix(addr, ":0") {
		t.Fatalf("address %q", addr)
	}
}

// The server's file is kept in RIGROLL_HOME, so a test hub never meets the
// owner's running hub.
func TestServerInfoFollowsRigrollHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("RIGROLL_HOME", home)
	if infoPath() != filepath.Join(home, "server.json") {
		t.Fatalf("server.json at %s", infoPath())
	}
	if _, ok := running(); ok {
		t.Fatal("a server was found in an empty home")
	}
}

// TestBuildsForEverySystem builds and vets rig-roll for Linux, Windows and
// macOS on amd64 and arm64, so code that only builds on one system is
// caught on any. Skipped with -short.
func TestBuildsForEverySystem(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: no cross-build")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not on PATH")
	}
	for _, goos := range []string{"linux", "windows", "darwin"} {
		for _, arch := range []string{"amd64", "arm64"} {
			t.Run(goos+"-"+arch, func(t *testing.T) {
				for _, args := range [][]string{{"build", "./..."}, {"vet", "./..."}} {
					cmd := exec.Command(goBin, args...)
					cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+arch, "CGO_ENABLED=0")
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("go %s for %s/%s: %v\n%s", strings.Join(args, " "), goos, arch, err, out)
					}
				}
			})
		}
	}
}

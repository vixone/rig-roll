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

// TestBuildsForEverySystem type-checks rig-roll, its tests included, for
// Linux and macOS, so code that only builds on one system is caught on
// either. Windows runs rig-roll's Linux image in Docker, so it needs none. go vet checks every file go build compiles for that system, and no
// code depends on the processor, so one vet per system is enough (the
// release script builds every processor). Skipped with -short.
func TestBuildsForEverySystem(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: no cross-build")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not on PATH")
	}
	for _, sys := range [][2]string{{"linux", "amd64"}, {"darwin", "arm64"}} {
		goos, arch := sys[0], sys[1]
		t.Run(goos+"-"+arch, func(t *testing.T) {
			cmd := exec.Command(goBin, "vet", "./...")
			cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+arch, "CGO_ENABLED=0")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go vet for %s/%s: %v\n%s", goos, arch, err, out)
			}
		})
	}
}

// Inside Docker the server listens on every address, but members and the
// command line still call it on 127.0.0.1.
func TestListeningOnEveryAddressCallsBackInside(t *testing.T) {
	for _, bind := range []string{"0.0.0.0:0", ":0"} {
		ln, addr, err := listenAt(bind, 4600)
		if err != nil {
			t.Fatal(err)
		}
		ln.Close()
		if !strings.HasPrefix(addr, "127.0.0.1:") || strings.HasSuffix(addr, ":0") || strings.HasSuffix(addr, ":4600") {
			t.Errorf("%s: address %q", bind, addr)
		}
	}
	ln, addr, err := listenAt("127.0.0.1:0", 4600)
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	if !strings.HasPrefix(addr, "127.0.0.1:") || strings.HasSuffix(addr, ":0") {
		t.Errorf("address %q", addr)
	}
}

func TestServeFlagsForDocker(t *testing.T) {
	sf, err := parseServe("serve", []string{"--listen", "0.0.0.0:4600", "--allow-host", "127.0.0.1:4600"})
	if err != nil || sf.listen != "0.0.0.0:4600" || sf.allow != "127.0.0.1:4600" {
		t.Fatalf("%+v %v", sf, err)
	}
	for _, bad := range [][]string{
		{"--port", "4600", "--listen", "0.0.0.0:4600"},
		{"--listen", "0.0.0.0"},
		{"--allow-host", "127.0.0.1"},
		{"--allow-host", ":4600"},
		{"--allow-host", "127.0.0.1:x"},
	} {
		if _, err := parseServe("serve", bad); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
	// Without the flags nothing changes.
	sf, err = parseServe("serve", nil)
	if err != nil || sf.listen != "" || sf.allow != "" || sf.port != 4600 {
		t.Fatalf("%+v %v", sf, err)
	}
	si := serverInfo{Addr: "127.0.0.1:4600"}
	if si.page() != "http://127.0.0.1:4600" {
		t.Error(si.page())
	}
	si = serverInfo{Addr: "127.0.0.1:4600", Allow: "127.0.0.1:8080"}
	if si.page() != "http://127.0.0.1:8080" {
		t.Error(si.page())
	}
}

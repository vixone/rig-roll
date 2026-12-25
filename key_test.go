package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/hub"
	"rigroll/internal/store"
	"rigroll/internal/web"
)

// shipped is the serve command compose.yaml and the Dockerfile really run.
func shipped(t *testing.T, file, line string) []string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s*` + line + ` (\[.*\])\s*$`).FindStringSubmatch(string(b))
	var args []string
	if m == nil || json.Unmarshal([]byte(strings.ReplaceAll(m[1], "${RIGROLL_PORT:-4600}", "4600")), &args) != nil || args[0] != "serve" {
		t.Fatalf("%s: no serve command found", file)
	}
	return args[1:]
}

func TestWhichStartsNeedAKey(t *testing.T) {
	t.Setenv("RIGROLL_HOME", t.TempDir())
	for _, c := range []struct {
		args   []string
		docker bool
		need   bool
	}{
		{nil, false, false},
		{[]string{"--port", "0"}, false, false},
		{[]string{"--listen", "127.0.0.1:4600"}, false, false},
		{[]string{"--listen", "localhost:4600"}, false, false},
		{[]string{"--listen", "[::1]:4600"}, false, false},
		{[]string{"--allow-host", "127.0.0.1:8080"}, false, false},
		{shipped(t, "compose.yaml", "command:"), true, false},
		{shipped(t, "Dockerfile", "CMD"), true, false},
		{shipped(t, "compose.yaml", "command:"), false, true},
		{[]string{"--listen", "0.0.0.0:4600"}, false, true},
		{[]string{"--listen", "0.0.0.0:4600"}, true, true},
		{[]string{"--listen", ":4600"}, false, true},
		{[]string{"--listen", "[::]:4600"}, false, true},
		{[]string{"--listen", "192.168.1.5:4600"}, false, true},
		{[]string{"--listen", "server.example:4600"}, false, true},
		{[]string{"--allow-host", "server.example:4600"}, false, true},
		{[]string{"--listen", "0.0.0.0:4600", "--allow-host", "server.example:4600"}, true, true},
	} {
		sf, err := parseServe("serve", c.args)
		if err != nil {
			t.Fatal(err)
		}
		if got := web.Reachable(sf.listen, sf.allow, c.docker); got != c.need {
			t.Errorf("%v (docker %v): a key needed %v, want %v", c.args, c.docker, got, c.need)
		}
	}
}

func TestAStartOthersReachIsRefusedWithoutAKey(t *testing.T) {
	t.Setenv("RIGROLL_HOME", t.TempDir())
	args := []string{"--listen", "0.0.0.0:0"}
	for name, run := range map[string]func([]string) error{"serve": serve, "up": up} {
		t.Setenv("RIGROLL_DOCKER", "")
		if err := run(args); err == nil || !strings.Contains(err.Error(), "rig-roll key") || strings.Contains(err.Error(), "docker") {
			t.Errorf("%s: %v", name, err)
		}
		t.Setenv("RIGROLL_DOCKER", "1")
		if err := run(args); err == nil || !strings.Contains(err.Error(), "docker compose run --rm rig-roll key") {
			t.Errorf("%s in Docker: %v", name, err)
		}
	}
	if _, err := os.Stat(infoPath()); err == nil {
		t.Error("a refused start left a server.json")
	}
	// With a key the same start is let through; a local one needs none.
	sf, _ := parseServe("serve", args)
	local, _ := parseServe("serve", nil)
	if exposed, err := needKey(local); exposed || err != nil {
		t.Fatal(exposed, err)
	}
	if _, _, err := web.NewKey(hub.Home()); err != nil {
		t.Fatal(err)
	}
	if exposed, err := needKey(sf); !exposed || err != nil {
		t.Fatal(exposed, err)
	}
}

// The command line reaches a keyed server with server.json's token.
func TestTheCommandLineSendsItsToken(t *testing.T) {
	t.Setenv("RIGROLL_HOME", t.TempDir())
	ts := keyedStandIn(t)
	store.WriteJSON(infoPath(), serverInfo{PID: os.Getpid(), Addr: ts, Token: "tok", Keyed: true})
	si, ok := running()
	if !ok {
		t.Fatal("a keyed server counts as not running")
	}
	if err := call(si, "GET", "/api/hub", nil, nil); err != nil {
		t.Fatal(err)
	}
}

func keyedStandIn(t *testing.T) string {
	t.Helper()
	ln, addr, err := listenAt("", 0)
	if err != nil {
		t.Fatal(err)
	}
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Rigroll-Token") != "tok" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `{}`)
	})}
	go s.Serve(ln)
	t.Cleanup(func() { s.Close() })
	return addr
}

func TestTheKeyCommand(t *testing.T) {
	t.Setenv("RIGROLL_HOME", t.TempDir())
	t.Setenv("RIGROLL_URL", "")
	if err := keyCmd([]string{"--help"}); err == nil || web.HasKey(hub.Home()) {
		t.Fatal("an argument must change nothing:", err)
	}
	if err := keyCmd(nil); err != nil || !web.HasKey(hub.Home()) {
		t.Fatal(err)
	}
	// A member's shell does not replace the key of the rig-roll it runs in.
	store.WriteJSON(infoPath(), serverInfo{Addr: "127.0.0.1:1"})
	t.Setenv("RIGROLL_URL", "http://127.0.0.1:1")
	before := tree(t, hub.Home())
	if err := keyCmd(nil); err == nil || !strings.Contains(err.Error(), "rig-roll key changed nothing") {
		t.Fatal(err)
	}
	if tree(t, hub.Home()) != before {
		t.Fatal("the key changed")
	}
}

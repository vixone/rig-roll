package main

import (
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/store"
)

// standIn answers like a running rig-roll on bind and keeps what is asked
// of it. The tests below never reach a real one.
func standIn(t *testing.T, bind string) (addr string, asked *[]string) {
	t.Helper()
	ln, addr, err := listenAt(bind, 0)
	if err != nil {
		t.Fatal(err)
	}
	asked = new([]string)
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.Method+" "+r.URL.RequestURI())
		fmt.Fprint(w, `{"deleted":true,"id":"made"}`)
	})}
	go s.Serve(ln)
	t.Cleanup(func() { s.Close() })
	return addr, asked
}

// tree is every file under the folders, with what it holds.
func tree(t *testing.T, dirs ...string) string {
	t.Helper()
	var b strings.Builder
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			var data []byte
			if d.Type().IsRegular() {
				data, err = os.ReadFile(p)
			}
			fmt.Fprintf(&b, "%s %q\n", p, data)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

var guarded = []struct {
	name  string
	run   func(other string) error
	sends string // what it asks of a server it may use
}{
	{"stop", func(string) error { return stop() }, "POST /api/shutdown"},
	{"remove", func(string) error { return remove([]string{"team"}) }, "DELETE /api/f/team"},
	{"remove", func(string) error { return remove([]string{"team", "--delete-files"}) }, "DELETE /api/f/team?files=delete"},
	{"new", func(other string) error { return newCmd([]string{"--project", other}, false) }, "POST /api/factories"},
	{"import", func(other string) error { return newCmd([]string{"templates/solo", "--project", other}, true) }, "POST /api/factories"},
}

// A member's shell carries RIGROLL_URL. The rig-roll at that address is the
// one that runs the member, and none of these commands may touch it.
func TestMemberShellCannotStopOrChangeItsOwnRigroll(t *testing.T) {
	for name, bind := range map[string]string{"answering": "127.0.0.1:0", "on every address": "0.0.0.0:0", "silent": ""} {
		t.Run(name, func(t *testing.T) {
			project, other := removeEnv(t), t.TempDir()
			addr, asked := "127.0.0.1:1", new([]string) // nothing answers on port 1
			if bind != "" {
				addr, asked = standIn(t, bind)
			}
			store.WriteJSON(infoPath(), serverInfo{PID: os.Getpid(), Addr: addr})
			t.Setenv("RIGROLL_URL", "http://"+addr)
			before := tree(t, os.Getenv("RIGROLL_HOME"), project, other)
			for _, c := range guarded {
				err := c.run(other)
				if err == nil || !strings.Contains(err.Error(), "belongs to a member") ||
					!strings.Contains(err.Error(), "rig-roll "+c.name) || !strings.Contains(err.Error(), "RIGROLL_HOME=<folder>") {
					t.Errorf("%s: %v", c.name, err)
				}
			}
			if len(*asked) > 0 {
				t.Errorf("the server was asked %q", *asked)
			}
			if tree(t, os.Getenv("RIGROLL_HOME"), project, other) != before {
				t.Error("a refused command changed files")
			}
		})
	}
}

// The owner's terminal has no RIGROLL_URL. A member's test server is at
// another address than the RIGROLL_URL its shell carries.
func TestOwnerAndOwnTestServerAreNotRefused(t *testing.T) {
	for name, env := range map[string]string{"the owner": "", "a member's test server": "http://127.0.0.1:1"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RIGROLL_HOME", t.TempDir())
			t.Setenv("RIGROLL_URL", env)
			addr, asked := standIn(t, "127.0.0.1:0")
			// No PID, so stop does not wait for a process to end.
			store.WriteJSON(infoPath(), serverInfo{Addr: addr})
			for _, c := range guarded {
				*asked = nil
				if err := c.run(t.TempDir()); err != nil || !slices.Contains(*asked, c.sends) {
					t.Errorf("%s: %v, asked %q", c.name, err, *asked)
				}
			}
		})
	}
}

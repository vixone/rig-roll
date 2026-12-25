package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/hub"
	"rigroll/internal/store"
	"rigroll/internal/web"
)

func refusedWith(t *testing.T, what string, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: %v, want %q", what, err, want)
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// save, restore and release with no server running.
func TestSaveAndRestoreOnTheCommandLine(t *testing.T) {
	removeEnv(t)
	t.Setenv("RIGROLL_URL", "")
	file := filepath.Join(t.TempDir(), "team")
	ok(t, saveCmd([]string{"team", file}))
	other := filepath.Join(t.TempDir(), "other")
	refusedWith(t, "the id is taken", restoreCmd([]string{file, "--project", other}), "here already")
	refusedWith(t, "no project", restoreCmd([]string{file}), "Use: rig-roll restore")
	refusedWith(t, "a flag too many", saveCmd([]string{"team", file, "--away"}), "Use: rig-roll save")
	ok(t, remove([]string{"team"}))
	ok(t, restoreCmd([]string{"--project=" + other, file}))
	ok(t, releaseCmd([]string{"team"}))
	refusedWith(t, "released twice", releaseCmd([]string{"team"}), "is not held")
	ok(t, saveCmd([]string{"--move", "team", file}))
	ok(t, releaseCmd([]string{"team"}))
}

// served runs srv with this computer's teams, as serve does, and writes the
// server.json the command line reads.
func served(t *testing.T, srv *web.Server) (*hub.Hub, *serverInfo) {
	t.Helper()
	t.Setenv("RIGROLL_URL", "")
	h, err := newHub("")
	ok(t, err)
	t.Cleanup(h.Close)
	h.Start()
	srv.Hub, srv.Token = h, "secret"
	ts := httptest.NewUnstartedServer(nil)
	srv.Host = ts.Listener.Addr().String()
	ts.Config.Handler = srv.Handler()
	ts.Start()
	t.Cleanup(ts.Close)
	si := &serverInfo{PID: os.Getpid(), Addr: srv.Host, Token: "secret"}
	ok(t, store.WriteJSON(infoPath(), si))
	return h, si
}

// The same through the running server, which is the one that has the teams
// open: the calls carry the command line's token.
func TestSaveAndRestoreThroughTheRunningServer(t *testing.T) {
	project := removeEnv(t)
	h, si := served(t, &web.Server{})

	file := filepath.Join(t.TempDir(), "team")
	ok(t, saveCmd([]string{"team", file}))
	ok(t, saveCmd([]string{"team", file, "--move"}))
	if f := h.Factory("team"); f == nil || !f.Held() {
		t.Fatal("the moved team is not held")
	}
	say := map[string]string{"member": "lead", "text": "hello"}
	refusedWith(t, "a change to a held team", call(si, "POST", "/api/f/team/say", say, nil), "rig-roll release team")
	ok(t, call(si, "GET", "/api/f/team", nil, nil))
	for _, path := range []string{"/api/save", "/api/restore", "/api/release"} {
		for _, token := range []string{"", "wrong"} {
			bad := &serverInfo{Addr: si.Addr, Token: token}
			refusedWith(t, path+" with a bad token", call(bad, "POST", path, map[string]string{"id": "team"}, nil), "command line")
		}
	}

	// A member's shell may save, and nothing more.
	t.Setenv("RIGROLL_URL", "http://"+si.Addr)
	ok(t, saveCmd([]string{"team", file}))
	other := filepath.Join(t.TempDir(), "other")
	refusedWith(t, "move", saveCmd([]string{"team", file, "--move"}), "belongs to a member")
	refusedWith(t, "restore", restoreCmd([]string{file, "--project", other}), "belongs to a member")
	refusedWith(t, "release", releaseCmd([]string{"team"}), "belongs to a member")
	t.Setenv("RIGROLL_URL", "")

	ok(t, releaseCmd([]string{"team"}))
	ok(t, call(si, "POST", "/api/f/team/say", say, nil))
	ok(t, saveCmd([]string{"team", file, "--move"}))
	ok(t, remove([]string{"team"})) // a held team can be removed
	ok(t, restoreCmd([]string{file, "--project", other, "--go"}))
	if f := h.Factory("team"); f == nil || f.Held() || f.Project != other {
		t.Fatal("the restored team is not at work in the new folder")
	}
	if _, err := os.Stat(filepath.Join(project, ".rig-roll")); err != nil {
		t.Error("the old team's files are gone:", err)
	}
}

// On a server that answers only with its key, the command line's token is
// enough to save, move and release, and a caller without it gets nothing.
func TestSaveAndReleaseOnAKeyedServer(t *testing.T) {
	removeEnv(t)
	_, si := served(t, &web.Server{Exposed: true, KeyDir: t.TempDir()})
	file := filepath.Join(t.TempDir(), "team")
	ok(t, saveCmd([]string{"team", file, "--move"}))
	ok(t, releaseCmd([]string{"team"}))
	bad := &serverInfo{Addr: si.Addr}
	refusedWith(t, "no token and no key", call(bad, "POST", "/api/save", map[string]string{"id": "team"}, nil), "only with its key")
}

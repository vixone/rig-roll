package web

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
	"rigroll/internal/update"
)

// fakeUpdater stands in for update.Updater: it counts builds and goes to
// the state the test gives it.
type fakeUpdater struct {
	mu     sync.Mutex
	calls  int
	err    error
	state  string // the state Rebuild moves to
	now    string
	output string
	// newer, head and errStr are the checkout's status (T-125).
	newer  int
	head   string
	errStr string
}

func (u *fakeUpdater) Rebuild() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.now == "building" || u.now == "restarting" {
		return update.ErrBusy
	}
	if u.err != nil {
		return u.err
	}
	u.calls++
	u.now = u.state
	return nil
}

func (u *fakeUpdater) Status() update.Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	st := u.now
	if st == "" {
		st = "idle"
	}
	return update.Status{State: st, Output: u.output, Newer: u.newer, Head: u.head, Error: u.errStr}
}

func (u *fakeUpdater) State() string { return u.Status().State }

func (u *fakeUpdater) count() int { u.mu.Lock(); defer u.mu.Unlock(); return u.calls }

// startSelf runs a server whose hub knows rig-roll's checkout, with the
// factory Self on it and the factory Other on another folder.
func startSelf(t *testing.T, u *fakeUpdater, rules ...pitest.Rule) *env {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	log := pitest.Use(t, rules...)
	e := &env{t: t}
	self := e.project()
	h, err := hub.New(hub.Options{Home: t.TempDir(), Templates: map[string]fs.FS{"starter": os.DirFS("../../templates/starter")}, Order: []string{"starter"},
		URL: "http://127.0.0.1:1", AgentKey: []byte("test key"), SelfSource: self})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Hub: h, Token: "secret", Update: u, RebuildSettle: 200 * time.Millisecond, RebuildPoll: 50 * time.Millisecond}
	ts := httptest.NewUnstartedServer(nil)
	s.Host = ts.Listener.Addr().String()
	ts.Config.Handler = s.Handler()
	ts.Start()
	e.ts, e.host, e.hub, e.srv, e.log = ts, s.Host, h, s, log
	// A rebuild still set would start once the hub closes and write its note
	// into the home the test has removed by then.
	t.Cleanup(func() { s.takePending(); ts.Close(); h.Close() })
	for name, dir := range map[string]string{"Self": self, "Other": e.project()} {
		if resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": name, "project": dir, "template": "starter"}, nil); resp.StatusCode != 200 {
			t.Fatalf("create: %d %s", resp.StatusCode, b)
		}
	}
	return e
}

func (e *env) tool(fid, member, tool string, body any) (int, string) {
	e.t.Helper()
	resp, b := e.do("POST", "/api/agent/"+tool, "", body,
		map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(fid, member), "X-Rigroll-Factory": fid, "X-Rigroll-Member": member})
	var out struct{ Result, Error string }
	json.Unmarshal(b, &out)
	return resp.StatusCode, out.Result + out.Error
}

func wait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestHubRebuildIsOnlyForTheLeadOfRigRoll(t *testing.T) {
	u := &fakeUpdater{state: "restarting"}
	e := startSelf(t, u)
	if code, msg := e.tool("self", "builder", "hub_rebuild", map[string]any{}); code != http.StatusConflict || !strings.Contains(msg, "Only the Lead") {
		t.Fatalf("builder: %d %s", code, msg)
	}
	if code, msg := e.tool("other", "lead", "hub_rebuild", map[string]any{}); code != http.StatusConflict || !strings.Contains(msg, "Only the Lead") {
		t.Fatalf("other Lead: %d %s", code, msg)
	}
	code, msg := e.tool("self", "lead", "hub_rebuild", map[string]any{})
	if code != 200 || !strings.Contains(msg, "Rebuild is set") || !strings.Contains(msg, "No new stage starts") {
		t.Fatalf("lead: %d %s", code, msg)
	}
	wait(t, "the rebuild", func() bool { return u.count() == 1 })
	if b, _ := os.ReadFile(filepath.Join(e.hub.Home(), "rebuild-note.json")); !strings.Contains(string(b), `"self"`) {
		t.Fatalf("note: %s", b)
	}
	time.Sleep(400 * time.Millisecond)
	if u.count() != 1 {
		t.Fatalf("built %d times", u.count())
	}
	// It is running now: a second call says so.
	if code, msg := e.tool("self", "lead", "hub_rebuild", map[string]any{}); code != 200 || !strings.Contains(msg, "already being built") {
		t.Fatalf("again: %d %s", code, msg)
	}
}

func TestHubRebuildWaitsForEveryTeamToBeIdle(t *testing.T) {
	u := &fakeUpdater{state: "restarting"}
	turn := pitest.NewGate(t)
	e := startSelf(t, u, pitest.Rule{Match: "slow", Reply: "ok", Until: turn.File})
	if _, err := e.hub.Factory("other").SayWith("builder", "slow", "", nil, false); err != nil {
		t.Fatal(err)
	}
	wait(t, "busy", func() bool { return len(e.hub.Busy()) > 0 })
	code, msg := e.tool("self", "lead", "hub_rebuild", map[string]any{})
	if code != 200 || !strings.Contains(msg, "Other: Builder-1 is working") {
		t.Fatalf("lead: %d %s", code, msg)
	}
	_, b := e.do("GET", "/api/app", "", nil, nil)
	if !strings.Contains(string(b), `"pending":true`) {
		t.Fatalf("app: %s", b)
	}
	time.Sleep(700 * time.Millisecond)
	if u.count() != 0 {
		t.Fatal("rebuilt while a member was working")
	}
	turn.Open()
	wait(t, "the rebuild once idle", func() bool { return u.count() == 1 })
}

func TestHubRebuildCanBeCancelled(t *testing.T) {
	u := &fakeUpdater{state: "restarting"}
	turn := pitest.NewGate(t)
	e := startSelf(t, u, pitest.Rule{Match: "slow", Reply: "ok", Until: turn.File})
	e.hub.Factory("other").SayWith("builder", "slow", "", nil, false)
	wait(t, "busy", func() bool { return len(e.hub.Busy()) > 0 })
	e.tool("self", "lead", "hub_rebuild", map[string]any{})
	if code, msg := e.tool("self", "lead", "hub_rebuild", map[string]bool{"cancel": true}); code != 200 || !strings.Contains(msg, "cancelled") {
		t.Fatalf("cancel: %d %s", code, msg)
	}
	// The page's Cancel too, Origin checked.
	e.tool("self", "lead", "hub_rebuild", map[string]any{})
	if resp, _ := e.do("POST", "/api/app/rebuild/cancel", "", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cancel without Origin: %d", resp.StatusCode)
	}
	if resp, b := e.do("POST", "/api/app/rebuild/cancel", e.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatalf("page cancel: %d %s", resp.StatusCode, b)
	}
	turn.Open()
	wait(t, "idle", func() bool { return len(e.hub.Busy()) == 0 })
	time.Sleep(600 * time.Millisecond)
	if u.count() != 0 {
		t.Fatal("a cancelled rebuild ran")
	}
}

func TestFailedRebuildTellsTheLeadAndRestartsNothing(t *testing.T) {
	u := &fakeUpdater{state: "building"}
	e := startSelf(t, u)
	e.tool("self", "lead", "hub_rebuild", map[string]any{})
	wait(t, "the build", func() bool { return u.count() == 1 })
	u.mu.Lock()
	u.now, u.output = "failed", "main.go:3: syntax error"
	u.mu.Unlock()
	wait(t, "the Lead was told", func() bool {
		b, _ := os.ReadFile(e.log)
		return strings.Contains(string(b), "The rebuild failed") && strings.Contains(string(b), "syntax error")
	})
	if _, err := os.Stat(filepath.Join(e.hub.Home(), "rebuild-note.json")); !os.IsNotExist(err) {
		t.Fatal("the note is left for a restart that does not come")
	}
}

func TestRebuildThatCannotStartIsReported(t *testing.T) {
	u := &fakeUpdater{state: "restarting", err: errNoGo}
	e := startSelf(t, u)
	e.tool("self", "lead", "hub_rebuild", map[string]any{})
	wait(t, "the Lead was told", func() bool {
		b, _ := os.ReadFile(e.log)
		return strings.Contains(string(b), "Go is not installed")
	})
	if _, err := os.Stat(filepath.Join(e.hub.Home(), "rebuild-note.json")); !os.IsNotExist(err) {
		t.Fatal("note left")
	}
}

var errNoGo = errorString("Go is not installed, or not on the server's PATH, so rig-roll cannot be built.")

type errorString string

func (e errorString) Error() string { return string(e) }

// A rebuild set by the Lead drains every team: no new stage starts while
// it waits. Cancelled, or not started, the line goes on at once.
func TestARebuildDrainsTheTeamsAndACancelEndsIt(t *testing.T) {
	u := &fakeUpdater{state: "restarting", err: errNoGo}
	turn := pitest.NewGate(t)
	e := startSelf(t, u, pitest.Rule{Match: "slow", Reply: "ok", Until: turn.File})
	other := e.hub.Factory("other")
	other.SayWith("builder", "slow", "", nil, false)
	wait(t, "busy", func() bool { return len(e.hub.Busy()) > 0 })
	code, msg := e.tool("self", "lead", "hub_rebuild", map[string]any{})
	if code != 200 || !strings.Contains(msg, "No new stage starts in any team") {
		t.Fatalf("lead: %d %s", code, msg)
	}
	for _, id := range []string{"self", "other"} {
		if !e.hub.Factory(id).Draining() {
			t.Fatalf("%s is not drained", id)
		}
	}
	_, b := e.do("GET", "/api/app", "", nil, nil)
	if !strings.Contains(string(b), `"waitingStages":`) || !strings.Contains(string(b), `"waits":"Rebuild`) {
		t.Fatalf("app: %s", b)
	}
	if e.tool("self", "lead", "hub_rebuild", map[string]bool{"cancel": true}); other.Draining() || e.hub.Draining() {
		t.Fatal("the drain outlived the cancel")
	}
	// A rebuild that cannot start ends the drain too.
	turn.Open()
	e.tool("self", "lead", "hub_rebuild", map[string]any{})
	wait(t, "the Lead was told", func() bool {
		b, _ := os.ReadFile(e.log)
		return strings.Contains(string(b), "Go is not installed")
	})
	if other.Draining() || e.hub.Draining() {
		t.Fatal("the drain outlived a rebuild that did not start")
	}
}

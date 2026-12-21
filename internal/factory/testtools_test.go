package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/testhub"
)

// The extra tools answer only the roles whose spec gives them, and only
// while the owner has them switched on.
func TestExtraToolsAnswerOnlyTheirRoles(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "builder", "worker.md"),
		[]byte("---\nworkerRole: implement\nx-rig-roll:\n  extras: [browser, git]\n---\n## Role\n\nYou build.\n"), 0o644)
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	if _, err := f.TestHub("analyst", "status"); err == nil || !strings.Contains(err.Error(), "does not have the tool testhub") {
		t.Fatalf("the analyst got the test hub: %v", err)
	}
	if _, err := f.GitView("analyst", "status", "", ""); err == nil {
		t.Fatal("the analyst got git_view")
	}
	if s, err := f.TestHub("builder", "status"); err != nil || !strings.Contains(s, "No test hub runs") {
		t.Fatalf("builder status: %q %v", s, err)
	}
	if _, err := f.Browser("builder", testhub.Call{Action: "open"}); err == nil || !strings.Contains(err.Error(), "Start the test hub first") {
		t.Fatalf("the browser opened with no test hub: %v", err)
	}
	if _, err := f.TestHub("builder", "start"); err == nil || !strings.Contains(err.Error(), "not a rig-roll checkout") {
		t.Fatalf("a test hub started outside rig-roll: %v", err)
	}
	if _, err := f.GitView("builder", "status", "../x", ""); err == nil {
		t.Fatal("git_view took a path outside the folder")
	}
	if _, err := f.GitView("builder", "rm", "", ""); err == nil {
		t.Fatal("git_view ran another verb")
	}
	off := []string{"git_view"}
	if err := f.PatchMember("builder", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.GitView("builder", "status", "", ""); err == nil {
		t.Fatal("git_view answered while switched off")
	}
}

// The owner may let the browser open more addresses, but only on this
// computer.
func TestBrowserAllowTakesOnlyLocalAddresses(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	bad := []string{"https://example.com"}
	if err := f.PatchConfig(ConfigPatch{BrowserAllow: &bad}); err == nil {
		t.Fatal("another host was allowed")
	}
	good := []string{"http://localhost:3000/app"}
	if err := f.PatchConfig(ConfigPatch{BrowserAllow: &good}); err != nil {
		t.Fatal(err)
	}
	if got := f.Config().BrowserAllow; len(got) != 1 || got[0] != "http://localhost:3000" {
		t.Fatalf("allowed: %v", got)
	}
}

// While one copy's test hub builds, the team's other calls do not wait for
// it: another copy's status and browser lookups, the same copy's status,
// and a stop when its Pi ends. A hub that comes up after its copy was
// stopped is stopped at once.
func TestATestHubStartHoldsNoOneElse(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	for _, w := range []string{"analyst", "builder"} {
		os.WriteFile(filepath.Join(DefDir(dir), "workers", w, "worker.md"),
			[]byte("---\nworkerRole: custom\nx-rig-roll:\n  extras: [browser]\n---\n## Role\n\nYou work.\n"), 0o644)
	}
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	release := make(chan struct{})
	started := make(chan struct{}, 4)
	var made []*testhub.Hub
	old := startTestHub
	startTestHub = func(work, home string) (*testhub.Hub, error) {
		started <- struct{}{}
		<-release
		h := testhub.Fake("http://127.0.0.1:1")
		made = append(made, h)
		return h, nil
	}
	t.Cleanup(func() { startTestHub = old })

	type answer struct {
		s   string
		err error
	}
	first := make(chan answer, 1)
	go func() { s, err := f.TestHub("builder", "start"); first <- answer{s, err} }()
	<-started

	quick := func(what string, do func()) {
		t.Helper()
		done := make(chan struct{})
		go func() { do(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s waited for another copy's test hub to start", what)
		}
	}
	quick("another copy's status", func() {
		if s, err := f.TestHub("analyst", "status"); err != nil || !strings.Contains(s, "No test hub runs") {
			t.Errorf("analyst status: %q %v", s, err)
		}
	})
	quick("the same copy's status", func() {
		if s, err := f.TestHub("builder", "status"); err != nil || !strings.Contains(s, "starting") {
			t.Errorf("builder status while starting: %q %v", s, err)
		}
	})
	quick("a second start", func() {
		if s, err := f.TestHub("builder", "start"); err != nil || !strings.Contains(s, "starting") {
			t.Errorf("a second start: %q %v", s, err)
		}
	})
	quick("a browser lookup", func() {
		if _, err := f.Browser("analyst", testhub.Call{Action: "open"}); err == nil {
			t.Error("the analyst's browser opened with no test hub")
		}
	})
	b1, _, err := f.toolMember("builder", "testhub")
	if err != nil {
		t.Fatal(err)
	}
	quick("a stop when the Pi ends", func() { f.stopTestHub(b1) })

	close(release)
	a := <-first
	if a.err == nil || !strings.Contains(a.err.Error(), "stopped while it was starting") {
		t.Fatalf("a start after the stop: %q %v", a.s, a.err)
	}
	if len(made) != 1 || made[0].Alive() {
		t.Fatal("the test hub that came up after the stop still runs")
	}
	if s, _ := f.TestHub("builder", "status"); !strings.Contains(s, "No test hub runs") {
		t.Fatalf("status after the stop: %q", s)
	}
}

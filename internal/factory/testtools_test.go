package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

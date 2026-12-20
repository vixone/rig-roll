package factory

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// With Add member gone, a new role gets into a team through the team's spec
// file: a folder under workers/ is picked up when the factory starts again.
func TestRoleAddedToTheSpecFileJoinsAfterRestart(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(f.MemberNames(), "tester") {
		t.Fatal("tester is in the team before it was added")
	}
	f.Close()

	w := filepath.Join(DefDir(dir), "workers", "tester")
	os.MkdirAll(w, 0o755)
	os.WriteFile(filepath.Join(w, "worker.md"), []byte("---\nworkerRole: verify\n---\n## Role\n\nYou are tester.\n"), 0o644)

	f = open(t, dir)
	if !slices.Contains(f.MemberNames(), "tester") {
		t.Fatalf("the new role is not in the team after a restart: %v", f.MemberNames())
	}
	if f.Def().Workers["tester"] == nil {
		t.Fatal("the new role is not in the definition")
	}
	f.Say("tester", "Run the tests", "")
	waitFor(t, "answer", func() bool { return lastText(f, "tester") == "Done: Run the tests" })
}

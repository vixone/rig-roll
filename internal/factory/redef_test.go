package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// sourceDef writes factory/ in the project: the same team as the live one,
// with extras and other bounds for the builder.
func sourceDef(t *testing.T, dir string) string {
	t.Helper()
	src := filepath.Join(dir, "factory")
	if err := os.CopyFS(src, os.DirFS(DefDir(dir))); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(src, "workers", "builder", "worker.md"), []byte("---\nworkerRole: implement\nx-rig-roll:\n  extras: [browser, checks, git]\n  scale:\n    lowest: 1\n    highest: 3\n---\n## Role\n\nThe source's builder.\n"), 0o644)
	return src
}

func TestAnUpdateGivesToolsAtTheNextStartAndCutsNoWork(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement:1:2")
	pitest.Use(t, pitest.Rule{Match: `Stage "understand"`, Reply: "slow", DelayMs: 60000, Once: true})
	sourceDef(t, dir)
	f := open(t, dir)
	f.Say("lead", "Long job", "")
	waitFor(t, "analyst working", func() bool { return f.Member("analyst").Busy() })
	an := f.Member("analyst")
	an.mu.Lock()
	proc := an.proc
	an.mu.Unlock()

	pre, err := f.DefinitionPreview("", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pre, "+   extras: [browser, checks, git]") || !strings.Contains(pre, "Builder gets") {
		t.Fatalf("preview:\n%s", pre)
	}
	if extOf(f.Def().Workers["builder"]).Extras != nil {
		t.Fatal("the preview changed the definition")
	}

	out, err := f.DefinitionUpdate("", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Updated Builder", "Builder gets testhub, browser, run_checks, git_view", "next start", "Nothing that is working was restarted", "factory-backups", "The Lead gets no browser"} {
		if !strings.Contains(out, want) {
			t.Errorf("result lacks %q:\n%s", want, out)
		}
	}
	w := f.Def().Workers["builder"]
	if got := extOf(w).Extras; strings.Join(got, ",") != "browser,checks,git" {
		t.Errorf("extras = %v", got)
	}
	if w.Lowest != 1 || w.Highest != 2 {
		t.Errorf("the owner's bounds were not kept: %d..%d", w.Lowest, w.Highest)
	}
	if !strings.Contains(w.Prompt, "You are builder.") {
		t.Errorf("the owner's prompt was not kept: %q", w.Prompt)
	}
	an.mu.Lock()
	same, restart := an.proc == proc, an.needRestart
	an.mu.Unlock()
	if !same || !restart || !an.Busy() {
		t.Errorf("the working analyst: same proc %v, marked to restart %v, busy %v", same, restart, an.Busy())
	}

	again, err := f.DefinitionUpdate("", false)
	if err != nil || !strings.HasPrefix(again, "Already up to date") {
		t.Errorf("second update: %q %v", again, err)
	}

	undo, err := f.DefinitionUndo()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(undo, "workers/builder/worker.md") {
		t.Errorf("undo: %s", undo)
	}
	if extOf(f.Def().Workers["builder"]).Extras != nil {
		t.Error("undo did not take the extras away")
	}
	if _, err := f.DefinitionUndo(); err == nil || !strings.Contains(err.Error(), "no update to undo") {
		t.Errorf("second undo: %v", err)
	}
}

func TestABrokenSourceFolderChangesNothing(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	src := sourceDef(t, dir)
	os.WriteFile(filepath.Join(src, "workers", "builder", "worker.md"), []byte("no front matter\n"), 0o644)
	f := open(t, dir)
	before, _ := os.ReadFile(filepath.Join(DefDir(dir), "workers", "builder", "worker.md"))
	_, err := f.DefinitionUpdate("factory", false)
	if err == nil || !strings.Contains(err.Error(), "Nothing was changed.") || !strings.Contains(err.Error(), "workers/builder/worker.md") {
		t.Fatalf("err = %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(DefDir(dir), "workers", "builder", "worker.md"))
	if string(after) != string(before) {
		t.Error("the live file changed")
	}
	if _, err := os.Stat(DefBackups(dir)); !os.IsNotExist(err) {
		t.Error("a backup was made")
	}
	if _, err := f.DefinitionPreview("nowhere", false); err == nil || !strings.Contains(err.Error(), "no factory.yaml") {
		t.Errorf("a folder with no definition: %v", err)
	}
}

func TestNoSourceFolderAsksForOne(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	f := open(t, dir)
	if _, err := f.DefinitionPreview("", false); err == nil || !strings.Contains(err.Error(), "Name the folder") {
		t.Errorf("err = %v", err)
	}
}

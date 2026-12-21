package ofs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// twoDefs makes a source folder (a copy of the repository's factory/) and a
// live one like the owner's: no extras, the owner's own bounds and prompt.
func twoDefs(t *testing.T) (src, live, backups string) {
	t.Helper()
	dir := t.TempDir()
	src = filepath.Join(dir, "src")
	live = filepath.Join(dir, "live")
	backups = filepath.Join(dir, "backups")
	for _, d := range []string{src, live} {
		if err := os.CopyFS(d, os.DirFS("../../factory")); err != nil {
			t.Fatal(err)
		}
	}
	write(t, live, "workers/builder/worker.md", "---\nworkerRole: implement\nx-rig-roll:\n  scale:\n    lowest: 2\n    highest: 4\n---\n## Role\n\nMy own builder words.\n")
	write(t, live, "workers/analyst/worker.md", "---\nworkerRole: spec\nx-rig-roll:\n  tools: [read, grep, find, ls, write, edit]\n---\n## Role\n\nThe analyst.\n")
	return
}

func write(t *testing.T, root, rel, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, rel), []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAnUpdateAddsTheExtrasAndKeepsTheOwnersChanges(t *testing.T) {
	src, live, backups := twoDefs(t)
	before := read(t, live, "workers/builder/worker.md")
	p, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	text := p.Text()
	for _, want := range []string{"+   extras: [browser, checks, git, web]", "Builder (workers/builder/worker.md)", "yours is kept"} {
		if !strings.Contains(text, want) {
			t.Errorf("preview lacks %q:\n%s", want, text)
		}
	}
	if _, b, _ := strings.Cut(text, "Builder ("); strings.Contains(b, "lowest") || strings.Contains(b, "highest") {
		t.Errorf("preview changes the owner's bounds:\n%s", text)
	}
	if read(t, live, "workers/builder/worker.md") != before {
		t.Fatal("the preview wrote")
	}
	if _, err := TryUpdate(p); err != nil {
		t.Fatal(err)
	}
	dir, err := WriteUpdate(p, backups)
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, live, "workers/builder/worker.md")
	for _, want := range []string{"extras: [browser, checks, git, web]", "lowest: 2", "highest: 4", "My own builder words."} {
		if !strings.Contains(got, want) {
			t.Errorf("builder lacks %q:\n%s", want, got)
		}
	}
	if !strings.Contains(read(t, live, "workers/analyst/worker.md"), "extras: [git, web]") {
		t.Error("analyst did not get git and web")
	}
	def, err := Load(live)
	if err != nil {
		t.Fatal(err)
	}
	if w := def.Workers["builder"]; w.Lowest != 2 || w.Highest != 4 {
		t.Errorf("bounds %d..%d, want 2..4", w.Lowest, w.Highest)
	}
	if read(t, dir, "workers/builder/worker.md") != before {
		t.Error("the backup does not hold the old file")
	}
	again, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Files) != 0 || !strings.HasPrefix(again.Text(), "Already up to date") {
		t.Errorf("second run:\n%s", again.Text())
	}
}

func TestAnUpdateCanTakeThePromptsToo(t *testing.T) {
	src, live, _ := twoDefs(t)
	p, err := PlanUpdate(src, live, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Text(), "- My own builder words.") || strings.Contains(p.Text(), "yours is kept") {
		t.Errorf("preview:\n%s", p.Text())
	}
}

func TestABrokenSourceChangesNothing(t *testing.T) {
	src, live, backups := twoDefs(t)
	write(t, src, "workers/builder/worker.md", "---\nworkerRole: implement\nx-rig-roll:\n  scale:\n    lowest: 3\n    highest: 1\n---\nx\n")
	before := read(t, live, "workers/builder/worker.md")
	_, err := PlanUpdate(src, live, false)
	if err == nil || !strings.Contains(err.Error(), "highest must be at least lowest") || !strings.Contains(err.Error(), NothingChanged) {
		t.Fatalf("err = %v", err)
	}
	if read(t, live, "workers/builder/worker.md") != before {
		t.Error("the live file changed")
	}
	if _, err := os.Stat(backups); !os.IsNotExist(err) {
		t.Error("a backup was made")
	}
}

func TestAMergeThatWouldNotLoadChangesNothing(t *testing.T) {
	src, live, _ := twoDefs(t)
	// The source is fine, but the live bounds put into the source's front
	// matter make a worker the loader refuses.
	write(t, live, "workers/reviewer/worker.md", "---\nworkerRole: review\nx-rig-roll:\n  scale: 7\n---\nr\n")
	if _, err := Load(live); err == nil {
		t.Skip("the loader accepts scale: 7")
	}
	_, err := PlanUpdate(src, live, false)
	if err == nil || !strings.Contains(err.Error(), NothingChanged) {
		t.Fatalf("err = %v", err)
	}
}

func TestTryUpdateRefusesADefinitionThatWouldNotLoad(t *testing.T) {
	src, live, backups := twoDefs(t)
	p, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	p.Files[0].New = []byte("---\nworkerRole: nonsense-role\n---\n")
	before := read(t, live, p.Files[0].Path)
	if _, err := TryUpdate(p); err == nil || !strings.Contains(err.Error(), NothingChanged) {
		t.Fatalf("err = %v", err)
	}
	if read(t, live, p.Files[0].Path) != before {
		t.Error("the live file changed")
	}
	if _, err := os.Stat(backups); !os.IsNotExist(err) {
		t.Error("a backup was made")
	}
}

func TestUndoPutsTheOldFilesBack(t *testing.T) {
	src, live, backups := twoDefs(t)
	if _, _, err := UndoUpdate(live, backups); err == nil || !strings.Contains(err.Error(), "There is no update to undo") {
		t.Fatalf("undo with no backup: %v", err)
	}
	before := map[string]string{}
	for _, w := range []string{"builder", "analyst", "reviewer", "lead"} {
		before[w] = read(t, live, "workers/"+w+"/worker.md")
	}
	p, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteUpdate(p, backups); err != nil {
		t.Fatal(err)
	}
	if _, m, err := UndoUpdate(live, backups); err != nil || len(m.Files) == 0 {
		t.Fatalf("undo: %v %v", m, err)
	}
	for w, b := range before {
		if got := read(t, live, "workers/"+w+"/worker.md"); got != b {
			t.Errorf("%s not restored:\n%s", w, got)
		}
	}
	if _, _, err := UndoUpdate(live, backups); err == nil {
		t.Error("the same update was undone twice")
	}
}

func TestAWriteRefusesAFileChangedSinceThePlan(t *testing.T) {
	src, live, backups := twoDefs(t)
	p, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	write(t, live, "workers/builder/worker.md", "---\nworkerRole: implement\n---\nchanged meanwhile\n")
	if _, err := WriteUpdate(p, backups); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(read(t, live, "workers/builder/worker.md"), "changed meanwhile") {
		t.Error("the file was overwritten")
	}
}

func TestTheDefinitionItselfIsNotASource(t *testing.T) {
	_, live, _ := twoDefs(t)
	if _, err := PlanUpdate(live, live, false); err == nil || !strings.Contains(err.Error(), "own definition") {
		t.Fatalf("err = %v", err)
	}
}

func TestDiffLines(t *testing.T) {
	got := strings.Join(diffLines("a\nb\nc\n", "a\nx\nc\nd\n"), "|")
	if got != "- b|+ x|+ d" {
		t.Errorf("diff = %q", got)
	}
}

package hub

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

// newFolderHub is a hub, and the spec folder a team can be made from.
func newFolderHub(t *testing.T, rules ...pitest.Rule) (*Hub, string) {
	t.Helper()
	src := factory.DefDir(defined(t, true)) // also skips without git and isolates its config
	pitest.Use(t, rules...)
	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h, src
}

func TestCreateMakesTwoMissingFoldersAndATaskGetsItsWorktree(t *testing.T) {
	h, src := newFolderHub(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 60000})
	project := filepath.Join(t.TempDir(), "code", "rust-app")
	if dir, isNew, err := Folder(project); err != nil || !isNew || dir != project {
		t.Fatalf("Folder: %q %v %v", dir, isNew, err)
	}
	if there(filepath.Dir(project)) {
		t.Fatal("asking about a folder made it")
	}
	made, err := h.Create(CreateRequest{Name: "Rust", Project: project, SpecDir: src})
	if err != nil {
		t.Fatal(err)
	}
	if got := gitOut(t, project, "rev-parse", "--show-toplevel"); !worktree.SamePath(strings.TrimSpace(got), project) {
		t.Fatalf("not a repository of its own: %s", got)
	}
	if got := gitOut(t, project, "log", "--format=%s"); strings.TrimSpace(got) != "Start the project" {
		t.Fatalf("commits: %q", got)
	}
	f := h.Factory(made.ID)
	f.Say("lead", "Build the parser", "")
	// The worktree's .git file is there before git has set its branch, so wait
	// for the list itself. The command may fail while git is still at work.
	var list []byte
	defer func() {
		if t.Failed() {
			t.Logf("last worktree list:\n%s", list)
		}
	}()
	waitFor(t, "the task's own worktree", func() bool {
		cmd := exec.Command("git", "worktree", "list")
		cmd.Dir, cmd.Env = project, worktree.Env()
		list, _ = cmd.CombinedOutput()
		return strings.Contains(string(list), "rig-roll/T-1")
	})
}

func TestAFailedCreateRemovesOnlyWhatItMade(t *testing.T) {
	h, src := newFolderHub(t)
	// The registry cannot be written where a folder sits in its place.
	reg := filepath.Join(h.Home(), "registry.json")
	os.MkdirAll(reg, 0o755)
	base := t.TempDir()
	os.WriteFile(filepath.Join(base, "mine.txt"), []byte("mine"), 0o644)
	out, err := h.Create(CreateRequest{Name: "Rust", Project: filepath.Join(base, "code", "rust"), SpecDir: src})
	if err == nil || out != nil {
		t.Fatalf("%+v %v", out, err)
	}
	if there(filepath.Join(base, "code")) || !there(filepath.Join(base, "mine.txt")) {
		t.Fatal("the folders it made are left, or more was removed")
	}
	if len(h.Entries()) != 0 || h.Factory("rust") != nil {
		t.Fatal("the factory is still listed")
	}
	// A folder that was there keeps today's behaviour, and no git.
	old := t.TempDir()
	h.Create(CreateRequest{Name: "Old", Project: old, SpecDir: src})
	if !there(old) || there(filepath.Join(old, ".git")) {
		t.Fatal("a folder that was there was changed")
	}
}

func TestUndoingANewFolderKeepsWhatIsNotRigRolls(t *testing.T) {
	newFolderHub(t)
	base := t.TempDir()
	project := filepath.Join(base, "a", "b")
	_, undo, err := makeFolder(project)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(project, "notes.txt"), []byte("the owner's"), 0o644)
	undo()
	if !there(filepath.Join(project, "notes.txt")) || !there(filepath.Join(project, ".git")) {
		t.Fatal("a folder with something else in it was emptied")
	}
}

func TestAFolderThatWasThereGetsNoGit(t *testing.T) {
	h, src := newFolderHub(t)
	dir := t.TempDir()
	if _, err := h.Create(CreateRequest{Name: "Plain", Project: dir, SpecDir: src}); err != nil {
		t.Fatal(err)
	}
	if there(filepath.Join(dir, ".git")) || worktree.IsRepo(dir) {
		t.Fatal("rig-roll made a repository in a folder that was there")
	}
}

func TestAFolderThatCannotBeUsed(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, nil, 0o644)
	for p, want := range map[string]string{
		"":                               "Name the project folder",
		"code/x":                         "not a full path",
		file:                             "is a file",
		filepath.Join(file, "below", ""): "is a file",
	} {
		if _, _, err := Folder(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Folder(%q) = %v, want %q", p, err, want)
		}
	}
	home, _ := os.UserHomeDir()
	if dir, _, err := Folder("~/x-not-there"); err != nil || dir != filepath.Join(home, "x-not-there") {
		t.Errorf("~: %q %v", dir, err)
	}
}

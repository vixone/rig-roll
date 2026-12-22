package hub

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir, cmd.Env = dir, worktree.Env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// piProcs counts the running processes that name dir: a member's Pi has its
// session folder on its command line.
func piProcs(t *testing.T, dir string) int {
	t.Helper()
	out, err := exec.Command("ps", "-axww", "-o", "args").Output()
	if err != nil {
		t.Skip("ps is not here")
	}
	return strings.Count(string(out), "--session-dir "+dir)
}

func there(p string) bool { _, err := os.Lstat(p); return err == nil }

func has(h *Hub, id string) bool {
	for _, e := range h.Entries() {
		if e.ID == id {
			return true
		}
	}
	return false
}

func TestRemovingAnIdleFactoryKeepsItsFilesAndItCanComeBack(t *testing.T) {
	h, a, _ := twoFactories(t, false)
	link(t, h, "a", "b", false)
	link(t, h, "b", "a", false)
	a.Say("lead", "Build the parser", "")
	waitFor(t, "done", func() bool { return item(t, a, "T-1").Result != nil })
	r, err := h.RemovalPreview("a")
	if err != nil || r.Name != "A" || r.Folder != filepath.Join(a.Project, ".rig-roll") || r.Refused != "" || len(r.Links) != 2 || r.Links[0] != (RemovalLink{"A", "B"}) {
		t.Fatalf("preview %+v %v", r, err)
	}
	if err := h.Remove("a"); err != nil {
		t.Fatal(err)
	}
	if has(h, "a") || h.Factory("a") != nil || len(h.links) != 0 || piProcs(t, a.Dir()) != 0 {
		t.Fatalf("left behind: entry %v, links %v, pi %d", has(h, "a"), h.links, piProcs(t, a.Dir()))
	}
	if !there(filepath.Join(a.Dir(), "items", "T-1.json")) {
		t.Fatal("the task's file is gone")
	}
	c, err := h.Create(CreateRequest{Name: "Again", Project: a.Project})
	if err != nil || !c.Reused {
		t.Fatalf("create %+v %v", c, err)
	}
	if it, ok := h.Factory(c.ID).Item("T-1"); !ok || it.Result == nil {
		t.Fatal("the new factory does not have the old one's task")
	}
}

func TestRemovingWithFilesWhileAStageRuns(t *testing.T) {
	h, a, b := twoFactories(t, true)
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 60000, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	link(t, h, "a", "b", false)
	os.WriteFile(filepath.Join(a.Project, "mine.txt"), []byte("mine"), 0o644)
	a.Say("lead", "Build the parser", "")
	work := filepath.Join(a.Dir(), "tasks", "T-1")
	waitFor(t, "the stage", func() bool {
		return len(a.RunningTasks()) == 1 && there(filepath.Join(work, ".git")) && piProcs(t, a.Dir()) > 0
	})
	// A worktree of the owner's whose disk is not there now, and a folder
	// without write permission, as Go's module cache makes them.
	other := filepath.Join(t.TempDir(), "other")
	gitOut(t, a.Project, "worktree", "add", "-q", "-b", "mine", other)
	os.RemoveAll(other)
	ro := filepath.Join(a.Dir(), "scratch", "mod")
	os.MkdirAll(ro, 0o755)
	os.WriteFile(filepath.Join(ro, "x"), nil, 0o444)
	os.Chmod(ro, 0o555)
	os.WriteFile(filepath.Join(work, "half.txt"), []byte("half"), 0o644)
	branches := gitOut(t, a.Project, "branch", "--list", "--format=%(refname) %(objectname)")

	r, err := h.RemovalPreview("a")
	if err != nil || len(r.Running) != 1 || r.Running[0].ID != "T-1" || len(r.Unsaved) != 1 || r.Unsaved[0].ID != "T-1" || r.Unsaved[0].Title == "" || r.Unsaved[0].Files == 0 {
		t.Fatalf("preview %+v %v", r, err)
	}
	if err := h.RemoveWithFiles("a"); err != nil {
		t.Fatal(err)
	}
	if n := piProcs(t, a.Dir()); n != 0 {
		t.Errorf("%d Pi processes are left", n)
	}
	if has(h, "a") || len(h.Links()) != 0 || there(a.Dir()) {
		t.Error("the factory, a link or its folder is left")
	}
	if got, _ := os.ReadFile(filepath.Join(a.Project, "mine.txt")); string(got) != "mine" {
		t.Error("the project's own file changed")
	}
	if got := gitOut(t, a.Project, "branch", "--list", "--format=%(refname) %(objectname)"); got != branches || !strings.Contains(got, "rig-roll/T-1") {
		t.Errorf("branches were\n%snow\n%s", branches, got)
	}
	if got := gitOut(t, a.Project, "worktree", "list", "--porcelain"); strings.Contains(got, ".rig-roll") || !strings.Contains(got, "other") {
		t.Errorf("git's worktrees now:\n%s", got)
	}
	if !has(h, "b") || !there(filepath.Join(b.Dir(), "factory", "factory.yaml")) || !there(b.WorkDir()) {
		t.Error("the other factory was touched")
	}
}

func TestRemovingAFactoryThatCannotStart(t *testing.T) {
	for _, files := range []bool{false, true} {
		h, a, _ := twoFactories(t, true)
		link(t, h, "a", "b", true)
		h.Close()
		os.WriteFile(filepath.Join(a.Dir(), "state.json"), []byte("{broken"), 0o644)
		h = reopen(t, h.opt.Home)
		h.Start()
		if h.Factory("a") != nil {
			t.Fatal("the broken factory started")
		}
		r, err := h.RemovalPreview("a")
		if err != nil || r.Name != "A" || len(r.Links) != 1 || len(r.Running) != 0 {
			t.Fatalf("preview %+v %v", r, err)
		}
		do := h.Remove
		if files {
			do = h.RemoveWithFiles
		}
		if err := do("a"); err != nil {
			t.Fatal(err)
		}
		if has(h, "a") || len(h.Links()) != 0 || there(a.Dir()) == files {
			t.Fatalf("files %v: entry %v, links %v, folder there %v", files, has(h, "a"), h.Links(), there(a.Dir()))
		}
		if list := gitOut(t, a.Project, "worktree", "list"); strings.Contains(list, ".rig-roll") == files {
			t.Fatalf("files %v: %s", files, list)
		}
	}
}

// Nothing changes when the folder must not be deleted: the factory stays
// and runs on.
func refused(t *testing.T, h *Hub, id, why string) {
	t.Helper()
	r, err := h.RemovalPreview(id)
	if err != nil || !strings.Contains(r.Refused, why) {
		t.Fatalf("preview %+v %v, want %q", r, err, why)
	}
	var re *RefusedError
	if err := h.RemoveWithFiles(id); !errors.As(err, &re) || !strings.Contains(err.Error(), why) {
		t.Fatalf("got %v, want %q", err, why)
	}
	if !has(h, id) {
		t.Fatal("the factory was removed all the same")
	}
}

func TestASymlinkedTeamFolderIsNeverDeleted(t *testing.T) {
	h, a, _ := twoFactories(t, false)
	real := filepath.Join(t.TempDir(), "team")
	if err := os.Rename(a.Dir(), real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, a.Dir()); err != nil {
		t.Skip(err)
	}
	refused(t, h, "a", "is a link to another folder")
	if h.Factory("a") == nil || !there(filepath.Join(real, "factory", "factory.yaml")) {
		t.Fatal("the factory stopped or its files went")
	}
	if err := h.Remove("a"); err != nil || has(h, "a") || !there(filepath.Join(real, "factory")) {
		t.Fatalf("remove without files: %v", err)
	}
}

func TestATeamFolderHoldingOthersIsNotDeleted(t *testing.T) {
	h, a, b := twoFactories(t, false)
	inner := filepath.Join(a.Dir(), "inner")
	os.MkdirAll(inner, 0o755)
	h.mu.Lock()
	h.reg[1].Project = inner
	h.mu.Unlock()
	refused(t, h, "a", `The factory "B" works in `+inner)
	h.mu.Lock()
	h.reg[1].Project = b.Project
	home := h.opt.Home
	h.opt.Home = filepath.Join(a.Dir(), "home")
	os.MkdirAll(h.opt.Home, 0o755)
	h.mu.Unlock()
	refused(t, h, "a", "also holds rig-roll's own files")
	h.mu.Lock()
	h.opt.Home = home
	h.mu.Unlock()
}

func TestAFolderThatCannotAllBeDeletedIsNamed(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root deletes it all the same")
	}
	h, a, _ := twoFactories(t, false)
	os.Chmod(a.Project, 0o555)
	t.Cleanup(func() { os.Chmod(a.Project, 0o755) })
	err := h.RemoveWithFiles("a")
	var left *LeftError
	if !errors.As(err, &left) || left.Folder != a.Dir() || !strings.Contains(err.Error(), "What is left is in "+a.Dir()) {
		t.Fatalf("got %v", err)
	}
	if has(h, "a") {
		t.Fatal("the factory is still registered")
	}
}

func TestARegistryThatCannotBeWrittenChangesNothing(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes it all the same")
	}
	h, a, _ := twoFactories(t, false)
	link(t, h, "a", "b", true)
	os.Chmod(h.opt.Home, 0o555)
	t.Cleanup(func() { os.Chmod(h.opt.Home, 0o755) })
	if err := h.RemoveWithFiles("a"); err == nil {
		t.Fatal("no error")
	}
	if !has(h, "a") || h.Factory("a") != a || len(h.Links()) != 1 || !there(a.Dir()) {
		t.Fatal("something changed")
	}
}

func TestNoFactoryIsMadeWhileTheOldOneIsRemoved(t *testing.T) {
	h, a, _ := twoFactories(t, false)
	_, f, _, err := h.drop("a", true) // removed, not stopped yet
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(CreateRequest{Name: "New", Project: a.Project}); err == nil || !strings.Contains(err.Error(), "still being removed") {
		t.Fatalf("got %v", err)
	}
	f.Close()
	h.mu.Lock()
	delete(h.removing, a.Project)
	h.mu.Unlock()
	h.removals.Done()
	if _, err := h.Create(CreateRequest{Name: "New", Project: a.Project}); err != nil {
		t.Fatal(err)
	}
}

func TestRemovingAnUnknownFactory(t *testing.T) {
	h, _ := newHub(t, "a")
	for _, id := range []string{"zzz", "../a", ""} {
		if err := h.RemoveWithFiles(id); err == nil || !strings.Contains(err.Error(), "There is no factory") {
			t.Errorf("%q: %v", id, err)
		}
	}
	if _, err := h.RemovalPreview("zzz"); err == nil {
		t.Error("a preview of no factory")
	}
}

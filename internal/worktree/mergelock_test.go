package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Git 2.39 (the Docker image) and 2.43 (Ubuntu 24.04) with a held
// index.lock write MERGE_HEAD, change nothing else and cannot run
// merge --abort either. A git in front of the real one does the same.
func TestAMergeGitCannotAbortLeavesNoMergeBehind(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in git is a shell script")
	}
	project, work := newFactory(t)
	branchWith(t, work, "rig-roll/a", "new.txt", "member\n")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := `#!/bin/sh
case " $* " in
*" merge --abort "*) echo "Unable to write index." >&2; exit 128 ;;
*" merge --no-ff "*) "` + real + `" rev-parse rig-roll/a > .git/MERGE_HEAD; echo "Unable to write index." >&2; exit 128 ;;
esac
exec "` + real + `" "$@"
`
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	// The owner's own uncommitted change stays, and does not stop the clean-up.
	write(t, filepath.Join(project, "README.md"), "owner's unsaved\n")

	err = Merge(project, "rig-roll/a")
	if err == nil || !strings.Contains(err.Error(), "Nothing was changed") || !strings.Contains(err.Error(), "Unable to write index") {
		t.Fatalf("Merge = %v", err)
	}
	if merging(project) {
		t.Fatal("the checkout is left mid-merge")
	}
	if got, _ := os.ReadFile(filepath.Join(project, "README.md")); string(got) != "owner's unsaved\n" {
		t.Fatalf("README.md = %q", got)
	}
}

package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"rigroll/internal/gittest"
)

// standInGit puts a shell script in front of git. body runs first, with
// $git the real one and $here a folder of its own.
func standInGit(t *testing.T, body string) (here string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in git is a shell script")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	here = t.TempDir()
	script := "#!/bin/sh\ngit=\"" + real + "\"\nhere=\"" + here + "\"\n" + body + "\nexec \"$git\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(here, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", here+string(os.PathListSeparator)+os.Getenv("PATH"))
	return here
}

func TestWorktreeCommandsOfOneRepositoryTakeTurns(t *testing.T) {
	project, work := newFactory(t)
	snap, err := Snapshot(work)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(project, ".rig-roll")
	gone := filepath.Join(root, "gone")
	if err := Ensure(project, gone); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	here := standInGit(t, `if [ "$1" = worktree ]; then
	if mkdir "$here/busy" 2>/dev/null; then
		sleep 0.05
		"$git" "$@"; s=$?
		rmdir "$here/busy"
		exit $s
	fi
	echo "$*" >>"$here/overlaps"
fi`)

	task := filepath.Join(root, "tasks", "T-1")
	restored := filepath.Join(root, "restored")
	var all sync.WaitGroup
	for _, do := range []func() error{
		func() error {
			if err := AddTask(project, task, "rig-roll/T-1-x", "main"); err != nil {
				return err
			}
			return RemoveTask(project, task, "")
		},
		// A team whose project folder is a worktree of the same repository.
		func() error { return Ensure(work, filepath.Join(root, "check")) },
		func() error {
			if err := AddSnap(project, restored, snap); err != nil {
				return err
			}
			RemoveSnap(project, restored)
			return nil
		},
		func() error { return Forget(project, []string{gone}) },
	} {
		all.Go(func() {
			if err := do(); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	// A record another prune has dropped already is not a failure.
	if err := Forget(project, []string{gone}); err != nil {
		t.Error(err)
	}
	if said, err := os.ReadFile(filepath.Join(here, "overlaps")); err == nil {
		t.Errorf("run beside another worktree command:\n%s", said)
	}
}

// halfRecord leaves the record of a worktree as git worktree add has it for a
// moment: its commondir file is there with nothing in it yet. written
// finishes it.
func halfRecord(t *testing.T, project string) (written func()) {
	t.Helper()
	record := filepath.Join(project, ".git", "worktrees", "outside")
	write(t, filepath.Join(record, "locked"), "initializing\n")
	write(t, filepath.Join(record, "gitdir"), filepath.ToSlash(filepath.Join(t.TempDir(), ".git"))+"\n")
	write(t, filepath.Join(record, "HEAD"), run(t, project, "rev-parse", "HEAD")+"\n")
	write(t, filepath.Join(record, "commondir"), "")
	return func() {
		if err := os.WriteFile(filepath.Join(record, "commondir"), []byte("../..\n"), 0o644); err != nil {
			t.Error(err)
		}
	}
}

// whileHalfWritten runs do beside a record that is finished a moment later.
func whileHalfWritten(t *testing.T, project string, do func() error) {
	t.Helper()
	written := halfRecord(t, project)
	done := make(chan struct{})
	timer := time.AfterFunc(200*time.Millisecond, func() { written(); close(done) })
	err := do()
	if !timer.Stop() {
		<-done
	}
	if err != nil {
		t.Error(err)
	}
	if err := os.RemoveAll(filepath.Join(project, ".git", "worktrees", "outside")); err != nil {
		t.Fatal(err)
	}
}

func TestARecordHalfWrittenForAMomentIsGotOver(t *testing.T) {
	project := newRepo(t)
	for _, b := range []string{"old", "merged", "there"} {
		run(t, project, "branch", b)
	}
	root := filepath.Join(project, ".rig-roll")
	work := filepath.Join(root, "work")
	whileHalfWritten(t, project, func() error { return Ensure(project, work) })
	whileHalfWritten(t, project, func() error { return AddTask(project, filepath.Join(root, "tasks", "T-1"), "new", "main") })
	whileHalfWritten(t, project, func() error { return AddTask(project, filepath.Join(root, "tasks", "T-2"), "old", "main") })
	whileHalfWritten(t, project, func() error { return DeleteMerged(project, "merged") })
	whileHalfWritten(t, project, func() error { return Start(work, "there", "main") })
	// git worktree list, which trees asks when the files do not say.
	quick = false
	defer func() { quick = true }()
	whileHalfWritten(t, project, func() error { _, err := trees(project); return err })
}

// git may make the new branch and only then meet the record: the branch is
// then there for the next try, which `add -b` would refuse.
func TestABranchGitMadeBeforeItGaveUpIsCheckedOut(t *testing.T) {
	project := newRepo(t)
	standInGit(t, `if [ "$1 $2 $4" = "worktree add -b" ] && mkdir "$here/once" 2>/dev/null; then
	"$git" branch --no-track "$5" "$8"
	echo "fatal: failed to read .git/worktrees/x/commondir: Success" >&2
	exit 128
fi`)
	dir := filepath.Join(project, ".rig-roll", "tasks", "T-1")
	if err := AddTask(project, dir, "new", "main"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); got != "new" {
		t.Errorf("on %s", got)
	}
}

func TestAFetchGetsOverAHalfWrittenRecord(t *testing.T) {
	project := newRepo(t)
	root := t.TempDir()
	gittest.Bare(t, root, "app.git")
	run(t, project, "push", "-q", filepath.Join(root, "app.git"), "main")
	token := filepath.Join(t.TempDir(), "token")
	write(t, token, "s3cret-token")
	a := address(t, gittest.HTTPS(t, root, "s3cret-token")+"/app.git")
	whileHalfWritten(t, project, func() error {
		_, err := Fetch(context.Background(), project, a, Access{TokenFile: token}, "main")
		return err
	})
}

func shortPatience(t *testing.T, d time.Duration) {
	old := patience
	patience = d
	t.Cleanup(func() { patience = old })
}

func TestARecordThatStaysBrokenIsReportedInGitsWords(t *testing.T) {
	project := newRepo(t)
	run(t, project, "branch", "old")
	halfRecord(t, project)
	shortPatience(t, 300*time.Millisecond)
	for _, branch := range []string{"new", "old"} {
		start := time.Now()
		err := AddTask(project, filepath.Join(project, ".rig-roll", "tasks", "T-1"), branch, "main")
		if err == nil || !strings.Contains(err.Error(), "Git said: ") || !strings.Contains(err.Error(), "worktrees/outside/commondir") {
			t.Errorf("AddTask on %s = %v", branch, err)
		}
		if took := time.Since(start); took < patience || took > 10*time.Second {
			t.Errorf("AddTask on %s gave up after %v", branch, took)
		}
	}
}

func TestARealFailureComesAtOnceInGitsWords(t *testing.T) {
	project, work := newFactory(t)
	other := filepath.Join(project, ".rig-roll", "other")
	run(t, project, "worktree", "add", "-q", "-b", "taken", other, "main")
	used := filepath.Join(project, ".rig-roll", "used")
	write(t, filepath.Join(used, "file"), "in use\n")
	shortPatience(t, time.Minute)
	start := time.Now()

	// The branch is checked out elsewhere.
	if err := Start(work, "taken", "main"); err == nil || !strings.Contains(err.Error(), "Git said: ") || !strings.Contains(err.Error(), "other") {
		t.Errorf("Start = %v", err)
	}
	// The folder is in use.
	head := run(t, project, "rev-parse", "HEAD")
	if err := AddSnap(project, used, Snap{Head: head}); err == nil || !strings.Contains(err.Error(), "Git said: ") || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("AddSnap = %v", err)
	}
	run(t, project, "worktree", "lock", other)
	if err := RemoveTask(project, other, ""); err == nil || !strings.Contains(err.Error(), "Git said: ") || !strings.Contains(err.Error(), "locked") {
		t.Errorf("RemoveTask = %v", err)
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("took %v: these were tried again", took)
	}
}

package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// source makes a tiny rigroll module in git with one commit.
func source(t *testing.T, mainGo string) (dir, first string) {
	t.Helper()
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module rigroll\n\ngo 1.22\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainGo), 0o644)
	run(t, dir, "git", "init", "-q", "-b", "hub")
	run(t, dir, "git", "add", "-A")
	run(t, dir, "git", "commit", "-q", "-m", "one")
	return dir, run(t, dir, "git", "rev-parse", "HEAD")
}

func wait(t *testing.T, u *Updater, state string) Status {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		if st := u.Status(); st.State == state {
			return st
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("never reached %s: %+v", state, u.Status())
	return Status{}
}

func TestStatusCountsNewerCommits(t *testing.T) {
	dir, first := source(t, "package main\n\nfunc main() {}\n")
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\n"), 0o644)
	run(t, dir, "git", "add", "-A")
	run(t, dir, "git", "commit", "-q", "-m", "two")
	u := New(filepath.Join(t.TempDir(), "rig-roll"), filepath.Join(dir, "main.go"), nil)
	u.Running = Build{Revision: first}
	st := u.Status()
	if st.Source != dir || st.Branch != "hub" || st.Newer != 1 || st.Dirty || st.Error != "" {
		t.Fatalf("status %+v", st)
	}
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\n\n// changed\n"), 0o644)
	if !u.Status().Dirty {
		t.Fatal("uncommitted change not seen")
	}
}

func TestUnknownSourceSaysHowToFixIt(t *testing.T) {
	u := New("/x/rig-roll", filepath.Join(t.TempDir(), "main.go"), nil)
	if st := u.Status(); st.Error == "" || !strings.Contains(st.Error, "go build") {
		t.Fatalf("status %+v", st)
	}
	if err := u.Rebuild(); err == nil {
		t.Fatal("rebuilt without a source")
	}
}

func TestRebuildSwapsTheBinaryKeepsThePreviousAndRestarts(t *testing.T) {
	dir, _ := source(t, "package main\n\nfunc main() {}\n")
	exe := filepath.Join(t.TempDir(), "rig-roll")
	os.WriteFile(exe, []byte("old binary"), 0o755)
	restarted := make(chan struct{}, 1)
	u := New(exe, filepath.Join(dir, "main.go"), func() { restarted <- struct{}{} })
	if err := u.Rebuild(); err != nil {
		t.Fatal(err)
	}
	if err := u.Rebuild(); err != ErrBusy {
		t.Fatalf("second build at once: %v", err)
	}
	wait(t, u, "restarting")
	select {
	case <-restarted:
	case <-time.After(5 * time.Second):
		t.Fatal("not restarted")
	}
	if b, _ := os.ReadFile(exe + ".prev"); string(b) != "old binary" {
		t.Fatalf("previous binary not kept: %q", b)
	}
	if b, _ := os.ReadFile(exe); string(b) == "old binary" || len(b) < 1000 {
		t.Fatal("the binary was not replaced")
	}
	if _, err := os.Stat(exe + ".next"); err == nil {
		t.Fatal("the build was left beside it")
	}
}

func TestFailedBuildReplacesNothing(t *testing.T) {
	dir, _ := source(t, "package main\n\nfunc main() { this is not go }\n")
	exe := filepath.Join(t.TempDir(), "rig-roll")
	os.WriteFile(exe, []byte("old binary"), 0o755)
	restarted := false
	u := New(exe, filepath.Join(dir, "main.go"), func() { restarted = true })
	if err := u.Rebuild(); err != nil {
		t.Fatal(err)
	}
	st := wait(t, u, "failed")
	if !strings.Contains(st.Output, "main.go") {
		t.Fatalf("output %q", st.Output)
	}
	if b, _ := os.ReadFile(exe); string(b) != "old binary" || restarted {
		t.Fatal("a failed build replaced the binary or restarted")
	}
	if _, err := os.Stat(exe + ".prev"); err == nil {
		t.Fatal("a failed build touched .prev")
	}
	// A failed build can be tried again.
	if err := u.Rebuild(); err != nil {
		t.Fatal(err)
	}
	wait(t, u, "failed")
}

func TestSourceDirIsOnlyRigRollsCheckout(t *testing.T) {
	dir, _ := source(t, "package main\n\nfunc main() {}\n")
	if got := SourceDir(filepath.Join(dir, "main.go")); got != dir {
		t.Fatalf("got %q", got)
	}
	if got := SourceDir(filepath.Join(t.TempDir(), "main.go")); got != "" {
		t.Fatalf("another folder: %q", got)
	}
	if got := SourceDir(""); got != "" {
		t.Fatalf("no file: %q", got)
	}
}

package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// A copy is a whole repository to git: on main, one commit, nothing changed,
// and it takes a commit of its own that the next copy does not see.
func TestACopyIsARepositoryOfItsOwn(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	Repo(t, a)
	if got := git(t, a, "status", "--porcelain", "--branch"); got != "## main" {
		t.Fatalf("status = %q, want a clean main", got)
	}
	if got := git(t, a, "log", "--format=%s by %an <%ae>"); got != "first by t <t@t>" {
		t.Fatalf("log = %q", got)
	}
	if got := git(t, a, "fsck", "--strict"); strings.Contains(got, "error") {
		t.Fatalf("fsck: %s", got)
	}
	os.WriteFile(filepath.Join(a, "more.txt"), []byte("more\n"), 0o644)
	git(t, a, "add", ".")
	git(t, a, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "second")

	Repo(t, b)
	if got := git(t, b, "log", "--format=%s"); got != "first" {
		t.Fatalf("the second copy's log = %q", got)
	}
	if _, err := os.Stat(filepath.Join(b, "more.txt")); err == nil {
		t.Fatal("the second copy has the first one's file")
	}
	if git(t, a, "rev-parse", "HEAD~1") != git(t, b, "rev-parse", "HEAD") {
		t.Fatal("the copies do not start at the same commit")
	}
}

package worktree

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What quick.go reads from the git folder must be what git says.

// answers asks, about the checkout at dir, everything that can be answered
// without git.
func answers(project, dir string) map[string]string {
	return map[string]string{
		"IsRepo":        fmt.Sprint(IsRepo(dir)),
		"CheckoutError": fmt.Sprint(CheckoutError(dir) == nil),
		"isWorktreeOf":  fmt.Sprint(isWorktreeOf(project, dir)),
	}
}

// sameAsGit asks with and without quick.go and compares.
func sameAsGit(t *testing.T, what, project, dir string) {
	t.Helper()
	read := answers(project, dir)
	quick = false
	said := answers(project, dir)
	quick = true
	for k, v := range said {
		if read[k] != v {
			t.Errorf("%s, %s of %s: read %q without git, and git says %q", what, k, filepath.Base(dir), read[k], v)
		}
	}
}

func TestAnswersWithoutGitAreGits(t *testing.T) {
	project, work := newFactory(t)
	task := filepath.Join(project, ".rig-roll", "tasks", "T-1")
	if err := AddTask(project, task, "rig-roll/T-1-x", "main"); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(project, "sub")
	unborn, folder := filepath.Join(t.TempDir(), "unborn"), filepath.Join(t.TempDir(), "folder")
	for _, d := range []string{sub, unborn, folder} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	run(t, unborn, "init", "-q", "-b", "main")
	other := newRepo(t)
	dirs := []string{project, work, task, sub, unborn, folder, other, filepath.Join(folder, "missing")}
	check := func(what string) {
		t.Helper()
		for _, d := range dirs {
			sameAsGit(t, what, project, d)
		}
	}

	// The plain cases are read without git, or the comparison shows nothing.
	for _, d := range []string{project, work, task, unborn} {
		if _, ok := placeOf(d); !ok {
			t.Errorf("%s was not read without git", d)
		}
	}
	if _, ok := placeOf(sub); ok {
		t.Error("a folder inside a checkout was read as a checkout")
	}
	check("a new project")

	// Settings that move things: git is asked.
	for _, set := range [][]string{{"core.bare", "true"}, {"core.worktree", folder}, {"extensions.worktreeConfig", "true"}} {
		run(t, project, "config", set[0], set[1])
		if _, ok := placeOf(project); ok {
			t.Errorf("with %s set the project was still read without git", set[0])
		}
		check("with " + set[0])
		run(t, project, "config", "--unset", set[0])
	}
	if _, ok := placeOf(project); !ok {
		t.Error("the project is not read without git after the settings are gone")
	}

	// A worktree whose record is gone is no checkout.
	if err := os.RemoveAll(filepath.Join(project, ".git", "worktrees", "T-1")); err != nil {
		t.Fatal(err)
	}
	check("a worktree git has forgotten")
}

func TestExcludeFindsTheSharedFolderEitherWay(t *testing.T) {
	project, work := newFactory(t)
	file := filepath.Join(project, ".git", "info", "exclude")
	for _, q := range []bool{true, false} {
		quick = q
		err := Exclude(work, fmt.Sprintf("/made-%v/", q))
		quick = true
		if err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(file); !slices.Contains(strings.Split(string(data), "\n"), fmt.Sprintf("/made-%v/", q)) {
			t.Errorf("with quick %v the pattern is not in %s:\n%s", q, file, data)
		}
	}
}

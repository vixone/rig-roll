// Package gittest gives a test a git repository without starting git for it.
package gittest

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type file struct {
	rel  string
	mode fs.FileMode
	data []byte
}

var seed struct {
	once  sync.Once
	dirs  []string
	files []file
	err   error
}

// Repo makes dir a repository on main with one commit, "first" by t, that
// holds README.md ("hello\n"). dir must be there and hold no .git.
//
// git builds the repository once in a test program; every call copies it.
// So every repository of one test program starts at the same commit. The
// copy's index names README.md with the times of the first one, which git
// corrects by itself at the next status, diff, add or merge.
//
// The test is skipped when git is not installed.
func Repo(t testing.TB, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	seed.once.Do(build)
	if seed.err != nil {
		t.Fatal(seed.err)
	}
	for _, d := range seed.dirs {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range seed.files {
		if err := os.WriteFile(filepath.Join(dir, f.rel), f.data, f.mode); err != nil {
			t.Fatal(err)
		}
	}
}

// build makes the first repository with git and keeps its files in memory.
func build() {
	dir, err := os.MkdirTemp("", "rigroll-gittest-")
	if err != nil {
		seed.err = err
		return
	}
	defer os.RemoveAll(dir)
	if seed.err = os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); seed.err != nil {
		return
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"commit", "-q", "-m", "first"}} {
		// No upkeep after the commit: git starts it in the background, and
		// it would write in the folder while its files are read below.
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}, args...)...)
		cmd.Dir, cmd.Env = dir, env()
		if out, err := cmd.CombinedOutput(); err != nil {
			seed.err = fmt.Errorf("gittest: git %v: %v\n%s", args, err, out)
			return
		}
	}
	seed.err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			if d.Name() == "hooks" {
				// git's sample hooks: no test reads them.
				return filepath.SkipDir
			}
			seed.dirs = append(seed.dirs, rel)
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		seed.files = append(seed.files, file{rel, info.Mode().Perm(), data})
		return nil
	})
}

// env keeps the developer's own git configuration out of the first
// repository, and the variables that point git at another one.
func env() []string {
	var out []string
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(strings.ToUpper(k), "GIT_") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
}

package worktree

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestChangesLeaveOutWhatWasBroughtIn(t *testing.T) {
	project := newRepo(t)
	look := func() Checkout {
		c, err := Look(project, filepath.Join(project, ".rig-roll"))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	commit := func(file, text string) string {
		write(t, filepath.Join(project, file), text)
		run(t, project, "add", file)
		run(t, project, "commit", "-q", "-m", file)
		return run(t, project, "rev-parse", "HEAD")
	}
	// merge brings a branch with one new file into main, and says which
	// commits came with it.
	merge := func(branch, file string) []string {
		run(t, project, "switch", "-q", "-c", branch)
		commit(file, branch+"\n")
		run(t, project, "switch", "-q", "main")
		before := run(t, project, "rev-parse", "HEAD")
		run(t, project, "merge", "-q", "--no-ff", "-m", "Merge "+branch, branch)
		brought, err := Between(project, before, "HEAD")
		if err != nil || len(brought) != 2 {
			t.Fatalf("brought %v: %v", brought, err)
		}
		return brought
	}
	says := func(before Checkout, brought []string, want string) {
		t.Helper()
		got := before.Changes(project, look(), brought)
		said := strings.Join(got, "; ")
		if want == "" {
			if len(got) > 0 {
				t.Errorf("want nothing, got %q", said)
			}
			return
		}
		_, files, _ := strings.Cut(said, "changed files: ")
		count := said[strings.Index(said, "(") : strings.Index(said, ")")+1]
		if got := count + " " + files; got != want {
			t.Errorf("got %q in %q, want %q", got, said, want)
		}
	}

	before := look()
	brought := merge("one", "one.txt")
	says(before, brought, "")

	before = look()
	commit("before.txt", "x\n")
	brought = merge("two", "two.txt")
	commit("after.txt", "x\n")
	says(before, brought, "(2 new commits, 0 gone) after.txt, before.txt")

	// A file both changed is named.
	before = look()
	brought = merge("three", "three.txt")
	commit("three.txt", "mine\n")
	says(before, brought, "(1 new commits, 0 gone) three.txt")

	commit("gone.txt", "x\n")
	before = look()
	run(t, project, "reset", "-q", "--hard", "HEAD~1")
	brought = merge("four", "four.txt")
	says(before, brought, "(0 new commits, 1 gone) gone.txt")

	// What was brought in does not excuse another branch or a file that is
	// not committed.
	before = look()
	brought = merge("five", "five.txt")
	write(t, filepath.Join(project, "loose.txt"), "x\n")
	if got := strings.Join(before.Changes(project, look(), brought), "; "); got != "changed files: loose.txt" {
		t.Errorf("uncommitted: %q", got)
	}
	run(t, project, "switch", "-q", "-c", "other")
	if got := strings.Join(before.Changes(project, look(), brought), "; "); got != "it was on main and is on other now; changed files: loose.txt" {
		t.Errorf("another branch: %q", got)
	}
}

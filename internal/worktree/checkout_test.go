package worktree

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestChangesSaysWhatMovedInTheCheckout(t *testing.T) {
	project := newRepo(t)
	write(t, filepath.Join(project, "owner.txt"), "not committed\n")
	look := func() Checkout {
		c, err := Look(project, filepath.Join(project, ".rig-roll"))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	says := func(before Checkout, want ...string) {
		t.Helper()
		got := strings.Join(before.Changes(project, look(), nil), "; ")
		if len(want) == 0 && got != "" {
			t.Errorf("nothing changed, got %q", got)
		}
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%q does not say %q", got, w)
			}
		}
	}
	before := look()
	write(t, filepath.Join(project, ".rig-roll", "state.json"), "{}")
	says(before)
	// The same status, other content.
	write(t, filepath.Join(project, "owner.txt"), "written over\n")
	says(before, "owner.txt")
	before = look()
	write(t, filepath.Join(project, "a.txt"), "a\n")
	run(t, project, "add", "a.txt")
	run(t, project, "commit", "-q", "-m", "a")
	says(before, "1 new commits, 0 gone", "a.txt")
	before = look()
	run(t, project, "reset", "-q", "--hard", "HEAD~1")
	says(before, "0 new commits, 1 gone", "a.txt")
	before = look()
	run(t, project, "switch", "-q", "-c", "other")
	says(before, "is on other now")
}

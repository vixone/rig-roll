package worktree

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSamePathComparesFolders(t *testing.T) {
	root := t.TempDir()
	dir, other := filepath.Join(root, "my folder"), filepath.Join(root, "other")
	for _, d := range []string{dir, other} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link, missing := filepath.Join(root, "link"), filepath.Join(root, "missing")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	t.Chdir(root)
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{link, dir, true},
		{"link", dir, true}, // each side is made absolute on its own
		{dir, other, false},
		{missing, missing + string(filepath.Separator), true},
		{"missing", missing, true},
		{missing, dir, false},
	} {
		if got := SamePath(c.a, c.b); got != c.want {
			t.Errorf("SamePath(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

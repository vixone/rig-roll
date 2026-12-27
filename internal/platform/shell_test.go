package platform

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestShellQuoteGivesTheShellTheSameText(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	for _, s := range []string{"", "two  words", "it's", `say "hi"`, "'", "$HOME `id` \\ ; *\nnext"} {
		out, err := exec.Command("sh", "-c", "printf %s "+ShellQuote(s)).Output()
		if err != nil || string(out) != s {
			t.Errorf("the shell read %q as %q (%v)", s, out, err)
		}
	}
}

func TestExpandHomeOpensOnlyOurOwnTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for in, want := range map[string]string{
		"~":        home,
		"~/a b":    filepath.Join(home, "a b"),
		"~other":   "~other",
		"~other/x": "~other/x",
		"a/~":      "a/~",
		"":         "",
	} {
		if got, err := ExpandHome(in); err != nil || got != want {
			t.Errorf("ExpandHome(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
}

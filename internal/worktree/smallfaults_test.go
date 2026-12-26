//go:build unix

package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The reason for a refused merge is known also where git speaks another
// language than English.
func TestARefusedMergeIsExplainedWhateverLanguageGitSpeaks(t *testing.T) {
	project, work := newFactory(t)
	branchWith(t, work, "rig-roll/a", "README.md", "member\n")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	german := `#!/bin/sh
case " $* " in
*" merge --no-ff "*) [ "$LC_ALL" = C ] || { echo "Fehler: Ihre lokalen Änderungen würden überschrieben" >&2; exit 1; }
	echo "error: Your local changes would be overwritten by merge" >&2; exit 1 ;;
esac
exec '` + real + `' "$@"
`
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(german), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LC_ALL", "de_DE.UTF-8")

	err = Merge(project, "rig-roll/a")
	if err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("the reason is left out: %v", err)
	}
}

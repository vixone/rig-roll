package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// T-135: the Lead who asks for the check again is told when none ran,
// because the task clashed with newer work and went back to its Builder.
func TestTheLeadIsToldWhenARecheckSendsTheTaskBack(t *testing.T) {
	check, _ := holdCheck(t)
	e := startSelf(t, &fakeUpdater{}, toCard...)
	f := mergeCard(t, e, check)
	again := map[string]any{"action": "recheck", "id": "T-1", "reason": "newer work came in"}
	code, said := e.tool("other", "lead", "team_task", again)
	if code != 200 || !strings.Contains(said, "The check runs again on T-1.") {
		t.Fatalf("with nothing new: %d %s", code, said)
	}
	wait(t, "the check's result", func() bool { d := mergeCardOf(f); return d != nil && d.Check != nil })

	os.WriteFile(filepath.Join(f.Project, "parser.txt"), []byte("another parser\n"), 0o644)
	git(t, f.Project, "add", "parser.txt")
	git(t, f.Project, "commit", "-q", "-m", "merged meanwhile")
	code, said = e.tool("other", "lead", "team_task", again)
	if code != 200 || !strings.Contains(said, "No check ran") || !strings.Contains(said, "went back to its Builder") {
		t.Fatalf("on a clash: %d %s", code, said)
	}
}

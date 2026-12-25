package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/store"
)

// Two open tasks that change the same file are said on the task only
// (T-238): no held line, nothing in front of the Lead's next turn and no
// note in the Lead's chat.
func TestAClashLineNeverReachesTheLead(t *testing.T) {
	a, b := task71("T-1", "work"), task71("T-2", "work")
	f, _, log := heldTeam(t, a, b)
	base := strings.TrimSpace(git(t, f.Project, "rev-parse", "--abbrev-ref", "HEAD"))
	for _, it := range []*Item{a, b} {
		it.Branch = "rig-roll/" + it.ID
		it.Run.Base = base
		git(t, f.Project, "branch", it.Branch)
		w := filepath.Join(t.TempDir(), it.ID)
		git(t, f.Project, "worktree", "add", "-q", w, it.Branch)
		os.WriteFile(filepath.Join(w, "README.md"), []byte(it.ID+"\n"), 0o644)
		git(t, w, "commit", "-q", "-am", it.ID)
	}
	f.mu.Lock()
	f.clashWarning(b)
	f.mu.Unlock()

	line := "T-2 and T-1 both change README.md."
	if bl := item(t, f, "T-2").Blocks; len(bl) != 1 || !strings.HasPrefix(bl[0].Text, line) {
		t.Fatalf("on the task: %+v", bl)
	}
	var st State
	if _, err := store.ReadJSON(filepath.Join(f.Dir(), "state.json"), &st); err != nil || len(st.HeldNotes) != 0 {
		t.Fatalf("state.json holds %+v, %v", st.HeldNotes, err)
	}
	for _, e := range f.Since(0) {
		if e.Kind == "note" && strings.Contains(e.Text, line) {
			t.Fatalf("a note for %s: %s", e.Member, e.Text)
		}
	}
	if got := leadTold(t, f, log, "Hello."); strings.Contains(got, line) || strings.Contains(got, heldHeading) {
		t.Fatalf("the Lead was told:\n%s", got)
	}
}

package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

const heldHeading = "For your information, nothing here needs an answer or a tool call:"

// heldTeam is a team that drives no task and runs only the Lead's turns,
// with the given tasks saved in it.
func heldTeam(t *testing.T, items ...*Item) (f *Factory, dir, log string) {
	t.Helper()
	dir = project(t, buildReview, "builder:implement", "reviewer:review")
	log = pitest.Use(t)
	f = heldOpen(t, dir)
	for _, it := range items {
		putItem(f, it)
	}
	f.engine.Add(1)
	go f.leadLoop()
	return f, dir, log
}

func hold(f *Factory, text string, tasks ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.holdNote(text, tasks...)
	f.saveState()
}

// leadTold waits until the Lead has had a prompt with these words and gives the
// log of its prompts.
func leadTold(t *testing.T, f *Factory, log, words string) string {
	t.Helper()
	f.TellLead(words)
	waitFor(t, words, func() bool { return logHas(t, log, words) })
	b, _ := os.ReadFile(log)
	return string(b)
}

// A clash starts no turn of the Lead: the line is shown as before and waits
// in state.json, then goes once, in front of the Lead's next turn.
func TestAClashLineWaitsForTheLeadsNextTurn(t *testing.T) {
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
	queued, held := len(f.st.LeadQueue), append([]HeldNote(nil), f.st.HeldNotes...)
	f.mu.Unlock()
	if queued != 0 {
		t.Fatalf("%d turns of the Lead wait", queued)
	}
	line := "T-2 and T-1 both change README.md."
	if len(held) != 1 || !strings.HasPrefix(held[0].Text, line) || strings.Join(held[0].Tasks, " ") != "T-2 T-1" || held[0].At == "" {
		t.Fatalf("held %+v", held)
	}
	var st State
	if _, err := store.ReadJSON(filepath.Join(f.Dir(), "state.json"), &st); err != nil || len(st.HeldNotes) != 1 {
		t.Fatalf("state.json holds %+v, %v", st.HeldNotes, err)
	}
	shown := false
	for _, e := range f.Since(0) {
		shown = shown || e.Kind == "note" && strings.HasPrefix(e.Text, line)
	}
	if !shown || len(item(t, f, "T-2").Blocks) != 1 {
		t.Fatal("the line is not on the task and in the Lead's feed")
	}
	// TellLead still starts a turn, and it begins with the held line.
	got := leadTold(t, f, log, "Hello.")
	h, l, w := strings.Index(got, heldHeading), strings.LastIndex(got, line), strings.Index(got, "Hello.")
	if h < 0 || l < h || w < l {
		t.Fatalf("heading %d, line %d, words %d:\n%s", h, l, w, got)
	}
	if got = leadTold(t, f, log, "Again."); strings.Count(got, heldHeading) != 1 {
		t.Fatalf("told again:\n%s", got)
	}
}

// A line whose tasks have all ended is not told, also an archived one; with
// one task still open it is.
func TestAHeldLineOfEndedTasksIsNotTold(t *testing.T) {
	done, open := task71("T-1", "done"), task71("T-2", "work")
	done.State = "done"
	f, _, log := heldTeam(t, done, open)
	old := task71("T-9", "done")
	old.State = "done"
	os.MkdirAll(filepath.Join(f.Dir(), "items", "archive"), 0o755)
	if err := store.WriteJSON(filepath.Join(f.Dir(), "items", "archive", "T-9.json"), old); err != nil {
		t.Fatal(err)
	}
	hold(f, "Both ended.", "T-1", "T-9")
	hold(f, "One is open.", "T-9", "T-2")
	got := leadTold(t, f, log, "Hello.")
	if !strings.Contains(got, "One is open.") || strings.Contains(got, "Both ended.") {
		t.Fatalf("told:\n%s", got)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.st.HeldNotes) != 0 {
		t.Fatalf("still held %+v", f.st.HeldNotes)
	}
}

// The held lines survive a restart.
func TestHeldLinesSurviveARestart(t *testing.T) {
	f, dir, log := heldTeam(t, task71("T-1", "work"))
	hold(f, "Kept over a restart.", "T-1")
	f.Close()
	f = open(t, dir)
	f.mu.Lock()
	n := len(f.st.HeldNotes)
	f.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d held lines after the restart", n)
	}
	f.engine.Add(1)
	go f.leadLoop()
	if got := leadTold(t, f, log, "Hello."); !strings.Contains(got, "Kept over a restart.") {
		t.Fatalf("told:\n%s", got)
	}
}

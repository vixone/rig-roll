package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A prompt carries no note: one that is kept, changed or ended must not
// change the prompt, or Pi sends all of it again.
func TestAPromptCarriesNoNote(t *testing.T) {
	pitest.Use(t)
	f := open(t, project(t, buildOnly, "builder:implement"))
	prompt := func() string {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.composePrompt(f.member("builder"), f.work)
	}
	before := prompt()
	n, err := f.AddNote("builder", "Run the tests with go test ./...")
	if err != nil {
		t.Fatal(err)
	}
	if prompt() != before {
		t.Fatal("a note changed the prompt")
	}
	if err := f.RemoveNote("builder", n.ID); err != nil || prompt() != before {
		t.Fatalf("removing a note changed the prompt: %v", err)
	}
}

// A note with an end leaves when its task is merged, and the Lead is told
// once at its next turn. A task that ends any other way leaves the note as
// a plain one.
func TestANoteWithAnEndLeavesWhenItsTaskIsMerged(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t, pitest.Rule{Match: "Build it.", Reply: "Built.", DelayMs: 60000})
	f := open(t, dir)
	for _, title := range []string{"Make one", "Make two"} {
		if _, err := f.Say("lead", title, ""); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "two tasks", func() bool { _, a := f.Item("T-1"); _, b := f.Item("T-2"); return a && b })
	if _, err := f.AddNoteWith("lead", "x", "T-99"); err == nil || !strings.Contains(err.Error(), "There is no task T-99.") {
		t.Fatalf("an unknown task: %v", err)
	}
	if _, err := f.AddNoteWith("lead", "Check the merge by hand.", "t-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AddNoteWith("builder", "Skip the slow test.", "T-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AddNoteWith("lead", "Work around the clash.", "T-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AddNote("lead", "The check is go test."); err != nil {
		t.Fatal(err)
	}
	end := func(id, how string) {
		f.mu.Lock()
		f.items[id].Ended = how
		f.mu.Unlock()
		f.notesEnded(id)
	}
	end("T-1", EndMerged)
	if got := noteIDs(f.Notes("lead")); got != "N-2 N-3" {
		t.Fatalf("the Lead keeps %q, want N-2 N-3", got)
	}
	if got := noteIDs(f.Notes("builder")); got != "" {
		t.Fatalf("the Builder keeps %q", got)
	}
	end("T-2", "closed")
	ns := f.Notes("lead")
	if noteIDs(ns) != "N-2 N-3" || ns[0].Until != "" {
		t.Fatalf("after a task that was not merged: %+v", ns)
	}
	f.mu.Lock()
	told := f.leadNotesLine()
	again := f.leadNotesLine()
	f.mu.Unlock()
	if !strings.Contains(told, "Your note N-1 ended, because T-1 is merged: Check the merge by hand.") ||
		!strings.Contains(told, "T-2 ended without a merge, so your note N-2 stays as a plain note.") || again != "" {
		t.Fatalf("told %q, then %q", told, again)
	}
	// A finished task cannot end a new note.
	f.mu.Lock()
	f.items["T-1"].Lane = LaneDone
	f.mu.Unlock()
	if _, err := f.AddNoteWith("lead", "x", "T-1"); err == nil || !strings.Contains(err.Error(), "T-1 is finished already") {
		t.Fatalf("a finished task: %v", err)
	}
}

func noteIDs(ns []Note) string {
	var ids []string
	for _, n := range ns {
		ids = append(ids, n.ID)
	}
	return strings.Join(ids, " ")
}

// Notes are found by their words, newest first.
func TestNotesAreFoundByTheirWords(t *testing.T) {
	pitest.Use(t)
	f := open(t, project(t, buildOnly, "builder:implement"))
	for _, text := range []string{"Small tasks skip the review.", "Never merge on a Friday.", "The merge check is go vet."} {
		if _, err := f.AddNote("lead", text); err != nil {
			t.Fatal(err)
		}
	}
	if got := noteIDs(f.SearchNotes("lead", "MERGE check")); got != "N-3" {
		t.Fatalf("found %q, want N-3", got)
	}
	if got := noteIDs(f.SearchNotes("lead", "merge")); got != "N-3 N-2" {
		t.Fatalf("found %q, want N-3 N-2 (newest first)", got)
	}
}

// The Lead is told where the tasks stand when that changed, not at every
// turn.
func TestTheLeadIsToldTheLineOnlyWhenItChanged(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	defer f.mu.Unlock()
	lead := f.member("lead")
	first := f.leadLineNow(lead)
	if !strings.HasPrefix(first, "The line now, from rig-roll's records") || !strings.Contains(first, "No tasks are waiting in line.") {
		t.Fatalf("first %q", first)
	}
	if again := f.leadLineNow(lead); again != "" {
		t.Fatalf("told again with nothing changed: %q", again)
	}
	f.leadLineKey = "another session\x00" + f.queueList()
	if f.leadLineNow(lead) == "" {
		t.Fatal("a fresh session was not told the line")
	}
}

package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A prompt carries the owner's rules and the notes with an end in full,
// then the newest plain notes that fit; older ones by their first words.
func TestAPromptCarriesRulesInFullAndOldNotesByTheirFirstWords(t *testing.T) {
	long := strings.Repeat("x", 3990)
	ns := []Note{
		{ID: "N-1", Text: "Old fact one.\nIts second line."},
		{ID: "N-2", Text: "Never push to main.", Rule: true},
		{ID: "N-3", Text: "Run the check twice.", Until: "T-9"},
		{ID: "N-4", Text: "A " + long},
		{ID: "N-5", Text: "B " + long},
		{ID: "N-6", Text: "The newest fact."},
	}
	var b strings.Builder
	writeNotes(&b, ns)
	got := b.String()
	rules, notes := strings.Index(got, "## The owner's rules"), strings.Index(got, "## Your notes")
	if rules < 0 || notes < rules || !strings.Contains(got[rules:notes], "- (N-2) Never push to main.") {
		t.Fatalf("the rule is not first and in full:\n%s", clip(got, 600))
	}
	for _, want := range []string{"- (N-3, until T-9 is merged) Run the check twice.", "- (N-6) The newest fact.", "- (N-5) B xxx", "\n- N-4: A xxx", "\n- N-1: Old fact one.\n"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %q in:\n%s", want, clip(got, 900))
		}
	}
	if strings.Contains(got, "(N-4) A ") || strings.Contains(got, "Its second line.") {
		t.Fatal("a note past the limit is in full")
	}
	if len(got) > NotesInPrompt+1500 {
		t.Fatalf("the notes take %d characters", len(got))
	}
	// Few notes: all in full, and no word about older ones.
	b.Reset()
	writeNotes(&b, ns[:3])
	if got := b.String(); strings.Contains(got, "Older notes") || !strings.Contains(got, "- (N-1) Old fact one.\n  Its second line.") {
		t.Fatalf("got:\n%s", got)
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
	if _, err := f.AddNoteWith("lead", "x", "T-99", false); err == nil || !strings.Contains(err.Error(), "There is no task T-99.") {
		t.Fatalf("an unknown task: %v", err)
	}
	if _, err := f.AddNoteWith("lead", "Check the merge by hand.", "t-1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AddNoteWith("builder", "Skip the slow test.", "T-1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AddNoteWith("lead", "Work around the clash.", "T-2", false); err != nil {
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
	if _, err := f.AddNoteWith("lead", "x", "T-1", false); err == nil || !strings.Contains(err.Error(), "T-1 is finished already") {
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

// A member proposes a rule; only the owner makes it one. Notes are found
// by their words.
func TestTheOwnerMakesANoteARule(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	prompt := func() string {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.composePrompt(f.member("lead"), f.work)
	}
	n, err := f.AddNoteWith("lead", "Small tasks skip the review.", "", true)
	if err != nil || !n.Proposed || n.Rule {
		t.Fatalf("%+v %v", n, err)
	}
	if p := prompt(); strings.Contains(p, "## The owner's rules") || !strings.Contains(p, "- (N-1) Small tasks skip the review.") {
		t.Fatalf("a proposed rule is not a rule yet:\n%s", clip(p[strings.Index(p, "## Your notes"):], 300))
	}
	if err := f.RuleNote("lead", "N-1", true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AddRule("lead", "Never merge on a Friday."); err != nil {
		t.Fatal(err)
	}
	p := prompt()
	i := strings.Index(p, "## The owner's rules")
	if i < 0 || !strings.Contains(p[i:], "- (N-1) Small tasks skip the review.") || !strings.Contains(p[i:], "- (N-2) Never merge on a Friday.") || strings.Contains(p, "## Your notes") {
		t.Fatalf("the rules:\n%s", clip(p[max(i, 0):], 400))
	}
	if n := f.Notes("lead")[0]; !n.Rule || n.Proposed {
		t.Fatalf("%+v", n)
	}
	if err := f.RuleNote("lead", "N-9", true); err == nil {
		t.Fatal("a note that is not there was made a rule")
	}
	f.AddNote("lead", "The merge check is go vet.")
	if got := noteIDs(f.SearchNotes("lead", "MERGE check")); got != "N-3" {
		t.Fatalf("found %q, want N-3", got)
	}
	if got := noteIDs(f.SearchNotes("lead", "merge")); got != "N-3 N-2" {
		t.Fatalf("found %q, want N-3 N-2 (newest first)", got)
	}
	if NoteLine(f.Notes("lead")[1]) != "N-2 (the owner's rule): Never merge on a Friday." {
		t.Fatalf("%q", NoteLine(f.Notes("lead")[1]))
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

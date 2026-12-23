package factory

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

func rulesOf(f *Factory, member string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return ParseSections(f.def.Workers[member].Prompt)["rules"]
}

// oldNotes are a member's notes as they were kept until 2026-12-23: two
// rules, one the member asked for, and a plain one.
const oldNotes = `[
  {"id": "N-1", "text": "Never push.\nNot even once.", "at": "2026-12-01T10:00:00Z", "rule": true},
  {"id": "N-2", "text": "The port is 80.", "at": "2026-12-02T10:00:00Z"},
  {"id": "N-3", "text": "Always vet.", "at": "2026-12-03T10:00:00Z", "proposed": true},
  {"id": "N-4", "text": "## Role is a heading", "at": "2026-12-04T10:00:00Z", "rule": true}
]`

const oldRules = "- Never push.\n  Not even once.\n- ## Role is a heading"

func putOldNotes(t *testing.T, f *Factory, member string) {
	t.Helper()
	if err := store.WriteJSON(f.notesPath(member), []Note{}); err != nil { // makes the folder
		t.Fatal(err)
	}
	if err := os.WriteFile(f.notesPath(member), []byte(oldNotes), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Opening a team moves the rules out of its members' notes into their
// prompts, once; every other note stays, a proposed one as a plain note.
func TestOpenMovesTheRulesIntoThePrompts(t *testing.T) {
	pitest.Use(t)
	dir := project(t, buildOnly, "builder:implement")
	f := open(t, dir)
	role := ParseSections(f.Def().Workers["builder"].Prompt)["role"]
	putOldNotes(t, f, "builder")
	f.Close()

	for _, when := range []string{"the first open", "the second open"} {
		f = open(t, dir)
		if got := rulesOf(f, "builder"); got != oldRules {
			t.Fatalf("%s: rules %q", when, got)
		}
		if got := ParseSections(f.Def().Workers["builder"].Prompt)["role"]; got != role {
			t.Fatalf("%s: role %q, was %q", when, got, role)
		}
		if got := noteIDs(f.Notes("builder")); got != "N-2 N-3" || rulesOf(f, "lead") != "" {
			t.Fatalf("%s: notes %q, the Lead's rules %q", when, got, rulesOf(f, "lead"))
		}
		f.Close()
	}

	// Cut short after the prompt was written: no rule is there twice.
	if err := os.WriteFile(f.notesPath("builder"), []byte(oldNotes), 0o644); err != nil {
		t.Fatal(err)
	}
	f = open(t, dir)
	if got := rulesOf(f, "builder"); got != oldRules || noteIDs(f.Notes("builder")) != "N-2 N-3" {
		t.Fatalf("after a run cut short: rules %q, notes %q", got, noteIDs(f.Notes("builder")))
	}
}

// AddRule puts a rule under the ones that are there, once.
func TestAddRule(t *testing.T) {
	pitest.Use(t)
	f := open(t, project(t, buildOnly, "builder:implement"))
	if err := f.SetPromptSections("builder", map[string]string{"rules": "Words of the owner's own."}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Never push.", " - Never push.\n", "One.\r\nTwo."} {
		if err := f.AddRule("builder", text); err != nil {
			t.Fatal(err)
		}
	}
	if got := rulesOf(f, "builder"); got != "Words of the owner's own.\n- Never push.\n- One.\n  Two." {
		t.Fatalf("rules %q", got)
	}
	if err := f.AddRule("builder", " \n"); err == nil || err.Error() != "The rule is empty." {
		t.Fatalf("an empty rule: %v", err)
	}
	if err := f.AddRule("nobody", "x"); err == nil {
		t.Fatal("nobody has a rule now")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	const line = "The Rules above are the owner's."
	if !strings.Contains(f.composePrompt(f.member("builder"), f.work), line) || strings.Contains(f.composePrompt(f.member("lead"), f.work), line) {
		t.Fatal("only a prompt with rules says whose they are")
	}
}

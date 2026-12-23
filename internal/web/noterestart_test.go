package web

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Who changes a note decides whether the member's Pi starts again: its own
// change (note_add, note_remove, and the Lead's team_notes on itself) does
// not; the Lead's on another member and the owner's on the page do.
func TestOnlyANoteFromSomeoneElseRestartsAPi(t *testing.T) {
	e := startLead(t)
	run := filepath.Join(e.f().Project, ".rig-roll", "run")
	turns := 0
	// turn says whether the member's Pi started for this turn: only a start
	// writes the prompt file.
	turn := func(member, copyName string) bool {
		t.Helper()
		turns++
		text := fmt.Sprintf("Turn number %d.", turns)
		if _, err := e.f().SayWith(member, text, "", nil, false); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(20 * time.Second)
		for {
			log, _ := os.ReadFile(os.Getenv("FAKEPI_LOG"))
			if strings.Contains(string(log), text) && !e.f().Member(member).Busy() {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not answer %q", member, text)
			}
			time.Sleep(20 * time.Millisecond)
		}
		return os.Remove(filepath.Join(run, copyName+".prompt.md")) == nil
	}
	own := func(member, tool string, body map[string]any) func() {
		return func() {
			if c, b := e.call(member, tool, body); c != 200 {
				t.Fatalf("%s by %s: %d %s", tool, member, c, b)
			}
		}
	}
	turn("lead", "lead")
	turn("builder", "builder-1")
	for _, c := range []struct {
		what, member, copyName string
		restart                bool
		do                     func()
	}{
		{"the Builder's note_add", "builder", "builder-1", false, own("builder", "note_add", map[string]any{"text": "Run make."})},
		{"the Builder's note_remove", "builder", "builder-1", false, own("builder", "note_remove", map[string]any{"id": "N-1"})},
		{"the Lead's note_add", "lead", "lead", false, own("lead", "note_add", map[string]any{"text": "Run make."})},
		{"the Lead's note_remove", "lead", "lead", false, own("lead", "note_remove", map[string]any{"id": "N-1"})},
		{"team_notes add on the Lead", "lead", "lead", false, own("lead", "team_notes", map[string]any{"action": "add", "member": "lead", "text": "Run make.", "reason": "x"})},
		{"team_notes remove on the Lead", "lead", "lead", false, own("lead", "team_notes", map[string]any{"action": "remove", "member": "lead", "id": "N-1", "reason": "x"})},
		{"team_notes add on the Builder", "builder", "builder-1", true, own("lead", "team_notes", map[string]any{"action": "add", "member": "builder", "text": "Use make.", "reason": "x"})},
		{"team_notes remove on the Builder", "builder", "builder-1", true, own("lead", "team_notes", map[string]any{"action": "remove", "member": "builder", "id": "N-1", "reason": "x"})},
		{"the owner's rule", "lead", "lead", true, func() {
			e.do("POST", "/api/f/"+e.id+"/members/lead/rules", e.origin(), map[string]any{"text": "Never push."}, nil)
		}},
		{"the owner's Remove", "lead", "lead", true, func() { e.do("DELETE", "/api/f/"+e.id+"/members/lead/notes/N-1", e.origin(), nil, nil) }},
	} {
		c.do()
		if got := turn(c.member, c.copyName); got != c.restart {
			t.Errorf("%s: restarted %v, want %v", c.what, got, c.restart)
		}
	}
	if ns := append(e.f().Notes("lead"), e.f().Notes("builder")...); len(ns) != 0 {
		t.Errorf("notes left: %+v", ns)
	}
}

package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A damaged notes file is said so to the member and to the Lead, by every
// tool that reads it, and none of them writes over it.
func TestADamagedNotesFileIsToldByTheTools(t *testing.T) {
	e := &leadEnv{env: start(t)}
	e.id = e.create("Memory")
	e.lead("team_notes", map[string]any{"action": "add", "member": "builder", "text": "Use make.", "reason": "x"})
	path := filepath.Join(e.f().Project, ".rig-roll", "notes", "builder.json")
	damaged := `[{"id":"N-1","text":"keep me"`
	if err := os.WriteFile(path, []byte(damaged), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		member, tool string
		body         map[string]any
	}{
		{"builder", "note_list", map[string]any{}},
		{"builder", "note_search", map[string]any{"words": "keep"}},
		{"builder", "note_add", map[string]any{"text": "new"}},
		{"builder", "note_remove", map[string]any{"id": "N-1"}},
		{"lead", "team_notes", map[string]any{"action": "list", "member": "builder"}},
		{"lead", "team_notes", map[string]any{"action": "add", "member": "builder", "text": "new", "reason": "x"}},
		{"lead", "team_notes", map[string]any{"action": "remove", "member": "builder", "id": "N-1", "reason": "x"}},
	} {
		code, out := e.call(c.member, c.tool, c.body)
		if code == http.StatusOK || !strings.Contains(out, "builder.json is damaged") {
			t.Errorf("%s %v: %d %s", c.tool, c.body, code, out)
		}
	}
	if out := e.lead("team_read", map[string]any{"member": "builder"}); !strings.Contains(out, "builder.json is damaged") {
		t.Errorf("team_read: %s", out)
	}
	if b, _ := os.ReadFile(path); string(b) != damaged {
		t.Fatalf("the file was written over: %s", b)
	}
}

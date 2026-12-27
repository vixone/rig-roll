package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/skills"
)

// builtInSkill is what Pi gets with --skill for task-writing.
func builtInSkill(dir string) string {
	return filepath.Join(dir, ".rig-roll", "run", "skills", "task-writing")
}

// On a computer with nothing installed the Lead starts with rig-roll's own
// task-writing and its prompt names it; the others get neither.
func TestTheLeadGetsTheBuiltInTaskWriting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	if got := strings.Join(argsNow(t, f, dir, "lead"), " "); got != builtInSkill(dir) {
		t.Fatalf("the Lead's skills: %s", got)
	}
	want, _ := skills.Builtin("task-writing")
	if got, err := os.ReadFile(filepath.Join(builtInSkill(dir), "SKILL.md")); err != nil || string(got) != string(want) {
		t.Fatalf("the written skill: %v\n%s", err, got)
	}
	for _, m := range []string{"builder", "analyst"} {
		if got := argsNow(t, f, dir, m); len(got) != 0 {
			t.Fatalf("%s got %v", m, got)
		}
		f.mu.Lock()
		p := f.composePrompt(f.member(m), f.work)
		f.mu.Unlock()
		if strings.Contains(p, "task-writing") {
			t.Fatalf("%s's prompt speaks of task-writing", m)
		}
	}
	f.mu.Lock()
	p := f.composePrompt(f.member("lead"), f.work)
	f.mu.Unlock()
	if !strings.Contains(p, "read the skill task-writing") || strings.Contains(p, "writing-for-agents") {
		t.Fatalf("the Lead's prompt:\n%s", p)
	}
	m := memberOf(f, "lead")
	if strings.Join(m.Skills, " ") != "slop-check task-writing" || !strings.HasPrefix(m.BuiltinSkills["task-writing"], "Writing for agents: ") {
		t.Fatalf("Settings shows %v, built in %v", m.Skills, m.BuiltinSkills)
	}
	for _, line := range m.Missing {
		if strings.Contains(line, "writing") {
			t.Fatalf("a missing line: %s", line)
		}
	}
	if other := memberOf(f, "analyst"); strings.Join(other.Skills, " ") != "slop-check" || len(other.BuiltinSkills) != 1 {
		t.Fatalf("the analyst: %v %v", other.Skills, other.BuiltinSkills)
	}
}

// What an older rig-roll, or anyone, left in the run folder is replaced from
// the binary at the next member start.
func TestTaskWritingIsWrittenAtEveryStart(t *testing.T) {
	dir := webTeam(t)
	file := filepath.Join(builtInSkill(dir), "SKILL.md")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("old text\n"), 0o644)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	hello(t, f, "lead")
	piArgs(t, dir, "lead")
	want, _ := skills.Builtin("task-writing")
	if got, err := os.ReadFile(file); err != nil || string(got) != string(want) {
		t.Fatalf("the written skill: %v\n%s", err, got)
	}
}

// Switched off on its row, it stays off after a restart.
func TestTaskWritingSwitchedOffStaysOff(t *testing.T) {
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	off := []string{"skill:task-writing"}
	if err := f.PatchMember("lead", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	g := openTeam(t, dir)
	t.Cleanup(g.Close)
	if got := argsNow(t, g, dir, "lead"); len(got) != 0 {
		t.Fatalf("the skill came back after a restart: %v", got)
	}
}

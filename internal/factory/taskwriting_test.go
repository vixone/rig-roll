package factory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/skills"
	"rigroll/internal/store"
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
	if !strings.Contains(p, "read the skill task-writing") || strings.Contains(p, "writing-for-agents") || strings.Contains(p, "cannot load") {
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

// A seat that had the owner's writing-for-agents switched off, under either
// name, starts with task-writing off; the copy its Pi had found is not
// loaded beside the new skill. A seat without the extra keeps its own.
func TestAnOldWritingSwitchSwitchesTaskWritingOff(t *testing.T) {
	for _, stored := range []string{"skill:writing-for-agents", "writing-for-agents"} {
		dir := webTeam(t)
		found := filepath.Join(t.TempDir(), "writing-for-agents", "SKILL.md")
		os.MkdirAll(filepath.Dir(found), 0o755)
		os.WriteFile(found, []byte(skillText("writing-for-agents")), 0o644)
		member := func(name string) map[string]any {
			return map[string]any{"worker": name, "toolsOff": []string{stored}, "skills": map[string]string{"writing-for-agents": found}}
		}
		if err := store.WriteJSON(filepath.Join(dir, ".rig-roll", "state.json"), map[string]any{"format": FileFormat, "switchesInFolder": true,
			"members": map[string]any{"lead": member("lead"), "builder": member("builder")}}); err != nil {
			t.Fatal(err)
		}
		pitest.Use(t)
		f := openTeam(t, dir)
		if got := argsNow(t, f, dir, "lead"); len(got) != 0 {
			t.Fatalf("%s: the Lead got %v", stored, got)
		}
		m := memberOf(f, "lead")
		if strings.Join(m.ToolsOff, " ") != "skill:task-writing" || strings.Join(m.Skills, " ") != "slop-check task-writing" {
			t.Fatalf("%s: off %v, skills %v", stored, m.ToolsOff, m.Skills)
		}
		if b := memberOf(f, "builder"); strings.Join(b.Skills, " ") != "slop-check writing-for-agents" || strings.Join(b.ToolsOff, " ") != "skill:writing-for-agents" {
			t.Fatalf("%s: the builder has off %v, skills %v", stored, b.ToolsOff, b.Skills)
		}
		f.Close()
	}
}

// A writing-for-agents the owner added himself keeps its own switch.
func TestAnAddedWritingForAgentsKeepsItsSwitch(t *testing.T) {
	dir, home := webTeam(t), t.TempDir()
	pitest.Use(t)
	f := openWithHome(t, dir, home)
	r := look(t, f, skillText("writing-for-agents"), "lead")
	if _, err := f.AddSkill(context.Background(), r, []string{"lead"}); err != nil {
		t.Fatal(err)
	}
	off := []string{"skill:writing-for-agents"}
	if err := f.PatchMember("lead", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	g := openWithHome(t, dir, home)
	if got := strings.Join(argsNow(t, g, dir, "lead"), " "); got != builtInSkill(dir) {
		t.Fatalf("the Lead's skills: %s", got)
	}
	if m := memberOf(g, "lead"); strings.Join(m.ToolsOff, " ") != "skill:writing-for-agents" {
		t.Fatalf("off %v", m.ToolsOff)
	}
}

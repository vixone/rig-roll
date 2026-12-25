package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/skills"
)

// The guide to writing a role prompt goes to the Lead beside task-writing,
// which points to it instead of saying it again.
func TestTheRolePromptGuideIsWrittenBesideTaskWriting(t *testing.T) {
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	argsNow(t, f, dir, "lead") // a member start writes the skills
	got, err := os.ReadFile(filepath.Join(builtInSkill(dir), "role-prompts.md"))
	if err != nil || string(got) != string(skills.RolePrompts()) {
		t.Fatalf("the guide: %v\n%s", err, got)
	}
	skill, _ := skills.Builtin("task-writing")
	if !strings.Contains(string(skill), "role-prompts.md") {
		t.Fatalf("task-writing does not point to the guide:\n%s", skill)
	}
	if n := len(strings.Fields(string(got))); n > 500 {
		t.Errorf("the guide has %d words", n)
	}
	for _, w := range []string{"platform.claude.com", "developers.openai.com", "ai.google.dev", "docs.grok.com", "E-39", "E-85", "E-138", "E-142", "E-179"} {
		if !strings.Contains(string(got), w) {
			t.Errorf("the guide does not name %s", w)
		}
	}
}

// Every role prompt of the templates has the five sections of a role,
// leaves the project's facts and the owner's rules to them, and says what
// to do when what the member was told does not agree.
func TestEveryTemplatePromptHasItsSections(t *testing.T) {
	files, _ := filepath.Glob("../../templates/*/workers/*/worker.md")
	if len(files) < 13 {
		t.Fatalf("found %d prompts", len(files))
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		_, body, _, err := readPrompt(file)
		if err != nil {
			t.Fatal(err)
		}
		sec := ParseSections(body)
		for _, k := range []string{"role", "does", "never", "report", "done"} {
			if sec[k] == "" {
				t.Errorf("%s has no %q section", file, k)
			}
		}
		if sec["facts"] != "" || sec["rules"] != "" {
			t.Errorf("%s fills in the project's facts or the owner's rules", file)
		}
		if !strings.Contains(string(data), "disagree") {
			t.Errorf("%s does not say what to do when things disagree", file)
		}
	}
}

// A reported fault that does not happen changes nothing: every job the trial
// failed was a Debug team changing code that already did what was asked.
func TestDebugAndFixMayChangeNothing(t *testing.T) {
	for _, file := range []string{"factory.yaml", "workers/fixer/worker.md"} {
		data, err := os.ReadFile("../../templates/debug/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "change no product code and say so") {
			t.Errorf("%s gives no way to end without a change", file)
		}
	}
}

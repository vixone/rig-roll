package builder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/skills"
)

// The New factory chat finds the guide to writing a role prompt beside its
// skill, and the skill sends it there.
func TestTheNewFactoryChatHasTheRolePromptGuide(t *testing.T) {
	b, _ := newBuilder(t)
	c, err := b.Open("factory")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.ensure(c.ID); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(b.dir, "run", "skills", "new-factory")
	got, err := os.ReadFile(filepath.Join(dir, "role-prompts.md"))
	if err != nil || string(got) != string(skills.RolePrompts()) {
		t.Fatalf("the guide: %v", err)
	}
	if s, _ := os.ReadFile(filepath.Join(dir, "SKILL.md")); !strings.Contains(string(s), "role-prompts.md") {
		t.Fatalf("new-factory does not point to the guide:\n%s", s)
	}
}

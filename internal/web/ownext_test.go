package web

import (
	"os"
	"path/filepath"
	"testing"

	"rigroll/internal/factory"
)

// Only the owner switches one of his Pi extensions on: the Lead's team_seat
// is refused, and can switch it off.
func TestTheLeadCannotSwitchAnExtensionOn(t *testing.T) {
	pi := t.TempDir()
	id := filepath.Join(pi, "extensions", "mine.ts")
	os.MkdirAll(filepath.Dir(id), 0o755)
	os.WriteFile(id, []byte("export default function () {}\n"), 0o644)
	t.Setenv("RIGROLL_OWNER_PI", pi)
	e := startLead(t)
	on := func() bool {
		for _, m := range e.f().Members() {
			if m.Name == "builder" && len(m.Own) == 1 {
				return m.Own[0].On
			}
		}
		t.Fatal("the builder has no row for it")
		return false
	}
	body := map[string]any{"action": "set", "member": "builder", "extensions": []string{id}, "reason": "try"}
	e.refused("team_seat", body, "Only the owner switches an extension on, on the member's Tools and skills page.")
	if on() {
		t.Fatal("it was switched on")
	}
	ids := []string{id}
	if err := e.f().PatchMember("builder", factory.MemberPatch{Extensions: &ids}); err != nil {
		t.Fatal(err)
	}
	e.lead("team_seat", map[string]any{"action": "set", "member": "builder", "toolsOff": []string{"ext:" + id}, "reason": "not needed"})
	if on() {
		t.Fatal("it is still on")
	}
}

package members

import (
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

// Every ready-made member is whole: what the page shows, a stage, a prompt in
// the standard sections, and tools that go with its job.
func TestEveryMemberIsWhole(t *testing.T) {
	stage := regexp.MustCompile(`^[a-z][a-z-]{1,30}$`)
	names, stages := map[string]bool{}, map[string]bool{}
	for _, m := range All() {
		if names[m.Name] || stages[m.Stage] {
			t.Errorf("%s: its name or its stage is there twice", m.ID)
		}
		names[m.Name], stages[m.Stage] = true, true
		if m.Name == "" || len(strings.Fields(m.Words)) < 6 || !stage.MatchString(m.Stage) || m.Prompt == "" {
			t.Errorf("%s is not whole: %+v", m.ID, m)
		}
		if m.Job == "" || len(m.Job) > 80 || strings.HasSuffix(m.Job, ".") {
			t.Errorf("%s: the job is one short line without a full stop: %q", m.ID, m.Job)
		}
		if m.When != First && m.When != Plan && m.When != Build {
			t.Errorf("%s steps in at %q", m.ID, m.When)
		}
		if m.Changes != (m.Role == "implement") {
			t.Errorf("%s has the role %s and changes files: %v", m.ID, m.Role, m.Changes)
		}
		// The first stage of a reviewer is the one whose verdict routes a task.
		if m.Role == "review" || m.Role == "foreman" {
			t.Errorf("%s: the role %s belongs to the team's own", m.ID, m.Role)
		}
		for _, h := range []string{"Role", "What it does", "What it must not do", "How it reports", "When the work counts as done"} {
			if !strings.Contains("\n"+m.Body, "\n## "+h+"\n") {
				t.Errorf("%s has no section %q", m.ID, h)
			}
		}
	}
	if len(names) < 15 {
		t.Errorf("only %d members", len(names))
	}
	if _, ok := Get("tester"); !ok {
		t.Error("no tester")
	}
}

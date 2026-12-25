package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// What the Builder did stays the result of the task: the note on a merge
// conflict it resolved afterwards is not.
func TestAResolvedConflictKeepsTheWorkOfTheRun(t *testing.T) {
	f, _, _, _, _ := conflictRun(t, linear, []string{"analyst:spec", "builder:implement"}, func(work string) []pitest.Rule {
		return []pitest.Rule{fixes(work)}
	})
	secondCard(t, f)
	if got := item(t, f, "T-1").Run.Work; got != "Changed README." {
		t.Fatalf("work: %q", got)
	}
}

// The phone gets a research run's result as the checker left it, not the
// researcher's draft.
func TestTheResultOfAResearchRunIsTheCheckedOne(t *testing.T) {
	dir := researchProject(t)
	pitest.Use(t, research(t)...)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	v, err := f.AddSchedule(ScheduleChange{Text: ptr("Find a vacuum cleaner"), Kind: ptr(EveryDay), At: ptr("08:00"), Zone: ptr("Europe/Berlin")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ChangeSchedule(v.ID, ScheduleChange{Send: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	id, err := f.RunSchedule(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished(t, f, id)
	got := theNews(t, f, 1)[0].Result
	if !strings.Contains(got, "Model A is the best") || !strings.Contains(got, "Not met: ") || strings.Contains(got, "1: met") || strings.Contains(got, "VERDICT") {
		t.Fatalf("result: %q", got)
	}
}

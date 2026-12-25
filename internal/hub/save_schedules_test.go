package hub

import (
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

func TestARestoredTeamsSchedulesAreSwitchedOff(t *testing.T) {
	h, _, _ := savedTeam(t)
	f := h.Factory("a")
	text, kind, at := "Find the offers", "daily", "08:00"
	if _, err := f.AddSchedule(factory.ScheduleChange{Text: &text, Kind: &kind, At: &at}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "team.rigroll")
	if _, err := h.SaveTeam("a", file, false); err != nil {
		t.Fatal(err)
	}
	h.Close()

	h2 := otherHub(t)
	out, err := h2.RestoreTeam(file, filepath.Join(realDir(t), "place"), false)
	if err != nil {
		t.Fatal(err)
	}
	if notes := strings.Join(out.Notes, "\n"); !strings.Contains(notes, "SC-1") || !strings.Contains(notes, "switched off") {
		t.Errorf("the restore does not say the schedule is off: %q", notes)
	}
	h2.Start()
	got := h2.Factory("a").Schedules()
	if len(got) != 1 || got[0].Enabled || got[0].Next != "" || !strings.Contains(got[0].Note, "restored") {
		t.Fatalf("the restored schedules: %+v", got)
	}
}

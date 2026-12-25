package factory

import "testing"

// A held team does no work (design 4.11): a due schedule waits for release.
func TestAHeldTeamsScheduleOpensNoTaskUntilReleased(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	clock(t, "Europe/Berlin", "2026-05-01 07:00")
	id := daily(t, f)
	f.Close()
	if _, err := SetHeld(dir, true); err != nil {
		t.Fatal(err)
	}

	clock(t, "Europe/Berlin", "2026-05-01 09:00")
	f = heldOpen(t, dir)
	tick(f)
	if got := tasksOf(f, id); len(got) != 0 {
		t.Fatalf("a held team opened %v", got)
	}
	f.Release()
	if got := tasksOf(f, id); len(got) != 1 {
		t.Fatalf("after the release: %v", got)
	}
}

package factory

import "testing"

// The words under Blocked's name must fit on one line in a 140 px lane (T-193).
func TestBlockedHeadingWordsAreShort(t *testing.T) {
	if got := laneActs[LaneBlocked]; got != "rig-roll, after a merge" {
		t.Fatalf("Blocked's line is %q", got)
	}
}

package factory

import "testing"

// The old names in the moves logs stay as they are and count for the first
// stage of their kind.
func TestOldMovesCountForTheTeamsOwnLanes(t *testing.T) {
	lanes := teamLanes(defOf("lead", "find:a:triage", "fix:b:implement", "look:c:review"), true)
	moves := todaysLanes(lanes, []MoveLine{
		mv("2026-12-20T00:00:00Z", "T-1", "waiting", "planning"), mv("2026-12-20T01:00:00Z", "T-1", "planning", "building"),
		mv("2026-12-20T02:00:00Z", "T-1", "building", "reviewing"), mv("2026-12-20T03:00:00Z", "T-1", "reviewing", "building"),
		mv("2026-12-20T04:00:00Z", "T-1", "building", "fix"), // the upgrade's own line is no move
		mv("2026-12-20T05:00:00Z", "T-1", "fix", "done")})
	p := flowOf(lanes, FlowAll, flowAt(t, "2026-12-20T06:00:00Z"), moves, nil)
	if r := laneRow(t, p, "fix"); r.Stays != 2 || r.Total != 3*3600 || r.Name != "Fix" {
		t.Errorf("%+v", r)
	}
	if r := laneRow(t, p, "find"); r.Total != 3600 {
		t.Errorf("%+v", r)
	}
	if b := p.SentBack[0]; b.Kind != "verdict" || b.Count != 1 {
		t.Errorf("%+v", p.SentBack)
	}
	// A stage that has an old name keeps its moves.
	own := teamLanes(defOf("lead", "first:a:implement", "building:b:implement"), true)
	if m := todaysLanes(own, []MoveLine{mv("2026-12-20T00:00:00Z", "T-1", "waiting", "building")}); m[0].To != "building" {
		t.Errorf("%+v", m[0])
	}
}

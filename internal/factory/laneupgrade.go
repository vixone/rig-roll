package factory

// Until format 4 every team had the same three work lanes, planning,
// building and reviewing, picked by the kind of the stage's worker. The moves
// logs keep those names.

const (
	oldPlanning  = "planning"
	oldBuilding  = "building"
	oldReviewing = "reviewing"
)

// stageGone is the reason of a move to the owner when a task's stage left the
// blueprint (watch.go).
const stageGone = "Moved to the team's own lanes; its stage is gone."

// oldLane is the lane a stage's tasks stood in before, by its worker's role.
func oldLane(role string) string {
	switch role {
	case "foreman":
		return LaneLead
	case "spec", "triage":
		return oldPlanning
	case "review", "verify":
		return oldReviewing
	}
	return oldBuilding
}

// heir is the first of the lanes whose stage an old lane held.
func heir(lanes []teamLane, old string) (teamLane, bool) {
	for _, l := range lanes {
		if l.Kind == kindWork && oldLane(l.Role) == old {
			return l, true
		}
	}
	return teamLane{}, false
}

// todaysLanes puts the team's own lanes for the old names in moves read from
// the logs, which keep what was written: the first stage of each kind.
func todaysLanes(lanes []teamLane, moves []MoveLine) []MoveLine {
	now := map[string]string{}
	for _, old := range []string{oldPlanning, oldBuilding, oldReviewing} {
		if l, ok := heir(lanes, old); ok && !hasLane(lanes, old) {
			now[old] = l.ID
		}
	}
	for i := range moves {
		if l := now[moves[i].From]; l != "" {
			moves[i].From = l
		}
		if l := now[moves[i].To]; l != "" {
			moves[i].To = l
		}
	}
	return moves
}

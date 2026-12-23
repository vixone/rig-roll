package factory

import (
	"encoding/json"

	"rigroll/internal/store"
)

// Format 4 (task architecture spec §2.4): the work lanes are named by the
// team's stages. Until then every team had the same three, planning,
// building and reviewing, picked by the kind of the stage's worker, and a
// stage the Lead worked itself stood in the Lead's lane.

const (
	oldPlanning  = "planning"
	oldBuilding  = "building"
	oldReviewing = "reviewing"
)

// lanesRenamed and stageGone are the reasons of the upgrade's moves.
const (
	lanesRenamed = "Lanes are named by the stages now."
	stageGone    = "Moved to the team's own lanes; its stage is gone."
)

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
		if l.Kind == KindWork && oldLane(l.Role) == old {
			return l, true
		}
	}
	return teamLane{}, false
}

// carry is the lane and the stage a task saved in an old lane has now. No
// stage: its own is gone and no other took its lane.
func carry(lanes []teamLane, it *Item, lane string) (to, stage string) {
	stage = it.Run.Stage
	switch lane {
	case oldPlanning, oldBuilding, oldReviewing:
		if l := stageLane(lanes, stage); l != "" {
			return l, stage
		}
		l, ok := heir(lanes, lane)
		switch {
		case !ok:
			return LaneOwner, ""
		case stage == "": // not at a stage yet
			return l.ID, ""
		}
		return l.ID, l.Stage
	case LaneLead:
		if l := stageLane(lanes, stage); l != "" && it.Run.Step == "work" && runCard(it) == nil {
			return l, stage // a stage the Lead works itself
		}
	}
	return realLane(lanes, lane, stage), stage
}

// toFormat4 puts every task in its team's own lane, with one line in the
// moves log. Gen stays: nothing runs while a team opens, and a card asked
// before must still be answered.
func (u *upgrade) toFormat4() error {
	logged := map[string]bool{} // by a run a crash cut short
	for _, l := range (&Factory{dir: u.dir}).readMoves() {
		if l.Why == lanesRenamed || l.Why == stageGone {
			logged[l.Task] = true
		}
	}
	return u.eachItem(4, func(it *Item, b []byte) (map[string]json.RawMessage, error) {
		if !isTask(it) || it.Lane == "" {
			return nil, nil // a task from before lanes gets one when the team opens
		}
		lanes := teamLanes(u.def, u.git)
		set := map[string]json.RawMessage{}
		put := func(key string, v any) { set[key], _ = json.Marshal(v) }
		to, stage := carry(lanes, it, it.Lane)
		if it.LanePrev != "" {
			prev, was := carry(lanes, it, it.LanePrev)
			put("lanePrev", prev)
			if it.Lane == LaneStopped {
				stage = was // Continue goes on there
			}
		}
		if stage != it.Run.Stage {
			run, err := carryRun(b, stage)
			if err != nil {
				return nil, err
			}
			set["run"] = run
		}
		if to == it.Lane {
			return set, nil
		}
		why := lanesRenamed
		put("lane", to)
		if stage == "" && to == LaneOwner {
			// The watchdog asks the owner with a card when the team opens.
			why = stageGone
			put("laneWhy", why)
			put("summary", why)
			put("laneAt", now())
		}
		if !logged[it.ID] {
			l := MoveLine{At: now(), Task: it.ID, From: it.Lane, To: to, Who: "rig-roll", Why: why, Gen: it.Gen}
			u.next("the move of " + it.ID)
			if err := store.Append(movesFile(u.dir, monthOf(l.At)), l); err != nil {
				return nil, err
			}
		}
		return set, nil
	})
}

// carryRun is the run in a task's file with another stage: the one that took
// the lane over, or the way in when none did. What belonged to the stage
// that is gone goes with it.
func carryRun(b []byte, stage string) (json.RawMessage, error) {
	var file struct {
		Run map[string]json.RawMessage `json:"run"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		return nil, err
	}
	for _, k := range []string{"gate", "workItem", "fresh", "asking", "told", "brief", "briefIn"} {
		delete(file.Run, k)
	}
	file.Run["stage"], _ = json.Marshal(stage)
	if stage == "" {
		file.Run["step"] = json.RawMessage(`"route"`)
		delete(file.Run, "conflict")
	}
	return json.Marshal(file.Run)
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

package factory

import (
	"strings"

	"rigroll/internal/ofs"
)

// The lanes a team gets (task architecture spec §2, build L6): a fixed frame
// and, between Blocked and the Lead's lane, one work lane per stage of the
// blueprint in file order. A work lane's id is its stage's name. A team with
// no Lead has no lead lane, a project without git no merging lane.

// The kinds of lane: what a lane is for, whoever the team is.
const (
	KindPark  = "park"  // kept or held; nothing runs
	KindLine  = "line"  // rig-roll starts it
	KindWork  = "work"  // a stage's own lane
	KindAsk   = "ask"   // the Lead or the owner decides
	KindMerge = "merge" // rig-roll checks and merges
	KindEnd   = "end"
)

// teamLane is one lane of a team. Stage, Worker (the role that works it) and
// Role (that worker's kind: spec, implement, review and so on) are set for a
// work lane only.
type teamLane struct {
	ID, Name, Kind      string
	Stage, Worker, Role string
}

// teamLanes are a team's lanes in the board's order.
func teamLanes(def *ofs.Factory, git bool) []teamLane {
	var out []teamLane
	frame := func(id, kind string) { out = append(out, teamLane{ID: id, Name: laneNames[id], Kind: kind}) }
	frame(LaneBacklog, KindPark)
	frame(LaneWaiting, KindLine)
	frame(LaneBlocked, KindPark)
	frame(LaneHanded, KindPark)
	taken := map[string]bool{}
	for id := range laneNames {
		taken[id] = true
	}
	for _, s := range def.Blueprint.Root.Stages {
		id := s.Name
		for taken[strings.ToLower(id)] { // a lane is typed in any case
			id += "-stage"
		}
		taken[strings.ToLower(id)] = true
		l := teamLane{ID: id, Name: CapitalFirst(id), Kind: KindWork, Stage: s.Name, Worker: s.Worker}
		if w := def.Workers[s.Worker]; w != nil {
			l.Role = w.Role
		}
		out = append(out, l)
	}
	if def.Workers[def.Foreman] != nil {
		frame(LaneLead, KindAsk)
	}
	frame(LaneOwner, KindAsk)
	if git {
		frame(LaneMerging, KindMerge)
	}
	frame(LaneDone, KindEnd)
	frame(LaneStopped, KindEnd)
	return out
}

// stageLane is the lane of a stage among lanes, or "" when the blueprint has
// no such stage.
func stageLane(lanes []teamLane, stage string) string {
	for _, l := range lanes {
		if l.Kind == KindWork && l.Stage == stage {
			return l.ID
		}
	}
	return ""
}

func hasLane(lanes []teamLane, id string) bool {
	for _, l := range lanes {
		if l.ID == id {
			return true
		}
	}
	return false
}

// realLane is lane when the team has it, and else the lane its tasks stand
// in instead: the Lead's, the stage's own, the first stage's.
func realLane(lanes []teamLane, lane, stage string) string {
	if hasLane(lanes, lane) {
		return lane
	}
	if hasLane(lanes, LaneLead) {
		return LaneLead
	}
	if l := stageLane(lanes, stage); l != "" {
		return l
	}
	for _, l := range lanes {
		if l.Kind == KindWork {
			return l.ID
		}
	}
	return LaneOwner
}

// lanes are the team's lanes now, by its names. Call with f.mu held, as for
// everything below.
func (f *Factory) lanes() []teamLane {
	out := teamLanes(f.def, f.git)
	for i := range out {
		out[i].Name = f.laneName(out[i].ID)
	}
	return out
}

func (f *Factory) hasLane(id string) bool { return hasLane(teamLanes(f.def, f.git), id) }

// laneNamed is the team's lane somebody typed, in any case; what was typed
// when there is none.
func (f *Factory) laneNamed(typed string) string {
	typed = strings.TrimSpace(typed)
	if f.hasLane(typed) {
		return typed
	}
	for _, l := range f.lanes() {
		if strings.EqualFold(l.ID, typed) {
			return l.ID
		}
	}
	return typed
}

// laneName is a lane in words. The Lead's lane has the Lead's own name when
// the Lead works a stage too, as in the Solo team.
func (f *Factory) laneName(l string) string {
	if l == LaneLead && f.leadWorks() {
		return "Waiting on " + f.memberName(f.def.Foreman)
	}
	return LaneName(l)
}

// leadWorks says whether the Lead works a stage of the blueprint itself.
func (f *Factory) leadWorks() bool {
	for _, s := range f.def.Blueprint.Root.Stages {
		if s.Worker == f.def.Foreman {
			return true
		}
	}
	return false
}

// movesFrom are the lanes the table lets a task go to from a lane, for this
// team. A lane the team does not have (its stage was taken out of the
// blueprint) has the row of a work lane, so no task is stranded there.
func (f *Factory) movesFrom(from string) []string {
	if from == "" {
		return nil
	}
	lanes := teamLanes(f.def, f.git)
	row := laneMoves[laneWork]
	if !workLane(from) && hasLane(lanes, from) {
		row = laneMoves[from]
	}
	var out []string
	add := func(to string) {
		if to != from && !contains(out, to) {
			out = append(out, to)
		}
	}
	for _, to := range row {
		switch {
		case to == laneWork:
			for _, l := range lanes {
				if l.Kind == KindWork {
					add(l.ID)
				}
			}
		case to == LaneMerging && !f.git:
			add(LaneDone) // nothing is merged: the run ends there
		case hasLane(lanes, to):
			add(to)
		}
	}
	return out
}

// laneAllowed says whether the table allows a move. A lane to itself is no
// move.
func (f *Factory) laneAllowed(from, to string) bool { return contains(f.movesFrom(from), to) }

// noLane is why a move by hand cannot go to a lane the team does not have.
func (f *Factory) noLane(to string) string {
	switch strings.ToLower(to) {
	case LaneLead:
		return "This team has no Lead."
	case LaneMerging:
		if f.def.Report {
			return "A research team merges nothing."
		}
		return "This project has no git, so nothing is merged."
	}
	var ids []string
	for _, l := range f.lanes() {
		ids = append(ids, l.ID)
	}
	return "There is no lane \"" + to + "\". The lanes are: " + strings.Join(ids, ", ") + "."
}

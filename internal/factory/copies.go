package factory

import "rigroll/internal/ofs"

// CapFor is the team cap with which every member can reach its highest
// number of copies: theirs together, and one for the Lead.
func CapFor(def *ofs.Factory) int {
	n := 1
	for name, w := range def.Workers {
		if name != def.Foreman {
			n += w.Highest
		}
	}
	return n
}

// copiesSeat is the seats that set how many tasks run at once: the building
// seats, unless one other stage's seat may run more copies than all of them
// together, such as the worker of a custom team. Then that seat alone, the
// latest stage's on a tie. Beside building seats only a custom seat takes
// over, so a team's analyst or reviewer never does. The caller holds f.mu.
func (f *Factory) copiesSeat(build []*Role) []*Role {
	floor := 0
	for _, r := range build {
		floor += r.Highest
	}
	floor = max(floor, 1)
	var best *Role
	if f.def.Blueprint != nil {
		for _, s := range f.def.Blueprint.Root.Stages {
			for _, r := range f.roles {
				if r.Name == s.Worker && (r.Kind == "custom" || len(build) == 0) && r.Kind != "implement" && r.Name != f.def.Foreman && r.Highest > floor && (best == nil || r.Highest >= best.Highest) {
					best = r
				}
			}
		}
	}
	if best != nil {
		return []*Role{best}
	}
	return build
}

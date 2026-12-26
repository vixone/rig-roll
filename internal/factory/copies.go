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
// together and would otherwise never fill them. Then that seat alone, the
// latest stage's on a tie. Such a seat works before the last building stage,
// where no more tasks arrive than the builders' places let in, or is a custom
// seat, or there is no building seat at all. A later analyst or reviewer
// never takes over: built tasks wait for it, so its copies fill. The caller
// holds f.mu.
func (f *Factory) copiesSeat(build []*Role, most func(*Role) int) []*Role {
	floor := 0
	builds := map[string]bool{}
	for _, r := range build {
		floor += most(r)
		builds[r.Name] = true
	}
	floor = max(floor, 1)
	var best *Role
	if f.def.Blueprint != nil {
		stages := f.def.Blueprint.Root.Stages
		lastBuild := -1
		for i, s := range stages {
			if builds[s.Worker] {
				lastBuild = i
			}
		}
		for i, s := range stages {
			for _, r := range f.roles {
				if r.Name != s.Worker || r.Kind == "implement" || r.Name == f.def.Foreman || most(r) <= floor {
					continue
				}
				if (r.Kind == "custom" || lastBuild < 0 || i < lastBuild) && (best == nil || most(r) >= most(best)) {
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

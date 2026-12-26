package factory

// scaleNewTeams starts every new team with Scaling on. Only the package's
// tests set it: most of them are about teams that scale.
var scaleNewTeams bool

// switchScaling turns the team's Scaling on or off. The Lead's Pi starts
// again before its next turn, on the same session, so its prompt says what
// now holds, and the tasks not started say why they wait. Call with f.mu
// held.
func (f *Factory) switchScaling(on, byLead bool) {
	f.st.Config.NoScale = !on
	by := "you"
	if byLead {
		by = "the Lead"
	}
	if on {
		f.scaleLogLine("", "Scaling was switched on, by "+by+".")
	} else {
		f.scaleLogLine("", "Scaling was switched off, by "+by+": every role stays at its lowest.")
	}
	for _, m := range f.members {
		if m.Name == f.def.Foreman {
			m.mu.Lock()
			m.needRestart = true
			m.mu.Unlock()
		}
	}
	f.freshenLine()
}

// scalingLine tells the Lead whether Scaling is on. An agent alone has no
// copies to scale and no tool to switch it, so it hears nothing. Call with
// f.mu held.
func (f *Factory) scalingLine() string {
	if f.alone() { // alone.go
		return ""
	}
	if f.st.Config.NoScale {
		return "- Scaling is off: each member runs its lowest or fixed number of copies, and only that many tasks run at once. Switch it on only when the owner asks (team_settings, action set, scaling true); with it off, fix a number with scale_role or team_seat only when the owner asks.\n"
	}
	return "- Scaling is on: rig-roll adds copies while work waits, up to each member's highest. Switch it off only when the owner asks (team_settings, action set, scaling false).\n"
}

// offWaiting counts the tasks that wait because Scaling is off: those in
// line for a member whose copies are all busy and that could run more, and
// the new tasks in line that switching it on would start. Call with f.mu
// held.
func (f *Factory) offWaiting() int {
	if !f.st.Config.NoScale {
		return 0
	}
	waiting := map[string]bool{}
	for _, r := range f.roles {
		if r.Name == f.def.Foreman || f.st.Pins[r.Name] != nil || r.Highest <= f.floorOf(r) || !allBusy(f, r) {
			continue
		}
		for _, id := range f.roleLine(r.Name) {
			waiting[id] = true
		}
	}
	if _, _, held := f.newTaskHold(0); held && !f.sharedActive() {
		f.st.Config.NoScale = false
		_, _, still := f.newTaskHold(0)
		f.st.Config.NoScale = true
		if !still {
			for _, it := range f.newLine() {
				waiting[it.ID] = true
			}
		}
	}
	return len(waiting)
}

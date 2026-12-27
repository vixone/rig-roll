package factory

import "slices"

// The Lead of the team on rig-roll's own checkout makes new teams and crews
// (team_new; the action is in internal/web/teamnew.go). Nobody else does.

// MakesTeams says whether this factory's Lead has team_new: it may rebuild
// rig-roll and is not an agent alone.
func (f *Factory) MakesTeams() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.opt.TeamTools && f.opt.CanRebuild && !f.alone()
}

// OwnerTurn says whether the Lead is on a turn that the owner's own message
// started. An answer to a card is no message.
func (f *Factory) OwnerTurn() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.st.LeadQueue, func(t *leadTurn) bool {
		return t.Running && !t.Aside && t.Owner && t.Kind == "owner"
	})
}

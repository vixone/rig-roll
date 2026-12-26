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
	return slices.ContainsFunc(f.st.LeadQueue, func(t *LeadTurn) bool {
		return t.Running && !t.Aside && t.Owner && t.Kind == "owner"
	})
}

// teamNewLine is the Lead's prompt line about team_new.
const teamNewLine = "- team_new: make a new team (action team) or a crew for this team (action crew), only when the owner asks for one. When his message asks, make it in that same turn; with no folder or git address the team gets a new folder under rig-roll's projects folder. Then tell him its name, its folder and its address on the page, as the tool's answer gives them. Never ask for or take a key, token or password in the chat: for a git address that needs one, say that he gives it in the New factory window. In a turn his message did not start, rig-roll puts it to him on an approve card first.\n"

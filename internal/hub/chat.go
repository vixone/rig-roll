package hub

import (
	"errors"

	"rigroll/internal/chat"
)

// The hub is what the phone's bridge (internal/chat) talks to: the teams, in
// the order they were made, and their Leads.

var errNoTeam = errors.New("That team is not running.")

// ChatTeams are the teams the phone can talk to.
func (h *Hub) ChatTeams() []chat.Team {
	var out []chat.Team
	for _, e := range h.Entries() {
		out = append(out, chat.Team{ID: e.ID, Name: e.Name})
	}
	return out
}

// SayOutside gives a team's Lead the owner's words from the phone.
func (h *Hub) SayOutside(team, text, ref string) (bool, error) {
	f := h.Factory(team)
	if f == nil {
		return false, errNoTeam
	}
	return f.SayOutside(text, ref)
}

// OutsideReplies are a team's answers that have not gone back to the phone.
func (h *Hub) OutsideReplies(team string) []chat.Reply {
	f := h.Factory(team)
	if f == nil {
		return nil
	}
	var out []chat.Reply
	for _, r := range f.OutsideReplies() {
		out = append(out, chat.Reply(r))
	}
	return out
}

// OutsideSent forgets an answer that was taken over for sending.
func (h *Hub) OutsideSent(team, ref string) error {
	f := h.Factory(team)
	if f == nil {
		return errNoTeam
	}
	return f.OutsideSent(ref)
}

// Changed tells the page that something on the hub changed.
func (h *Hub) Changed() { h.notify() }

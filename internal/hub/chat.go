package hub

import (
	"errors"
	"strings"

	"rigroll/internal/chat"
	"rigroll/internal/factory"
)

// The hub is what the phone's bridge (internal/chat) talks to: the teams, in
// the order they were made, and their Leads.

var errNoTeam = errors.New("That team is not running.")

// ChatTeams are the teams the phone can talk to.
func (h *Hub) ChatTeams() []chat.Team {
	var out []chat.Team
	for _, e := range h.Entries() {
		out = append(out, chat.Team{ID: e.ID, Name: e.Name, Made: e.Created})
	}
	return out
}

// SayOutside gives a team's Lead the owner's words from the phone, with the
// message they answer, quoted, and any pictures.
func (h *Hub) SayOutside(team, text, quote, ref string, pictures [][]byte) (bool, bool, error) {
	f := h.Factory(team)
	if f == nil {
		return false, false, errNoTeam
	}
	return f.SayOutside(text, quote, ref, pictures)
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

// Files are those a team's Lead showed that wait for the phone.
func (h *Hub) Files(team string) []chat.File {
	f := h.Factory(team)
	if f == nil {
		return nil
	}
	var out []chat.File
	for _, x := range f.PhoneFiles() {
		out = append(out, chat.File(x))
	}
	return out
}

// FileSent forgets a file that was taken over for sending.
func (h *Hub) FileSent(team, ref string) error {
	f := h.Factory(team)
	if f == nil {
		return errNoTeam
	}
	return f.PhoneFileSent(ref)
}

// ReadFile reads a file of a team for the phone.
func (h *Hub) ReadFile(team, path string, limit int) ([]byte, error) {
	f := h.Factory(team)
	if f == nil {
		return nil, errNoTeam
	}
	return f.ReadPhoneFile(path, limit)
}

// OpenCards are the cards that wait on the owner, in every team.
func (h *Hub) OpenCards() []chat.Card {
	var out []chat.Card
	for _, e := range h.Entries() {
		f := h.Factory(e.ID)
		if f == nil {
			continue
		}
		for _, c := range f.PhoneCards() {
			out = append(out, chat.Card{Team: cardTeam(e), TeamName: e.Name, ID: c.ID, Item: c.Item,
				Task: c.Task, Kind: c.Kind, Question: c.Question, Why: c.Why, Yes: c.Yes, No: c.No, Facts: c.Facts, Words: c.Words})
		}
	}
	return out
}

// cardTeam names a team on the phone's cards. With when it was made: a team
// removed and made again may number its cards from the start.
func cardTeam(e Entry) string { return e.ID + "@" + e.Created }

// cardsOf is the team a card is of. there says it is still in the registry;
// f is nil while it cannot be opened.
func (h *Hub) cardsOf(team string) (f *factory.Factory, there bool) {
	id, _, _ := strings.Cut(team, "@")
	for _, e := range h.Entries() {
		if cardTeam(e) == team {
			return h.Factory(id), true
		}
	}
	return nil, false
}

// CardEnd says whether a card is still open, and if not what became of it.
// A team that cannot be opened keeps its cards as they are.
func (h *Hub) CardEnd(team, item, card string) (string, bool) {
	f, there := h.cardsOf(team)
	if !there {
		return "Closed: its team was removed.", false
	}
	if f == nil {
		return "", true
	}
	return f.PhoneCardEnd(item, card)
}

// CardQuestion is what a card asks, "" when it is no longer kept.
func (h *Hub) CardQuestion(team, item, card string) string {
	f, _ := h.cardsOf(team)
	if f == nil {
		return ""
	}
	return f.PhoneCardQuestion(item, card)
}

// AnswerCard answers a card as the page does.
func (h *Hub) AnswerCard(team, card, answer, text string, confirm bool) error {
	f, _ := h.cardsOf(team)
	if f == nil {
		return errNoTeam
	}
	err := f.AnswerWith(card, answer, text, confirm)
	if errors.Is(err, factory.ErrCheckFailed) {
		return chat.ErrCheckFailed
	}
	return err
}

// Changed tells the page that something on the hub changed.
func (h *Hub) Changed() { h.notify() }

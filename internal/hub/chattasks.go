package hub

import "rigroll/internal/chat"

// The hub's side of the phone's tasks (internal/chat/tasks.go).

// AddTask puts a task from the phone, with any pictures, in a team's line.
func (h *Hub) AddTask(team, text, ref string, pictures [][]byte) (string, bool, error) {
	f := h.Factory(team)
	if f == nil {
		return "", false, errNoTeam
	}
	return f.NewOutsideTask(text, ref, pictures)
}

// Standing is how a team stands.
func (h *Hub) Standing(team string) (chat.Standing, bool) {
	f := h.Factory(team)
	if f == nil {
		return chat.Standing{}, false
	}
	return chat.Standing(f.PhoneStanding()), true
}

// News are the ends and waits of every team that were not told yet.
func (h *Hub) News() []chat.News {
	var out []chat.News
	for _, e := range h.Entries() {
		f := h.Factory(e.ID)
		if f == nil {
			continue
		}
		for _, n := range f.PhoneNews() {
			out = append(out, chat.News{Team: e.ID, TeamName: e.Name, Item: n.Item, Key: n.Key, Card: n.Card, Task: n.Task,
				Schedule: n.Schedule, When: n.When, Send: n.Send, Phone: n.Phone, How: n.How, Report: n.Report, Result: n.Result,
				Merged: n.Merged, Sentence: n.Sentence, Need: n.Need})
		}
	}
	return out
}

// NewsSent forgets news that was taken over for the phone.
func (h *Hub) NewsSent(team, item, card string) {
	if f := h.Factory(team); f != nil {
		f.PhoneNewsSent(item, card)
	}
}

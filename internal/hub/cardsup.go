package hub

// Carrying cards to the team that gave the work, and back (T-311,
// factory/parentcards.go). It runs with the loop for handed work and acts
// only on what the two teams saved, so a restart goes on from there and no
// card is asked or answered twice.

import (
	"errors"
	"fmt"

	"rigroll/internal/factory"
)

// parentsOf are the teams that can answer f's cards now: each has a "hand"
// link to it, is open, is not held and has a Lead.
func (h *Hub) parentsOf(f *factory.Factory) factory.Parents {
	crewOf := ""
	for _, e := range h.Entries() {
		if e.ID == f.ID {
			crewOf = e.CrewOf
		}
	}
	p := factory.Parents{}
	for _, l := range h.Links() {
		if l.To != f.ID || l.When != "hand" {
			continue
		}
		from := h.Factory(l.From)
		if from == nil || !from.TakesCards() {
			continue
		}
		parent := factory.Parent{ID: l.From, Name: h.nameOf(l.From, from.Name)}
		if p.By == nil {
			p.By = map[string]factory.Parent{}
		}
		p.By[l.From] = parent
		if l.From == crewOf {
			p.Crew = &parent
		}
	}
	return p
}

// tellParents gives a team the parents it has now, without waiting for the
// next round.
func (h *Hub) tellParents(id string) {
	if f := h.Factory(id); f != nil && !f.Held() {
		f.SetParents(h.parentsOf(f))
	}
}

// cardsUp puts each card that waits on a parent in front of that parent's
// Lead, or gives it to the owner when the parent cannot take it, and closes
// the copies of cards that were settled where they were asked.
func (h *Hub) cardsUp(teams []*factory.Factory) {
	for _, f := range teams {
		if h.ctx.Err() != nil {
			return // closing: a team that shuts is not one that is gone
		}
		h.tellParents(f.ID)
	}
	for _, f := range teams {
		if f.Held() {
			continue
		}
		for _, u := range f.UpCards() {
			if h.ctx.Err() != nil {
				return
			}
			u.Card.Team, u.Card.Name = f.ID, h.nameOf(f.ID, f.Name)
			var to *factory.Factory
			if u.Parent.ID != "" {
				to = h.Factory(u.Parent.ID)
			}
			if to == nil {
				f.ReleaseUp(u.Card.Card, "No team can answer this card for you now.")
				continue
			}
			// Another error is a team that stops: the next round tries again.
			if err := to.MirrorCard(u); errors.Is(err, factory.ErrMirrorClosed) {
				f.ReleaseUp(u.Card.Card, "Its copy at "+u.Parent.Name+" is closed.")
			} else if err == nil {
				f.SetRelayed(u.Card.Card, to.Relayed(u.Card))
			}
		}
	}
	for _, f := range teams {
		if f.Held() {
			continue
		}
		for card, c := range f.Mirrors() {
			if h.ctx.Err() != nil {
				return
			}
			if asked := h.Factory(c.Team); asked != nil {
				if s := asked.CrewState(c); !s.Open {
					f.CloseMirror(card, s)
				}
				continue
			}
			h.mu.Lock()
			gone := !h.knownLocked(c.Team)
			h.mu.Unlock()
			if gone {
				f.CloseMirror(card, factory.CrewState{Why: c.Name + " was removed."})
			}
		}
	}
}

// onCrewAnswer takes the answer on a copy of a card to the team that asked.
func (h *Hub) onCrewAnswer(c factory.CrewCard, answer, text string, confirm bool, lead string, plan ...factory.PlanAnswer) error {
	f := h.Factory(c.Team)
	if f == nil {
		return fmt.Errorf("%s is not open, so its card cannot be answered now.", c.Name)
	}
	err := f.AnswerCrew(c, answer, text, confirm, lead, plan...)
	h.kickHanded()
	return err
}

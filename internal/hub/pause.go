package hub

// A team's pause takes the crews made for it along (T-331, docs/design.md
// 8.12). From marks a crew paused that way, so Resume wakes those and leaves
// one that was paused on its own.

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"rigroll/internal/factory"
)

// crewsUnder are the crews made for a team, and their crews.
func (h *Hub) crewsUnder(id string) []Entry {
	entries := h.Entries()
	var out []Entry
	for _, e := range entries {
		for up, n := e.CrewOf, 0; up != "" && n < len(entries); n++ {
			if up == id {
				out = append(out, e)
				break
			}
			i := slices.IndexFunc(entries, func(x Entry) bool { return x.ID == up })
			if i < 0 {
				break
			}
			up = entries[i].CrewOf
		}
	}
	return out
}

// PauseTeam pauses a team and the crews made for it, and says so. until is
// what factory.PauseEnd takes.
func (h *Hub) PauseTeam(id, by, until string) (string, error) {
	f, why := h.running(id)
	if f == nil {
		return "", errors.New("The team did not start, so it cannot be paused. " + why)
	}
	end, err := f.PauseEnd(until)
	if err != nil {
		return "", err
	}
	if err := f.Pause(by, end, ""); err != nil {
		return "", err
	}
	var with, failed []string
	for _, e := range h.crewsUnder(id) {
		c, _ := h.running(e.ID)
		if c == nil {
			failed = append(failed, e.Name)
			continue
		}
		if p := c.Paused(); p != nil && !goesWith(p, id, end) {
			continue // paused on its own before: it stays so
		}
		if err := c.Pause(by, end, id); err != nil {
			failed = append(failed, e.Name)
			continue
		}
		with = append(with, e.Name)
	}
	out := f.PauseLine()
	if len(with) > 0 {
		out += " Paused with it: " + strings.Join(with, ", ") + "."
	}
	if len(failed) > 0 {
		out += " Not paused, since it did not start: " + strings.Join(failed, ", ") + "."
	}
	return out, nil
}

// ResumeTeam ends a team's pause and that of the crews paused with it, and
// says what goes on. A crew never wakes its parent: it says the parent is
// still paused.
func (h *Hub) ResumeTeam(id string) (string, error) {
	f, why := h.running(id)
	if f == nil {
		return "", errors.New("The team did not start, so it cannot be resumed. " + why)
	}
	was := f.Resume()
	var woke []string
	for _, e := range h.crewsUnder(id) {
		if c, _ := h.running(e.ID); c != nil {
			if p := c.Paused(); p != nil && p.From == id && c.Resume() {
				woke = append(woke, e.Name)
			}
		}
	}
	name := h.nameOf(id, id)
	out := name + " goes on."
	if !was && len(woke) == 0 {
		out = name + " is not paused."
	}
	if len(woke) > 0 {
		out += " So does what was paused with it: " + strings.Join(woke, ", ") + "."
	}
	entries := h.Entries()
	if i := slices.IndexFunc(entries, func(e Entry) bool { return e.ID == id }); i >= 0 {
		if up := h.Factory(entries[i].CrewOf); up != nil && up.Paused() != nil {
			out += fmt.Sprintf(" %s is still paused: resume it on its own page or tell its Lead.", h.nameOf(up.ID, up.ID))
		}
	}
	return out, nil
}

// pauseAsParent pauses a new crew of a paused team.
func pauseAsParent(from, crew *factory.Factory) error {
	p := from.Paused()
	if p == nil {
		return nil
	}
	by := p.From
	if by == "" {
		by = from.ID
	}
	if p.Why != "" {
		crew.PauseAtLimit(&factory.LimitHit{Until: p.Until, Why: p.Why, Windows: from.LimitWindows()}, by)
		return nil
	}
	return crew.Pause(p.By, p.Until, by)
}

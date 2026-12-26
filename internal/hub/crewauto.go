package hub

// A crew starts on auto mode, and its link hands work over without a card:
// the owner asked for each hand-over already.

import (
	"path/filepath"
	"slices"
	"strings"

	"rigroll/internal/factory"
	"rigroll/internal/store"
)

// crewAutoWords is what making a crew says about it.
const crewAutoWords = "Auto mode is on: the crew goes on without asking, except when really blocked. Switch it off with the Auto button on the crew's page or in Settings, How work runs."

// markCrewAuto remembers that a crew has had its auto start, so that no
// restart gives it again over what the owner switched since.
func (h *Hub) markCrewAuto(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	i := slices.IndexFunc(h.reg, func(e Entry) bool { return e.ID == id })
	if i < 0 {
		return &NoFactoryError{id}
	}
	h.reg[i].CrewAuto = true
	return store.WriteJSON(filepath.Join(h.opt.Home, "registry.json"), h.reg)
}

// startOldCrews gives the crews made before the same start, once. One that is
// held or cannot start gets it at a later start.
func (h *Hub) startOldCrews() {
	for _, e := range h.Entries() {
		f := h.Factory(e.ID)
		if e.CrewOf == "" || e.CrewAuto || f == nil || f.Held() {
			continue
		}
		if err := h.startOldCrew(e, f); err != nil {
			f.ActivityNote("A crew now starts on auto mode, but rig-roll could not switch this one over: " + err.Error() + " It tries again at the next start.")
		}
	}
}

func (h *Hub) startOldCrew(e Entry, f *factory.Factory) error {
	var changed []string
	if !f.Config().Auto {
		auto := true
		if err := f.PatchConfig(factory.ConfigPatch{Auto: &auto}); err != nil {
			return err
		}
		changed = append(changed, "Auto mode is on: the team goes on without asking, except when really blocked. Switch it off with the Auto button.")
	}
	for _, l := range h.Links() {
		if l.From == e.CrewOf && l.To == e.ID && l.When == "hand" && l.Ask {
			if err := h.SetLinkAsk(l.ID, false); err != nil {
				return err
			}
			changed = append(changed, h.nameOf(e.CrewOf, e.CrewOf)+" now hands this team work without a card. Ask me first can be switched on again on the link, on All factories.")
		}
	}
	if err := h.markCrewAuto(e.ID); err != nil {
		return err
	}
	if len(changed) > 0 {
		f.ActivityNote("A crew now starts on auto mode, so rig-roll switched this one over once. " + strings.Join(changed, " "))
	}
	return nil
}

package hub

import (
	"errors"
	"path/filepath"
	"slices"

	"rigroll/internal/store"
)

// SwapFactories changes the places of two factories. The registry's order is
// the order of the cards on All factories.
func (h *Hub) SwapFactories(a, b string) error {
	if err := h.swapEntries(a, b); err != nil {
		return err
	}
	h.notify()
	return nil
}

func (h *Hub) swapEntries(a, b string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	i := slices.IndexFunc(h.reg, func(e Entry) bool { return e.ID == a })
	j := slices.IndexFunc(h.reg, func(e Entry) bool { return e.ID == b })
	if i < 0 || j < 0 || i == j {
		return errors.New("There are no such two factories to swap.")
	}
	reg := slices.Clone(h.reg)
	reg[i], reg[j] = reg[j], reg[i]
	if err := store.WriteJSON(filepath.Join(h.opt.Home, "registry.json"), reg); err != nil {
		return err
	}
	h.reg = reg
	return nil
}

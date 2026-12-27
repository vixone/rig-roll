package hub

import (
	"errors"
	"slices"

	"rigroll/internal/store"
)

// MoveFactory puts a factory before another one, or last when before is "".
// The registry's order is the order of the factories in the page's bar.
func (h *Hub) MoveFactory(id, before string) error {
	if err := h.moveEntry(id, before); err != nil {
		return err
	}
	h.notify()
	return nil
}

func (h *Hub) moveEntry(id, before string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	i, j := h.entryLocked(id), h.entryLocked(before)
	if i < 0 || i == j || (before != "" && j < 0) {
		return errors.New("There is no such place to move the factory to.")
	}
	e := h.reg[i]
	reg := slices.Delete(slices.Clone(h.reg), i, i+1)
	if before == "" {
		j = len(reg)
	} else if j > i {
		j--
	}
	reg = slices.Insert(reg, j, e)
	if err := store.WriteJSON(h.registryPath(), reg); err != nil {
		return err
	}
	h.reg = reg
	return nil
}

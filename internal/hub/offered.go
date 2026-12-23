package hub

import (
	"rigroll/internal/factory"
	"rigroll/internal/offered"
)

// Offered is the store of the packages of others, installed on the owner's
// click for every team on this computer.
func (h *Hub) Offered() *offered.Store { return h.offered }

// offeredChanged tells the teams and the page what the store did: files is
// true when what is installed may have changed.
func (h *Hub) offeredChanged(id string, files bool) {
	if files {
		h.mu.Lock()
		fs := make([]*factory.Factory, 0, len(h.factories))
		for _, f := range h.factories {
			fs = append(fs, f)
		}
		h.mu.Unlock()
		for _, f := range fs {
			f.OfferedChanged(id)
		}
	}
	h.notify()
}

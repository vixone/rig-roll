package hub

import "rigroll/internal/offered"

// Offered is the store of the packages of others, installed on the owner's
// click for every team on this computer.
func (h *Hub) Offered() *offered.Store { return h.offered }

// offeredChanged tells the teams and the page what the store did: files is
// true when what is installed may have changed.
func (h *Hub) offeredChanged(id string, files bool) {
	for _, f := range h.allFactories() {
		f.OfferedChanged(id, files)
	}
	h.notify()
}

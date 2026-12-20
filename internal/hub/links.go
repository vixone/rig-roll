package hub

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"rigroll/internal/store"
)

// Link passes finished work from one factory to the Lead of another: when a
// task in From ends as done, its result opens a task for To's Lead
// (handover.go), after a card for the owner when Ask is set.
type Link struct {
	ID   string `json:"id"`
	From string `json:"from"`
	To   string `json:"to"`
	When string `json:"when"` // when the Lead should hand over
	Why  string `json:"why"`  // what the other side should do with it
	Ask  bool   `json:"ask"`  // ask the owner before each handover
}

func (h *Hub) linksPath() string { return filepath.Join(h.opt.Home, "links.json") }

func (h *Hub) loadLinks() error {
	if _, err := store.ReadJSON(h.linksPath(), &h.links); err != nil {
		return fmt.Errorf("%s is damaged: %w", h.linksPath(), err)
	}
	return nil
}

// Links lists the links, never nil. Links to factories that are no longer
// in the registry are left out.
func (h *Hub) Links() []Link {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []Link{}
	for _, l := range h.links {
		if h.knownLocked(l.From) && h.knownLocked(l.To) {
			out = append(out, l)
		}
	}
	return out
}

func (h *Hub) knownLocked(id string) bool {
	for _, e := range h.reg {
		if e.ID == id {
			return true
		}
	}
	return false
}

// AddLink makes a link between two factories.
func (h *Hub) AddLink(from, to, when, why string, ask bool) (Link, error) {
	l := Link{From: from, To: to, When: strings.TrimSpace(when), Why: strings.TrimSpace(why), Ask: ask}
	h.mu.Lock()
	if !h.knownLocked(from) || !h.knownLocked(to) {
		h.mu.Unlock()
		return Link{}, errors.New("Pick two factories that exist.")
	}
	if from == to {
		h.mu.Unlock()
		return Link{}, errors.New("A factory cannot hand work to itself.")
	}
	for _, x := range h.links {
		if x.From == from && x.To == to {
			h.mu.Unlock()
			return Link{}, ErrLinkExists
		}
	}
	for {
		b := make([]byte, 4)
		rand.Read(b)
		l.ID = "lnk-" + hex.EncodeToString(b)
		if h.linkIndexLocked(l.ID) < 0 {
			break
		}
	}
	next := append(append([]Link(nil), h.links...), l)
	if err := store.WriteJSON(h.linksPath(), next); err != nil {
		h.mu.Unlock()
		return Link{}, err
	}
	h.links = next
	h.mu.Unlock()
	h.notify()
	return l, nil
}

// ErrLinkExists is returned for a second link between the same two factories.
var ErrLinkExists = errors.New("That link already exists.")

// ErrNoLink is returned for a link id that is not there.
var ErrNoLink = errors.New("There is no such link.")

func (h *Hub) linkIndexLocked(id string) int {
	for i, l := range h.links {
		if l.ID == id {
			return i
		}
	}
	return -1
}

// SetLinkAsk switches a link between Ask me first and Automatic.
func (h *Hub) SetLinkAsk(id string, ask bool) error {
	h.mu.Lock()
	i := h.linkIndexLocked(id)
	if i < 0 {
		h.mu.Unlock()
		return ErrNoLink
	}
	next := append([]Link(nil), h.links...)
	next[i].Ask = ask
	if err := store.WriteJSON(h.linksPath(), next); err != nil {
		h.mu.Unlock()
		return err
	}
	h.links = next
	h.mu.Unlock()
	h.notify()
	return nil
}

// RemoveLink removes a link.
func (h *Hub) RemoveLink(id string) error {
	h.mu.Lock()
	i := h.linkIndexLocked(id)
	if i < 0 {
		h.mu.Unlock()
		return ErrNoLink
	}
	next := append(append([]Link(nil), h.links[:i]...), h.links[i+1:]...)
	if err := store.WriteJSON(h.linksPath(), next); err != nil {
		h.mu.Unlock()
		return err
	}
	h.links = next
	h.mu.Unlock()
	h.notify()
	return nil
}

// dropLinksLocked removes the links of a factory that is removed. It also
// drops links to factories that are no longer registered.
func (h *Hub) dropLinksLocked(id string) error {
	next := []Link{}
	for _, l := range h.links {
		if l.From != id && l.To != id && h.knownLocked(l.From) && h.knownLocked(l.To) {
			next = append(next, l)
		}
	}
	if len(next) == len(h.links) {
		return nil
	}
	if err := store.WriteJSON(h.linksPath(), next); err != nil {
		return err
	}
	h.links = next
	return nil
}

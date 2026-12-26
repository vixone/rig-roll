package hub

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"rigroll/internal/factory"
	"rigroll/internal/store"
)

// Link passes work from one factory to the Lead of another. A "done" link:
// when a task in From ends as done, its result opens a task for To's Lead
// (handover.go). A "hand" link: it carries only what From's Lead hands over
// (handed.go). Either raises a card for the owner first when Ask is set. The owner's
// Prompt is the link: it goes along with each piece of work, and the
// receiving Lead decides whether it applies and what to do.
type Link struct {
	ID     string `json:"id"`
	From   string `json:"from"`
	To     string `json:"to"`
	When   string `json:"when"`   // "done" or "hand"
	Prompt string `json:"prompt"` // the owner's words: what should happen
	Ask    bool   `json:"ask"`    // ask the owner before each handover
	// Into is the lane the work lands in: "" for Waiting, or "backlog".
	Into string `json:"into,omitempty"`
	// Trouble is why a link with a server's team passes nothing now; it is
	// not kept in links.json.
	Trouble string `json:"trouble,omitempty"`
	// Why is the old name of Prompt; a links.json from before is read
	// with it moved into Prompt.
	Why string `json:"why,omitempty"`
}

// MaxLinkPrompt is the longest prompt a link takes, in characters.
const MaxLinkPrompt = 1000

// cleanPrompt checks the owner's prompt for a link.
func cleanPrompt(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("Say what should happen between these two.")
	}
	if len([]rune(p)) > MaxLinkPrompt {
		return "", fmt.Errorf("Keep it under %d characters.", MaxLinkPrompt)
	}
	return p, nil
}

// cleanInto checks a link's lane: waiting (or "") and backlog.
func cleanInto(into string) (string, error) {
	switch into = strings.ToLower(strings.TrimSpace(into)); into {
	case "", factory.LaneWaiting:
		return "", nil
	case factory.LaneBacklog:
		return into, nil
	}
	return "", errors.New("Work passed on goes into waiting or backlog.")
}

func (h *Hub) linksPath() string { return filepath.Join(h.opt.Home, "links.json") }

func (h *Hub) loadLinks() error {
	if _, err := store.ReadJSON(h.linksPath(), &h.links); err != nil {
		return fmt.Errorf("%s is damaged: %w", h.linksPath(), err)
	}
	for i := range h.links {
		l := &h.links[i]
		if l.Prompt == "" {
			l.Prompt = strings.TrimSpace(l.Why)
		}
		l.Why = ""
		if l.When == "" {
			l.When = "done"
		}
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
			l.Trouble = h.far.trouble[l.ID]
			out = append(out, l)
		}
	}
	return out
}

// knownLocked says whether id is a team of this rig-roll, or names a
// server's team, which only disconnecting the server takes away.
func (h *Hub) knownLocked(id string) bool {
	if isFar(id) {
		return farRef.MatchString(id)
	}
	for _, e := range h.reg {
		if e.ID == id {
			return true
		}
	}
	return false
}

// AddLink makes a link between two factories, from the one whose work is
// passed on to the one whose Lead gets it, with the owner's prompt.
func (h *Hub) AddLink(from, to, prompt string, ask bool) (Link, error) {
	return h.AddLinkInto(from, to, prompt, ask, "")
}

// AddLinkInto is AddLink with the lane the work lands in: waiting (or "")
// or backlog.
func (h *Hub) AddLinkInto(from, to, prompt string, ask bool, into string) (Link, error) {
	return h.AddLinkWhen(from, to, prompt, ask, into, "")
}

// AddLinkWhen is AddLinkInto with the kind of link: "done" (or "") passes on
// finished work, "hand" only what the Lead hands over, which needs two teams
// here on clones of one repository and takes no lane.
func (h *Hub) AddLinkWhen(from, to, prompt string, ask bool, into, when string) (Link, error) {
	switch when = strings.ToLower(strings.TrimSpace(when)); when {
	case "":
		when = "done"
	case "done":
	case "hand":
		into = ""
	default:
		return Link{}, errors.New("A link passes on finished work (done) or what the Lead hands over (hand).")
	}
	into, err := cleanInto(into)
	if err != nil {
		return Link{}, err
	}
	p, err := cleanPrompt(prompt)
	if err != nil {
		return Link{}, err
	}
	l := Link{From: from, To: to, When: when, Prompt: p, Ask: ask, Into: into}
	if isFar(from) || isFar(to) {
		if when == "hand" {
			return Link{}, errors.New("Work can be handed only to a team on this computer.")
		}
		return h.addFarLink(l)
	}
	h.mu.Lock()
	known := h.knownLocked(from) && h.knownLocked(to)
	h.mu.Unlock()
	if !known {
		return Link{}, errors.New("Pick two factories that exist.")
	}
	if from == to {
		return Link{}, errors.New("A factory cannot hand work to itself.")
	}
	if when == "hand" {
		if err := h.handPair(from, to); err != nil {
			return Link{}, err
		}
	}
	if l, err = h.keepLink(l); err != nil {
		return Link{}, err
	}
	if when == "hand" {
		h.tellParents(to) // cardsup.go: its first card goes up
	}
	h.notify()
	return l, nil
}

var farRef = regexp.MustCompile(`^[a-z0-9-]+~[a-z0-9-]+$`)

// keepLink gives a checked link its id and writes it, unless the two are
// linked already.
func (h *Hub) keepLink(l Link) (Link, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, x := range h.links {
		if x.From == l.From && x.To == l.To {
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
		return Link{}, err
	}
	h.links = next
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
	return h.changeLink(id, func(l *Link) { l.Ask = ask })
}

// SetLinkPrompt changes a link's prompt; the next piece of work passed on
// carries the new one.
func (h *Hub) SetLinkPrompt(id, prompt string) error {
	p, err := cleanPrompt(prompt)
	if err != nil {
		return err
	}
	return h.changeLink(id, func(l *Link) { l.Prompt = p })
}

// SetLinkInto changes the lane a link's work lands in.
func (h *Hub) SetLinkInto(id, into string) error {
	into, err := cleanInto(into)
	if err != nil {
		return err
	}
	if l, ok := h.linkByID(id); ok && l.When == "hand" {
		return errors.New("Work that is handed over has no lane to pick.")
	}
	return h.changeLink(id, func(l *Link) { l.Into = into })
}

func (h *Hub) changeLink(id string, change func(*Link)) error {
	h.mu.Lock()
	i := h.linkIndexLocked(id)
	if i < 0 {
		h.mu.Unlock()
		return ErrNoLink
	}
	next := append([]Link(nil), h.links...)
	change(&next[i])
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

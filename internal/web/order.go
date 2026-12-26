package web

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
)

// swapFactories changes the places of two cards of one section of All
// factories. This computer's order is the registry's; a server's is kept here
// with the server, which is not asked.
func (s *Server) swapFactories(w http.ResponseWriter, r *http.Request) {
	var in struct{ A, B string }
	if !read(w, r, &in) {
		return
	}
	sa, a, farA := strings.Cut(in.A, "~")
	sb, b, farB := strings.Cut(in.B, "~")
	err := errors.New("A card only changes places within its own section.")
	switch {
	case !farA && !farB:
		err = s.Hub.SwapFactories(in.A, in.B)
	case farA && farB && sa == sb:
		err = s.swapOnServer(sa, a, b)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, map[string]string{})
}

func (s *Server) swapOnServer(server, a, b string) error {
	if err := s.swapKept(server, a, b); err != nil {
		return err
	}
	s.wakeServers()
	return nil
}

func (s *Server) swapKept(server, a, b string) error {
	rm := s.findServer(server)
	s.remotes.mu.Lock()
	defer s.remotes.mu.Unlock()
	if rm == nil || !slices.Contains(s.remotes.list, rm) {
		return errors.New("No such server is connected.")
	}
	rm.mu.Lock()
	was := rm.entry.Order
	order := teamIDs(ordered(rm.view.Factories, was))
	i, j := slices.Index(order, a), slices.Index(order, b)
	if i < 0 || j < 0 || i == j {
		rm.mu.Unlock()
		return errors.New("There are no such two factories to swap.")
	}
	order[i], order[j] = order[j], order[i]
	rm.entry.Order = order
	rm.mu.Unlock()
	err := s.saveServers(s.remotes.list)
	if err != nil {
		rm.mu.Lock()
		rm.entry.Order = was
		rm.mu.Unlock()
	}
	return err
}

func teamID(raw json.RawMessage) string {
	var f struct{ ID string }
	json.Unmarshal(raw, &f)
	return f.ID
}

func teamIDs(teams []json.RawMessage) []string {
	ids := make([]string, len(teams))
	for i, raw := range teams {
		ids[i] = teamID(raw)
	}
	return ids
}

// ordered is a copy of a server's teams in the owner's order. A team that is
// not in it, a new one, comes after, as the server lists it.
func ordered(teams []json.RawMessage, order []string) []json.RawMessage {
	out := slices.Clone(teams)
	at := func(raw json.RawMessage) int {
		if i := slices.Index(order, teamID(raw)); i >= 0 {
			return i
		}
		return len(order)
	}
	if len(order) > 0 {
		slices.SortStableFunc(out, func(a, b json.RawMessage) int { return cmp.Compare(at(a), at(b)) })
	}
	return out
}

// keptOrder drops from the order the teams the server has no more, so that a
// new team of an old name comes last.
func keptOrder(order []string, teams []json.RawMessage) []string {
	ids := teamIDs(teams)
	return slices.DeleteFunc(slices.Clone(order), func(id string) bool { return !slices.Contains(ids, id) })
}

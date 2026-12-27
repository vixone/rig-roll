package web

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
)

// moveFactory puts a factory before another one of its section of the bar, or
// last in it when before is "". This computer's order is the registry's; a
// server's is kept here with the server, which is not asked.
func (s *Server) moveFactory(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Before string }
	if !read(w, r, &in) {
		return
	}
	sa, id, far := strings.Cut(in.ID, "~")
	sb, before, farB := strings.Cut(in.Before, "~")
	err := errors.New("A factory only moves within its own section.")
	switch {
	case !far && !farB:
		err = s.Hub.MoveFactory(in.ID, in.Before)
	case far && (in.Before == "" || (farB && sa == sb)):
		err = s.moveOnServer(sa, id, before)
	}
	answer(w, http.StatusBadRequest, map[string]string{}, err)
}

func (s *Server) moveOnServer(server, id, before string) error {
	if err := s.moveKept(server, id, before); err != nil {
		return err
	}
	s.wakeServers()
	return nil
}

func (s *Server) moveKept(server, id, before string) error {
	rm := s.findServer(server)
	s.remotes.mu.Lock()
	defer s.remotes.mu.Unlock()
	if rm == nil || !slices.Contains(s.remotes.list, rm) {
		return errors.New("No such server is connected.")
	}
	rm.mu.Lock()
	was := rm.entry.Order
	order := teamIDs(ordered(rm.view.Factories, was))
	i, j := slices.Index(order, id), slices.Index(order, before)
	if i < 0 || i == j || (before != "" && j < 0) {
		rm.mu.Unlock()
		return errors.New("There is no such place to move the factory to.")
	}
	order = slices.Delete(order, i, i+1)
	if before == "" {
		j = len(order)
	} else if j > i {
		j--
	}
	order = slices.Insert(order, j, id)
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

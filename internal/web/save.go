package web

// Saving and restoring a whole team for the command line (hub/save.go), and
// what a held team refuses.

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"rigroll/internal/factory"
)

// commandLine says the path is one only rig-roll's command line calls.
func commandLine(path string) bool {
	switch path {
	case "/api/shutdown", "/api/save", "/api/restore", "/api/release":
		return true
	}
	return false
}

// ownCommand refuses a call that does not carry the command line's token.
func (s *Server) ownCommand(w http.ResponseWriter, r *http.Request, what string) bool {
	got := r.Header.Get("X-Rigroll-Token")
	if s.Token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) != 1 {
		fail(w, http.StatusForbidden, errors.New("Only rig-roll's own command line can "+what+"."))
		return false
	}
	return true
}

// heldTeam refuses a change to a held team: it does no work until the owner
// releases it. Removing it is still allowed.
func (s *Server) heldTeam(w http.ResponseWriter, r *http.Request) bool {
	at, ok := strings.CutPrefix(r.URL.Path, "/api/f/")
	if !ok || s.Hub == nil || r.Method == http.MethodGet || r.Method == http.MethodHead {
		return false
	}
	id, rest, _ := strings.Cut(at, "/")
	if rest == "" && r.Method == http.MethodDelete {
		return false
	}
	f := s.Hub.Factory(id)
	if f == nil || !f.Held() {
		return false
	}
	fail(w, http.StatusConflict, errors.New(factory.HeldSaid(id)))
	return true
}

func (s *Server) saveTeam(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID, File string
		Move     bool
	}
	if !s.ownCommand(w, r, "save a team") || !read(w, r, &in) {
		return
	}
	out, err := s.Hub.SaveTeam(in.ID, in.File, in.Move)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, out)
}

func (s *Server) restoreTeam(w http.ResponseWriter, r *http.Request) {
	var in struct {
		File, Project string
		Go            bool
	}
	if !s.ownCommand(w, r, "restore a team") || !read(w, r, &in) {
		return
	}
	out, err := s.Hub.RestoreTeam(in.File, in.Project, in.Go)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, out)
}

func (s *Server) releaseTeam(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID string }
	if !s.ownCommand(w, r, "release a team") || !read(w, r, &in) {
		return
	}
	if err := s.Hub.Release(in.ID); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]string{})
}

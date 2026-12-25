package web

import (
	"errors"
	"net/http"

	"rigroll/internal/hub"
)

// crewPreview says what a crew for the team would be, or why it cannot have
// one, for the window that makes it. It changes nothing.
func (s *Server) crewPreview(w http.ResponseWriter, r *http.Request) {
	p, err := s.Hub.CrewPreview(r.PathValue("id"), r.URL.Query().Get("name"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	reply(w, 200, p)
}

// makeCrew makes the crew: a clone, a team on it and the link.
func (s *Server) makeCrew(w http.ResponseWriter, r *http.Request) {
	var in hub.CrewRequest
	if !read(w, r, &in) {
		return
	}
	out, err := s.Hub.MakeCrew(r.PathValue("id"), in)
	var none *hub.NoFactoryError
	switch {
	case errors.As(err, &none):
		fail(w, http.StatusNotFound, err)
	case err != nil:
		fail(w, http.StatusBadRequest, err)
	default:
		reply(w, 200, out)
	}
}

package web

// Pause and Resume on a team's page (T-331, docs/design.md 8.12). The Lead's
// team_pause does the same (actions.go).

import (
	"net/http"

	"rigroll/internal/factory"
)

func (s *Server) pauseTeam(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct{ Until string }
	if !read(w, r, &in) {
		return
	}
	s.pauseSaid(w)(s.Hub.PauseTeam(f.ID, "you", in.Until))
}

func (s *Server) resumeTeam(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	s.pauseSaid(w)(s.Hub.ResumeTeam(f.ID))
}

// pauseSaid answers with the sentence about what was done.
func (s *Server) pauseSaid(w http.ResponseWriter) func(string, error) {
	return func(said string, err error) {
		answer(w, http.StatusConflict, map[string]string{"said": said}, err)
	}
}

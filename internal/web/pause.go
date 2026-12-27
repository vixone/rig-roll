package web

// Pause and Resume on a team's page (T-331, docs/design.md 8.12). The Lead's
// team_pause does the same (actions.go).

import "net/http"

func (s *Server) pauseTeam(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	var in struct{ Until string }
	if !read(w, r, &in) {
		return
	}
	s.pauseSaid(w)(s.Hub.PauseTeam(f.ID, "you", in.Until))
}

func (s *Server) resumeTeam(w http.ResponseWriter, r *http.Request) {
	if f := s.fac(w, r); f != nil {
		s.pauseSaid(w)(s.Hub.ResumeTeam(f.ID))
	}
}

// pauseSaid answers with the sentence about what was done.
func (s *Server) pauseSaid(w http.ResponseWriter) func(string, error) {
	return func(said string, err error) {
		if err != nil {
			fail(w, http.StatusConflict, err)
			return
		}
		reply(w, 200, map[string]string{"said": said})
	}
}

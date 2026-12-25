package web

// What a team about to be made would run on, for the New factory window and
// the builder's card (internal/hub/latest.go).

import (
	"errors"
	"net/http"

	"rigroll/internal/hub"
)

func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		hub.CreateRequest
		// Chat names a builder chat: its proposal is what is previewed.
		Chat string `json:"chat"`
	}
	if !read(w, r, &in) {
		return
	}
	if in.Chat != "" {
		if !s.builderReady(w) {
			return
		}
		spec, folder := s.Builder.Proposed(in.Chat)
		if spec == "" {
			fail(w, http.StatusConflict, errors.New("There is nothing proposed to confirm."))
			return
		}
		in.SpecDir, in.Builtin = spec, s.Builder.ProposedTemplate(in.Chat)
		// A git address takes the folder's place (ConfirmFrom).
		if in.Project == "" && in.Git == "" {
			in.Project = folder
		}
	}
	out, err := s.Hub.Preview(in.CreateRequest)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, out)
}

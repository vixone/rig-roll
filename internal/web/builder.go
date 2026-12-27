package web

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"rigroll/internal/builder"
	"rigroll/internal/factory"
	"rigroll/internal/hub"
)

func (s *Server) builderReady(w http.ResponseWriter) bool {
	if s.Builder == nil {
		fail(w, http.StatusServiceUnavailable, errors.New("The builder is not available in this server."))
		return false
	}
	return true
}

func (s *Server) builderOpen(w http.ResponseWriter, r *http.Request) {
	if !s.builderReady(w) {
		return
	}
	var in struct{ Kind string }
	if !read(w, r, &in) {
		return
	}
	c, err := s.Builder.Open(in.Kind)
	answer(w, http.StatusBadRequest, c, err)
}

func (s *Server) builderGet(w http.ResponseWriter, r *http.Request) {
	if !s.builderReady(w) {
		return
	}
	c, ok := s.Builder.Get(r.PathValue("chat"))
	if !ok {
		fail(w, http.StatusNotFound, errors.New("This dialog has ended. Open it again."))
		return
	}
	reply(w, 200, c)
}

func (s *Server) builderSay(w http.ResponseWriter, r *http.Request) {
	if !s.builderReady(w) {
		return
	}
	var in struct{ Text, Folder string }
	if !read(w, r, &in) {
		return
	}
	s.Builder.SetLine(r.PathValue("chat"), in.Folder)
	answer(w, http.StatusConflict, map[string]string{}, s.Builder.Say(r.PathValue("chat"), in.Text))
}

func (s *Server) builderConfirm(w http.ResponseWriter, r *http.Request) {
	if !s.builderReady(w) {
		return
	}
	var in struct {
		Name, Folder, Provider string
		Zone                   string // the browser's time zone, for a schedule
		hub.GitSource
	}
	if !read(w, r, &in) {
		return
	}
	s.Builder.SetZone(r.PathValue("chat"), in.Zone)
	out, err := s.Builder.ConfirmFrom(r.PathValue("chat"), in.Name, in.Folder, in.GitSource, in.Provider)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]any{"result": out.ID, "notes": out.Notes})
}

// builderTool answers a tool call from the builder's Pi, which presents the
// builder's token instead of the page's Origin.
func (s *Server) builderTool(w http.ResponseWriter, r *http.Request) {
	if !s.builderReady(w) {
		return
	}
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if s.BuilderToken == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.BuilderToken)) != 1 {
		fail(w, http.StatusUnauthorized, errors.New("This call needs the builder's token."))
		return
	}
	chat := r.Header.Get("X-Rigroll-Chat")
	var in struct {
		builder.Proposal
		Dir string
	}
	if !read(w, r, &in) {
		return
	}
	var out string
	var err error
	switch r.PathValue("tool") {
	case "list_templates":
		out = s.Builder.Templates()
	case "inspect_project":
		out, err = s.Builder.Inspect(in.Dir)
	case "set_folder":
		out, err = s.Builder.SetFolder(chat, in.Folder)
	case "propose_factory":
		out, err = s.Builder.ProposeFactory(chat, in.Proposal)
	default:
		fail(w, http.StatusNotFound, errors.New("There is no such tool."))
		return
	}
	answer(w, http.StatusConflict, map[string]string{"result": out}, err)
}

// removeStage is the owner's Remove on a stage in Settings.
func (s *Server) removeStage(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	name := r.PathValue("stage")
	if err := f.RemoveStage(name); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	f.LeadDid("You removed the stage " + name + " from the blueprint.")
	reply(w, 200, map[string]string{})
}

func (s *Server) addStage(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct{ After, Name, Worker, Prompt string }
	if !read(w, r, &in) {
		return
	}
	answer(w, http.StatusConflict, map[string]string{}, f.AddStage(in.After, in.Name, in.Worker, in.Prompt))
}

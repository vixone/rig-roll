package web

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"rigroll/internal/builder"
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
	var in struct{ Kind, Factory string }
	if !read(w, r, &in) {
		return
	}
	c, err := s.Builder.Open(in.Kind, in.Factory)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, c)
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
	var in struct{ Text string }
	if !read(w, r, &in) {
		return
	}
	if err := s.Builder.Say(r.PathValue("chat"), in.Text); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]string{})
}

func (s *Server) builderConfirm(w http.ResponseWriter, r *http.Request) {
	if !s.builderReady(w) {
		return
	}
	var in struct{ Name, Folder string }
	if !read(w, r, &in) {
		return
	}
	out, err := s.Builder.Confirm(r.PathValue("chat"), in.Name, in.Folder)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]string{"result": out})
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
		Dir         string
		Role, Job   string
		Does, Never string
		Report      string
		Done        string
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
	case "propose_factory":
		out, err = s.Builder.ProposeFactory(chat, in.Proposal)
	case "propose_member":
		out, err = s.Builder.ProposeMember(chat, builder.MemberSpec{Name: in.Name, Role: in.Role, Job: in.Job, Does: in.Does, Never: in.Never, Report: in.Report, Done: in.Done})
	default:
		fail(w, http.StatusNotFound, errors.New("There is no such tool."))
		return
	}
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]string{"result": out})
}

func (s *Server) addStage(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	var in struct{ After, Name, Worker, Prompt string }
	if !read(w, r, &in) {
		return
	}
	if err := f.AddStage(in.After, in.Name, in.Worker, in.Prompt); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]string{})
}

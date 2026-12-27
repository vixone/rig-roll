package web

import (
	"errors"
	"net/http"
)

// The Phone window: the bot's token and the paired phone, for the whole
// rig-roll. No answer here holds the token.

func (s *Server) chatRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/chat", s.chatDo(func(*http.Request) error { return nil }))
	m.HandleFunc("PUT /api/chat/awake", s.chatAwake)
	m.HandleFunc("PUT /api/chat/token", s.chatToken)
	m.HandleFunc("DELETE /api/chat/token", s.chatDo(func(*http.Request) error { return s.Chat.RemoveToken() }))
	m.HandleFunc("POST /api/chat/code", s.chatDo(func(*http.Request) error { return s.Chat.NewCode() }))
	m.HandleFunc("DELETE /api/chat/pair", s.chatDo(func(*http.Request) error { return s.Chat.Unpair() }))
	m.HandleFunc("PUT /api/chat/cards", s.chatCards)
	m.HandleFunc("PUT /api/chat/reports", s.chatReports)
}

var errNoChat = errors.New("This rig-roll cannot talk to a phone.")

// chatDo does one thing and answers with where the phone stands after it.
func (s *Server) chatDo(do func(*http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Chat == nil {
			fail(w, http.StatusNotFound, errNoChat)
			return
		}
		err := do(r)
		answer(w, http.StatusConflict, s.Chat.Status(), err)
	}
}

func (s *Server) chatToken(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token string }
	if !read(w, r, &in) {
		return
	}
	s.chatDo(func(r *http.Request) error { return s.Chat.SetToken(r.Context(), in.Token) })(w, r)
}

// chatAwake is the Phone window's switch that keeps this computer awake.
func (s *Server) chatAwake(w http.ResponseWriter, r *http.Request) {
	var in struct{ On bool }
	if !read(w, r, &in) {
		return
	}
	s.chatDo(func(*http.Request) error { return s.Chat.SetAwake(in.On) })(w, r)
}

func (s *Server) chatCards(w http.ResponseWriter, r *http.Request) {
	var in struct{ On bool }
	if !read(w, r, &in) {
		return
	}
	s.chatDo(func(*http.Request) error { return s.Chat.SetCards(in.On) })(w, r)
}

func (s *Server) chatReports(w http.ResponseWriter, r *http.Request) {
	var in struct{ Which string }
	if !read(w, r, &in) {
		return
	}
	s.chatDo(func(*http.Request) error { return s.Chat.SetReports(in.Which) })(w, r)
}

package web

import "net/http"

// chatAwake is the Phone window's switch that keeps this computer awake.
func (s *Server) chatAwake(w http.ResponseWriter, r *http.Request) {
	var in struct{ On bool }
	if !read(w, r, &in) {
		return
	}
	s.chatDo(func(*http.Request) error { return s.Chat.SetAwake(in.On) })(w, r)
}

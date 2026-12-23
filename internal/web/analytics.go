package web

import (
	"net/http"
	"strconv"

	"rigroll/internal/usage"
)

// analytics is the team view of the Analytics page: ?period=today, 7d or
// all, or ?day=2026-12-23.
func (s *Server) analytics(w http.ResponseWriter, r *http.Request) {
	if f := s.fac(w, r); f != nil {
		reply(w, 200, f.Analytics(r.URL.Query().Get("period"), r.URL.Query().Get("day")))
	}
}

// analyticsSeat lists a seat's conversations.
func (s *Server) analyticsSeat(w http.ResponseWriter, r *http.Request) {
	if f := s.fac(w, r); f != nil {
		reply(w, 200, map[string]any{"convs": f.UsageConvs(r.PathValue("seat"))})
	}
}

// conv is the conversation a request names, or nil when it was refused.
func (s *Server) conv(w http.ResponseWriter, r *http.Request) *usage.Conv {
	f := s.fac(w, r)
	if f == nil {
		return nil
	}
	c, err := f.Conversation(r.PathValue("conv"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return nil
	}
	return c
}

// analyticsConv is one conversation: its requests and what each held, with
// no item's text.
func (s *Server) analyticsConv(w http.ResponseWriter, r *http.Request) {
	if c := s.conv(w, r); c != nil {
		reply(w, 200, c)
	}
}

// analyticsItem is one item's text.
func (s *Server) analyticsItem(w http.ResponseWriter, r *http.Request) {
	c := s.conv(w, r)
	if c == nil {
		return
	}
	n, err := strconv.Atoi(r.PathValue("item"))
	text, ok := c.Text(n)
	if err != nil || !ok {
		fail(w, http.StatusNotFound, usage.ErrNoItem)
		return
	}
	reply(w, 200, map[string]string{"text": text})
}

// analyticsFind gives the items that hold the words ?q=.
func (s *Server) analyticsFind(w http.ResponseWriter, r *http.Request) {
	if c := s.conv(w, r); c != nil {
		reply(w, 200, map[string]any{"items": c.Find(r.URL.Query().Get("q"))})
	}
}

package web

// Links with a server's teams (design §8.3): the calls this rig-roll makes
// on a server to pass work on, and those it answers when it is the server.
// They are not passed on for the page (relayed).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"rigroll/internal/hub"
)

// farBytes is the largest body either way: the files of one piece of work,
// as JSON.
const farBytes = 24 << 20

func (s *Server) farServe(w http.ResponseWriter, r *http.Request) {
	var in hub.FarRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, farBytes)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, errors.New("The request could not be read."))
		return
	}
	a, status, err := s.Hub.FarServe(r.PathValue("id"), r.PathValue("op"), in)
	if err != nil {
		fail(w, status, err)
		return
	}
	reply(w, status, a)
}

// farKick has waiting work tried: a server changed or is back.
func (s *Server) farKick() {
	if s.Hub != nil {
		s.Hub.FarKick()
	}
}

// ServerName is the name of a connected server, or "" (hub.FarCaller).
func (s *Server) ServerName(server string) string {
	if rm := s.findServer(server); rm != nil {
		return rm.conf().Name
	}
	return ""
}

// Call posts to a server that answers now (hub.FarCaller).
func (s *Server) Call(ctx context.Context, server, path string, body []byte) (int, []byte, error) {
	rm := s.findServer(server)
	if rm == nil {
		return 0, nil, errors.New("no such server")
	}
	rm.mu.Lock()
	up := rm.up
	rm.mu.Unlock()
	if up == nil {
		return 0, nil, errors.New("the server cannot be reached")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	defer context.AfterFunc(up, cancel)() // lost or disconnected meanwhile
	resp, err := rm.call(ctx, http.MethodPost, path, bytes.NewReader(body), int64(len(body)),
		http.Header{"Content-Type": {"application/json"}})
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, farBytes))
	return resp.StatusCode, b, err
}

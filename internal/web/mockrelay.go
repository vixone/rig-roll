package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/factory"
)

// A server's mocks on this computer (design §6.2). A mock gets an address of
// its own here, on another port than rig-roll's page, so it cannot act as the
// page; what arrives there goes on to the server's /api/f/{id}/mock/ with the
// server's key.

// mockHeader marks the call of a laptop's rig-roll. A browser opening an
// address sends no such header, so a mock's page never runs at the address
// of the server's rig-roll.
const mockHeader = "X-Rigroll-Mock"

var listenMock = factory.ListenMock // tests replace it

// mockFar is the server's side: one request for a team's mock.
func (s *Server) mockFar(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "sandbox")
	if r.Header.Get(mockHeader) == "" {
		fail(w, http.StatusNotFound, errors.New("Only a laptop's rig-roll reads a mock here."))
		return
	}
	if f := s.fac(w, r); f != nil {
		f.ServeMock(w, r, r.PathValue("part"), r.PathValue("path"))
	}
}

// mockAt is a server's mock as this computer shows it, in GET /api/hub.
type mockAt struct {
	Port  int    `json:"port"` // here; 0 when none could be opened
	Far   int    `json:"far"`  // the one the server's Lead names
	Error string `json:"error,omitempty"`
}

// farMock holds the two ports of one server team's mock.
type farMock struct {
	port    int
	shows   int
	servers []*http.Server
}

func (m *farMock) close() {
	for _, srv := range m.servers {
		srv.Close()
	}
}

// closeMocks closes a disconnected server's addresses here.
func (rm *remote) closeMocks() {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	for _, m := range rm.mocks {
		m.close()
	}
	rm.mocks = nil
}

// showMocks opens and closes this computer's ports as the server's teams say,
// and says whether what the page shows of them changed. A server that cannot
// be reached keeps its ports open, so an open page can say so. A new showing
// on a connection that stands opens a tab, as a local mock does.
func (s *Server) showMocks(rm *remote, teams []json.RawMessage) bool {
	want := map[string]factory.MockInfo{}
	for _, raw := range teams {
		var t struct {
			ID   string
			Mock *factory.MockInfo
		}
		if json.Unmarshal(raw, &t) == nil && t.ID != "" && t.Mock != nil {
			want[t.ID] = *t.Mock
		}
	}
	rm.mu.Lock()
	defer rm.mu.Unlock()
	if rm.ctx.Err() != nil {
		return false
	}
	for id, m := range rm.mocks {
		if _, ok := want[id]; !ok {
			m.close()
			delete(rm.mocks, id)
		}
	}
	view := map[string]mockAt{}
	for id, w := range want {
		m := rm.mocks[id]
		if m == nil {
			m = &farMock{}
			if rm.mocks == nil {
				rm.mocks = map[string]*farMock{}
			}
			rm.mocks[id] = m
		}
		at := mockAt{Far: w.Port}
		if m.port == 0 {
			if err := s.openMock(rm, id, m); err != nil {
				at.Error = "This computer cannot open the mock: " + err.Error()
			}
		}
		at.Port = m.port
		if rm.view.State == "ok" && w.Page != "" && w.Shows != m.shows && m.port != 0 && !s.Container {
			u := url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(m.port), Path: "/" + w.Page}
			go factory.OpenInBrowser(u.String())
		}
		m.shows = w.Shows
		view[id] = at
	}
	changed := !maps.Equal(rm.view.Mocks, view)
	rm.view.Mocks = view // a new map each time: serverViews shares it
	return changed
}

// retryMocks tries again for a mock that found no place here: a mock that
// stops here frees one, and its server says nothing then.
func (s *Server) retryMocks(ctx context.Context, rm *remote) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(orElse(s.RemoteRetry, 5*time.Second)):
		}
		rm.fetching.Lock() // as fetch does, so an old list of teams never wins
		rm.mu.Lock()
		waits := false
		for _, m := range rm.mocks {
			waits = waits || m.port == 0
		}
		teams := rm.view.Factories
		rm.mu.Unlock()
		if waits && s.showMocks(rm, teams) {
			s.wakeServers()
		}
		rm.fetching.Unlock()
	}
}

func (s *Server) openMock(rm *remote, team string, m *farMock) error {
	site, helper, err := listenMock(s.Container)
	if err != nil {
		return err
	}
	port := site.Addr().(*net.TCPAddr).Port
	helperPort := helper.Addr().(*net.TCPAddr).Port
	for _, p := range []struct {
		part string
		ln   net.Listener
	}{{"site", site}, {"live", helper}} {
		srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: s.passMock(rm, team, p.part, port, helperPort)}
		m.servers = append(m.servers, srv)
		go srv.Serve(p.ln)
	}
	m.port = port
	return nil
}

var portLine = regexp.MustCompile(`window\.__IMPECCABLE_PORT__ = \d+;`)

// passMock answers one of a mock's two addresses here: the mock site at port,
// or impeccable's helper at helperPort, which only the site's page may call.
func (s *Server) passMock(rm *remote, team, part string, port, helperPort int) http.Handler {
	mine := strconv.Itoa(port)
	if part == "live" {
		mine = strconv.Itoa(helperPort)
	}
	page := strconv.Itoa(port)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		get := r.Method == http.MethodGet || r.Method == http.MethodHead
		origin := r.Header.Get("Origin")
		if (r.Host != "127.0.0.1:"+mine && r.Host != "localhost:"+mine) ||
			(origin == "" && !get) ||
			(origin != "" && origin != "http://127.0.0.1:"+page && origin != "http://localhost:"+page) {
			http.Error(w, "Not here.", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		// The page's script reads the helper's answers, also these words.
		if part == "live" && origin != "" {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Vary", "Origin")
		}
		rm.mu.Lock()
		up, changed, name := rm.up, rm.changed, rm.view.Name
		rm.mu.Unlock()
		lost := "The connection to " + name + " is lost. This page works again when it is back."
		if part == "site" && get && r.URL.Path == "/__rigroll/link" {
			said := ""
			if up == nil {
				said = lost
			}
			reply(w, 200, map[string]string{"lost": said})
			return
		}
		events := get && strings.Contains(r.Header.Get("Accept"), "text/event-stream")
		if up == nil {
			switch {
			case events: // held until the server is back, then asked again
				s.waitFor(w, r, rm, changed)
			case part == "site" && get && strings.Contains(r.Header.Get("Accept"), "text/html"):
				h.Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusBadGateway)
				w.Write(factory.BeforeBodyEnd([]byte("<!doctype html><meta charset=\"utf-8\"><title>Mock</title><body style=\"font:16px/1.5 system-ui,sans-serif;padding:24px\"><p id=\"rigroll-gone\">"+html.EscapeString(lost)+"</p></body>"), linkScript(true)))
			default:
				http.Error(w, lost, http.StatusBadGateway)
			}
			return
		}
		// No path that the server would read as another one.
		if c := path.Clean(r.URL.Path); r.URL.Path != c && r.URL.Path != c+"/" {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer context.AfterFunc(up, cancel)()
		to := "/api/f/" + url.PathEscape(team) + "/mock/" + part + r.URL.EscapedPath()
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		hdr := http.Header{mockHeader: {"1"}}
		for _, k := range factory.MockAsks {
			if v := r.Header.Values(k); v != nil {
				hdr[http.CanonicalHeaderKey(k)] = v
			}
		}
		var body io.Reader
		if r.ContentLength != 0 {
			body = r.Body
		}
		resp, err := rm.call(ctx, r.Method, to, body, r.ContentLength, hdr)
		if err != nil {
			if events {
				sse(w) // the browser asks again after a stream that ends
				return
			}
			http.Error(w, lost, http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		switch {
		case events && (resp.StatusCode != http.StatusOK || kind != "text/event-stream"):
			sse(w)
			return
		case resp.StatusCode == http.StatusUnauthorized:
			http.Error(w, rm.keyRefused().words, http.StatusBadGateway)
			return
		case resp.StatusCode >= 300 && resp.StatusCode < 400:
			// Only a place beside the one asked for, as the file server sends.
			to := resp.Header.Get("Location")
			if u, err := url.Parse(to); err != nil || u.IsAbs() || u.Host != "" || strings.HasPrefix(to, "/") || strings.HasPrefix(to, "\\") {
				http.Error(w, name+" sends this on to another address; rig-roll does not follow it.", http.StatusBadGateway)
				return
			}
			h.Set("Location", to)
		}
		for _, k := range []string{"Content-Type", "Allow", "Access-Control-Allow-Methods", "Access-Control-Allow-Headers"} {
			if v := resp.Header.Get(k); v != "" {
				h.Set(k, v)
			}
		}
		// The browser is allowed what the server's helper allowed the mock.
		if resp.Header.Get("Access-Control-Allow-Origin") == "" {
			h.Del("Access-Control-Allow-Origin")
		}
		var change func([]byte) []byte
		switch {
		case part == "site" && kind == "text/html" && r.Method != http.MethodHead:
			change = func(b []byte) []byte {
				if far, err := strconv.Atoi(resp.Header.Get(factory.MockHelperHeader)); err == nil {
					name := regexp.MustCompile(`\b(localhost|127\.0\.0\.1):` + strconv.Itoa(far) + `\b`)
					b = name.ReplaceAll(b, []byte("${1}:"+strconv.Itoa(helperPort)))
				}
				return factory.BeforeBodyEnd(b, linkScript(false))
			}
		case part == "live" && r.URL.Path == "/live.js" && r.Method != http.MethodHead:
			change = func(b []byte) []byte {
				return portLine.ReplaceAll(b, []byte("window.__IMPECCABLE_PORT__ = "+strconv.Itoa(helperPort)+";"))
			}
		}
		if change != nil {
			b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
			if err != nil {
				http.Error(w, lost, http.StatusBadGateway)
				return
			}
			if resp.StatusCode == http.StatusOK || kind == "text/html" {
				b = change(b)
			}
			h.Set("Content-Length", strconv.Itoa(len(b)))
			w.WriteHeader(resp.StatusCode)
			io.Copy(w, bytes.NewReader(b))
			return
		}
		w.WriteHeader(resp.StatusCode)
		out := http.NewResponseController(w)
		buf := make([]byte, 32<<10)
		for out.Flush(); ; out.Flush() {
			n, err := resp.Body.Read(buf)
			w.Write(buf[:n])
			if err != nil {
				return
			}
		}
	})
}

// linkScript says on a server's mock page when the connection is lost or the
// mock has closed. again is for the page that only says so: it loads anew
// when the server is back. The outer id keeps impeccable's picker off it.
func linkScript(again bool) string {
	return strings.Replace(linkTemplate, "RELOAD", strconv.FormatBool(again), 1)
}

const linkTemplate = `<div id="impeccable-live-skips-rigroll-link"><div id="rigroll-link" role="alert" style="display:none;position:fixed;left:0;right:0;top:0;z-index:2147483647;padding:10px 14px;background:#fef3c7;color:#713f12;font:600 14px/1.4 system-ui,sans-serif;box-shadow:0 2px 8px rgba(0,0,0,.25);overflow-wrap:anywhere"></div></div>
<script>
(function () {
  var el = document.getElementById("rigroll-link"), lost = false, again = RELOAD, hide = 0;
  function say(t) {
    var p = t && document.getElementById("rigroll-gone"); // the page's words, now in the line
    if (p) p.remove();
    el.textContent = t; el.style.display = t ? "block" : "none";
  }
  function down(t) { lost = true; clearTimeout(hide); say(t); }
  function look() {
    fetch("/__rigroll/link", { cache: "no-store" }).then(function (r) { return r.json(); }).then(function (s) {
      if (s.lost) return down(s.lost);
      if (!lost) return;
      if (again) return location.reload();
      lost = false;
      say("Connected again. If something on this page does not answer, reload it.");
      hide = setTimeout(function () { say(""); }, 10000);
    }, function () {
      down("This mock has closed, or rig-roll on this computer has stopped. Ask the Lead to show it again.");
    }).then(function () { setTimeout(look, 3000); });
  }
  look();
})();
</script>
`

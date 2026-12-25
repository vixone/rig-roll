package factory

import (
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// A server's mock on the owner's laptop. The server's rig-roll passes the
// mock site and impeccable's helper on through its keyed API (ServeMock); the
// laptop's opens a port for each (ListenMock) and passes the browser on.

// MockInfo is the mock a team shows now, as a laptop needs it; never the
// mock's token.
type MockInfo struct {
	Port int `json:"port"` // the mock site's, on the server
	// Page is the page shown last, and Shows counts the showings, so a new
	// one is told from the last.
	Page  string `json:"page"`
	Shows int    `json:"shows"`
}

func (f *Factory) mockInfo() *MockInfo {
	d := &f.design
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.site == nil {
		return nil
	}
	_, p, _ := net.SplitHostPort(strings.TrimPrefix(d.url, "http://"))
	port, _ := strconv.Atoi(p)
	return &MockInfo{Port: port, Page: d.page, Shows: d.shows}
}

// mockShown notes that design start or open showed page.
func (f *Factory) mockShown(page string) {
	d := &f.design
	d.mu.Lock()
	d.page = page
	d.shows++
	d.mu.Unlock()
	f.changed()
}

// MockHelperHeader tells the laptop the helper's port, which the mock's
// pages name in their script address.
const MockHelperHeader = "X-Rigroll-Helper"

// MockAsks are the headers of a browser's request that go on to a mock; the
// Origin is checked and set apart.
var MockAsks = []string{"Accept", "Content-Type", "Last-Event-Id", "X-Rigroll-Token", "Access-Control-Request-Method", "Access-Control-Request-Headers"}

// ServeMock answers one request the laptop passes on: part is "site" for the
// mock site or "live" for impeccable's helper, path the path there. Nothing
// else is reached. The laptop has checked the browser's Host and Origin; here
// they are the mock's own.
func (f *Factory) ServeMock(w http.ResponseWriter, r *http.Request, part, path string) {
	d := &f.design
	d.mu.Lock()
	site, address, live := d.site, d.url, d.live
	d.mu.Unlock()
	helper := 0
	if live {
		helper = helperRuns(f.mocksDir())
	}
	if site == nil || slices.Contains(strings.Split(path, "/"), "..") || (part != "site" && (part != "live" || helper == 0)) {
		http.Error(w, "No mock is shown now.", http.StatusNotFound)
		return
	}
	out := r.Clone(r.Context())
	out.URL = &url.URL{Path: "/" + path, RawQuery: r.URL.RawQuery}
	out.RequestURI = ""
	out.Header = http.Header{"Origin": {address}}
	for _, k := range MockAsks {
		if v := r.Header.Values(k); v != nil {
			out.Header[http.CanonicalHeaderKey(k)] = v
		}
	}
	if part == "site" {
		out.Host = strings.TrimPrefix(address, "http://")
		if helper != 0 {
			w.Header().Set(MockHelperHeader, strconv.Itoa(helper))
		}
		site.Handler.ServeHTTP(w, out)
		return
	}
	to := "127.0.0.1:" + strconv.Itoa(helper)
	(&httputil.ReverseProxy{FlushInterval: -1, Rewrite: func(p *httputil.ProxyRequest) {
		p.Out.URL.Scheme, p.Out.URL.Host, p.Out.Host = "http", to, to
	}}).ServeHTTP(w, out)
}

// ListenMock opens the two ports a server's mock has on this computer: on
// 127.0.0.1, or in Docker a free place among the published mock ports.
func ListenMock(container bool) (site, helper net.Listener, err error) {
	if container {
		site, helper, _, err = mockPlace()
		if errors.As(err, new(placesTaken)) { // this reader is the owner, not a Lead
			err = errors.New("other mocks use every place it has for them. Ask a Lead to stop one; then this link works by itself.")
		}
		return site, helper, err
	}
	if site, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		return nil, nil, err
	}
	if helper, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		site.Close()
		return nil, nil, err
	}
	return site, helper, nil
}

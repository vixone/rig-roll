package web

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"rigroll/internal/sshlink"
	"rigroll/internal/store"
)

// A server's teams on this rig-roll (design §6.1, §6.2). The browser talks
// only to this rig-roll: it holds each server's key in <home>/servers.json,
// watches the server and passes the calls of its teams on. Of an answer only
// the status, the body and a content type that cannot run pass back.

type serverEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"` // the address the owner gave, scheme and host
	// Host is the address the server says it answers at, when that is not
	// the URL's: behind a tunnel on another local port.
	Host string `json:"host,omitempty"`
	Key  string `json:"key,omitempty"`
	// SSH is how rig-roll reaches the server itself, in place of URL. Pin is
	// the known_hosts line of the fingerprint the owner accepted.
	SSH *sshlink.Dest `json:"ssh,omitempty"`
	Pin string        `json:"pin,omitempty"`
	// Order is the owner's order of the server's teams on this rig-roll.
	Order []string `json:"order,omitempty"`
}

type serversFile struct {
	Servers []serverEntry `json:"servers"`
}

// ServerView is a server in GET /api/hub.
type ServerView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	State   string `json:"state"` // connecting | ok | unreachable | key | signin | fingerprint
	// SSH and HasKey fill the form that changes it; the key stays here.
	SSH    *sshlink.Dest `json:"ssh,omitempty"`
	HasKey bool          `json:"hasKey,omitempty"`
	// Since is when the server was last lost; nil while it answers.
	Since *time.Time `json:"since,omitempty"`
	Error string     `json:"error,omitempty"`
	// Note says which side to update when the two versions differ.
	Note string `json:"note,omitempty"`
	// The server's own teams, waiting cards, links and templates, as it sent
	// them; the last ones heard while it cannot be reached.
	Factories []json.RawMessage `json:"factories"`
	Waiting   []json.RawMessage `json:"waiting"`
	Links     []json.RawMessage `json:"links"`
	Templates []json.RawMessage `json:"templates"`
	// Mocks are the mocks of its teams as this computer shows them
	// (mockrelay.go).
	Mocks map[string]mockAt `json:"mocks,omitempty"`
}

// remote is one connected server.
type remote struct {
	ctx  context.Context // ends when the server is disconnected
	stop context.CancelFunc

	fetching sync.Mutex    // one /api/hub at a time, so an old one never wins
	gone     chan struct{} // closed when its follower has ended
	kick     chan struct{} // try again now

	mu      sync.Mutex
	entry   serverEntry
	view    ServerView
	up      context.Context // alive while the server answers; nil otherwise
	drop    context.CancelFunc
	changed chan struct{}   // closed when State changes
	tun     *sshlink.Tunnel // the open ssh of an SSH server
	mocks   map[string]*farMock
}

type remotes struct {
	mu     sync.Mutex
	list   []*remote
	broken error // the file could not be read: it is not written over
	subs   map[chan struct{}]bool
	ctx    context.Context // ends at Close
	end    context.CancelFunc
	closed bool
	wg     sync.WaitGroup // the followers and the tests
}

// farClient never follows a redirect, so the key goes to no other address.
// Plain http is only ever to this computer, which no proxy gets.
var farClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

var onlyAt = regexp.MustCompile(`^This server only answers at (\S+)\.$`)

func (s *Server) serversPath() string { return filepath.Join(s.KeyDir, "servers.json") }

func newRemote(parent context.Context, e serverEntry) *remote {
	now := time.Now()
	rm := &remote{entry: e, changed: make(chan struct{}), kick: make(chan struct{}, 1),
		view: ServerView{ID: e.ID, Name: e.Name, Address: e.URL, State: "connecting", Since: &now, SSH: e.SSH, HasKey: e.Key != "",
			Factories: []json.RawMessage{}, Waiting: []json.RawMessage{}, Links: []json.RawMessage{}, Templates: []json.RawMessage{}}}
	if e.SSH != nil {
		rm.view.Address = "SSH " + e.SSH.String()
	}
	rm.ctx, rm.stop = context.WithCancel(parent)
	context.AfterFunc(rm.ctx, rm.closeMocks)
	return rm
}

func (rm *remote) tunnel() *sshlink.Tunnel {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	return rm.tun
}

func (rm *remote) setTunnel(t *sshlink.Tunnel) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.tun = t
}

// hangUp ends a remote that no follower has.
func (rm *remote) hangUp() {
	rm.stop()
	if t := rm.tunnel(); t != nil {
		t.Close()
	}
}

func (rm *remote) rename(name string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.entry.Name, rm.view.Name = name, name
}

// where is the server's address in words.
func (rm *remote) where() string {
	e := rm.conf()
	if e.SSH != nil {
		return fmt.Sprintf("Port %d of %s", e.SSH.ServerPort, e.SSH.Host)
	}
	return e.URL
}

// loadServers reads the servers kept and starts to watch each.
func (s *Server) loadServers() {
	var f serversFile
	s.remotes.mu.Lock()
	defer s.remotes.mu.Unlock()
	s.remotes.ctx, s.remotes.end = context.WithCancel(context.Background())
	if s.KeyDir == "" {
		return
	}
	if _, err := store.ReadJSON(s.serversPath(), &f); err != nil {
		s.remotes.broken = err
		return
	}
	for _, e := range f.Servers {
		rm := newRemote(s.remotes.ctx, e)
		s.remotes.list = append(s.remotes.list, rm)
		s.followServer(rm)
	}
}

// saveServers writes the file, readable by the owner only (store writes
// every file that way). Call with remotes.mu held.
func (s *Server) saveServers(list []*remote) error {
	var f serversFile
	for _, rm := range list {
		f.Servers = append(f.Servers, rm.conf())
	}
	return store.WriteJSON(s.serversPath(), f)
}

func (s *Server) findServer(id string) *remote {
	s.remotes.mu.Lock()
	defer s.remotes.mu.Unlock()
	for _, rm := range s.remotes.list {
		if rm.entry.ID == id {
			return rm
		}
	}
	return nil
}

func (s *Server) serverViews() []ServerView {
	s.remotes.mu.Lock()
	defer s.remotes.mu.Unlock()
	var out []ServerView
	for _, rm := range s.remotes.list {
		rm.mu.Lock()
		v := rm.view
		v.Factories = ordered(v.Factories, rm.entry.Order)
		out = append(out, v)
		rm.mu.Unlock()
	}
	return out
}

// watchServers signals when anything a server shows changes.
func (s *Server) watchServers() (chan struct{}, func()) {
	c := make(chan struct{}, 1)
	s.remotes.mu.Lock()
	defer s.remotes.mu.Unlock()
	if s.remotes.subs == nil {
		s.remotes.subs = map[chan struct{}]bool{}
	}
	s.remotes.subs[c] = true
	return c, func() { s.remotes.mu.Lock(); delete(s.remotes.subs, c); s.remotes.mu.Unlock() }
}

func (s *Server) wakeServers() {
	s.remotes.mu.Lock()
	defer s.remotes.mu.Unlock()
	for c := range s.remotes.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (rm *remote) conf() serverEntry {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	return rm.entry
}

// setUp marks the server as answering.
func (rm *remote) setUp() {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	if rm.view.State == "ok" {
		return
	}
	rm.up, rm.drop = context.WithCancel(rm.ctx)
	rm.view.State, rm.view.Since, rm.view.Error = "ok", nil, ""
	close(rm.changed)
	rm.changed = make(chan struct{})
}

// setDown marks it as lost and ends the calls passed on to it. It says
// whether anything changed.
func (rm *remote) setDown(state, why string) bool {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	if rm.view.State == state && rm.view.Error == why {
		return false
	}
	if rm.view.State == "ok" {
		now := time.Now()
		rm.view.Since = &now
		rm.drop()
		rm.up = nil
	}
	rm.view.State, rm.view.Error = state, why
	close(rm.changed)
	rm.changed = make(chan struct{})
	return true
}

// call makes one call on the server with its key, and its own address as
// Host and Origin, so that its checks see its own page.
func (rm *remote) call(ctx context.Context, method, path string, body io.Reader, length int64, hdr http.Header) (*http.Response, error) {
	e := rm.conf()
	base := e.URL
	if t := rm.tunnel(); e.SSH != nil && t != nil {
		base = "http://" + t.Local
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = length
	for k, v := range hdr {
		req.Header[k] = v
	}
	if e.Host != "" {
		req.Host = e.Host
	}
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Origin", "http://"+req.Host)
	}
	if e.Key != "" {
		req.Header.Set(keyHeader, e.Key)
	}
	return farClient.Do(req)
}

// get is call for the watcher's reads. Behind a tunnel on another port the
// server says which address it answers at; that is used from then on.
func (rm *remote) get(ctx context.Context, path string) (*http.Response, error) {
	resp, err := rm.call(ctx, http.MethodGet, path, nil, 0, nil)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		return resp, err
	}
	var said struct{ Error string }
	json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&said)
	m := onlyAt.FindStringSubmatch(said.Error)
	if m == nil || m[1] == rm.conf().Host {
		return resp, nil
	}
	resp.Body.Close()
	rm.mu.Lock()
	rm.entry.Host = m[1]
	rm.mu.Unlock()
	return rm.call(ctx, http.MethodGet, path, nil, 0, nil)
}

// farError is why a server cannot be shown, in words for the owner.
type farError struct{ state, words string }

func (e *farError) Error() string { return e.words }

func (rm *remote) lost(err error) *farError {
	e := rm.conf()
	if d := e.SSH; d != nil {
		if t := rm.tunnel(); t != nil {
			return &farError{"unreachable", t.Why(*d).Words}
		}
		return &farError{"unreachable", "The SSH connection to " + d.Host + " is not open."}
	}
	var cert *tls.CertificateVerificationError
	if errors.As(err, &cert) {
		return &farError{"unreachable", "This computer does not trust the certificate of " + e.URL + "."}
	}
	words := "Nothing answers at " + e.URL + "."
	if strings.HasPrefix(e.URL, "http://") {
		words += " Is the SSH tunnel open?"
	}
	return &farError{"unreachable", words}
}

func (rm *remote) keyRefused() *farError {
	e := rm.conf()
	if e.Key == "" {
		return &farError{"key", e.Name + " asks for its key. Press Change and give the key."}
	}
	return &farError{"key", e.Name + " does not accept the key. It may have been replaced there: press Change and give the new key."}
}

// refused is what an answer that is not the one a rig-roll gives means.
func (rm *remote) refused(resp *http.Response) *farError {
	if resp.StatusCode == http.StatusUnauthorized {
		return rm.keyRefused()
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return &farError{"unreachable", rm.where() + " sends on to another address. Connect that one instead."}
	}
	return &farError{"unreachable", rm.where() + " does not answer like a rig-roll (" + resp.Status + ")."}
}

// fetch reads the server's teams, waiting cards, links and templates.
func (s *Server) fetch(ctx context.Context, rm *remote) error {
	rm.fetching.Lock()
	defer rm.fetching.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := rm.get(ctx, "/api/hub")
	if err != nil {
		return rm.lost(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return rm.refused(resp)
	}
	var h struct{ Factories, Waiting, Links, Templates []json.RawMessage }
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return rm.lost(err) // cut on the way
	}
	if json.Unmarshal(body, &h) != nil || h.Factories == nil {
		return &farError{"unreachable", rm.where() + " does not answer like a rig-roll."}
	}
	rm.mu.Lock()
	same := equalRaw(rm.view.Factories, h.Factories) && equalRaw(rm.view.Waiting, h.Waiting) && equalRaw(rm.view.Links, h.Links) && equalRaw(rm.view.Templates, h.Templates)
	rm.view.Factories, rm.view.Waiting, rm.view.Links, rm.view.Templates = h.Factories, nonNil(h.Waiting), nonNil(h.Links), nonNil(h.Templates)
	rm.entry.Order = keptOrder(rm.entry.Order, h.Factories)
	rm.mu.Unlock()
	if s.showMocks(rm, h.Factories) || !same {
		s.wakeServers()
	}
	return nil
}

func nonNil(a []json.RawMessage) []json.RawMessage {
	if a == nil {
		return []json.RawMessage{}
	}
	return a
}

func equalRaw(a, b []json.RawMessage) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !bytes.Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}

// versionNote says which side to update, or nothing when both run the same
// build or that cannot be told.
func (s *Server) versionNote(ctx context.Context, rm *remote) string {
	if s.Update == nil {
		return ""
	}
	here := s.Update.Status().Running
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := rm.get(ctx, "/api/app")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	name := rm.conf().Name
	older := name + " runs an older rig-roll than this computer. If something here does not work, update rig-roll on " + name + "."
	if resp.StatusCode == http.StatusNotFound {
		return older
	}
	var there AppStatus
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&there) != nil {
		return ""
	}
	if here.Revision == "" || there.Running.Revision == "" || here.Revision == there.Running.Revision {
		return ""
	}
	a, e1 := time.Parse(time.RFC3339, here.Time)
	b, e2 := time.Parse(time.RFC3339, there.Running.Time)
	switch {
	case e1 == nil && e2 == nil && b.Before(a):
		return older
	case e1 == nil && e2 == nil && a.Before(b):
		return "This computer runs an older rig-roll than " + name + ". If something here does not work, update rig-roll on this computer."
	}
	return "This computer and " + name + " run different versions of rig-roll. If something here does not work, update the older one."
}

// hold follows the server's event stream until it ends or goes quiet, and
// reads its teams again at each change.
func (s *Server) hold(rm *remote) error {
	ctx, cancel := context.WithCancel(rm.ctx)
	defer cancel()
	// The server says something every 20 seconds.
	silence := orElse(s.RemoteSilence, 45*time.Second)
	quiet := time.AfterFunc(silence, cancel)
	defer quiet.Stop()
	resp, err := rm.get(ctx, "/api/events")
	if err != nil {
		return rm.lost(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return rm.refused(resp)
	}
	if err := s.fetch(ctx, rm); err != nil {
		return err
	}
	note := s.versionNote(ctx, rm)
	rm.mu.Lock()
	rm.view.Note = note
	rm.mu.Unlock()
	rm.setUp()
	s.wakeServers()
	s.Hub.FarKick()
	go s.retryMocks(ctx, rm)
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		quiet.Reset(silence)
		if strings.HasPrefix(sc.Text(), "data:") {
			if err := s.fetch(ctx, rm); err != nil {
				return err
			}
			s.Hub.FarKick()
		}
	}
	return rm.lost(sc.Err())
}

func orElse(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// follower keeps one server's state up to date until it is forgotten.
func (s *Server) follower(rm *remote) {
	defer func() { // a tunnel its test left open, never used
		if t := rm.tunnel(); t != nil {
			t.Close()
		}
	}()
	for {
		err := s.reach(rm)
		if rm.ctx.Err() != nil {
			return
		}
		var far *farError
		if !errors.As(err, &far) {
			far = rm.lost(err)
		}
		if rm.setDown(far.state, far.words) {
			s.wakeServers()
		}
		wait := orElse(s.RemoteRetry, 5*time.Second)
		if far.state != "unreachable" {
			wait *= 12 // a wrong key or fingerprint does not come right by itself
		}
		select {
		case <-time.After(wait):
		case <-rm.kick:
		case <-rm.ctx.Done():
			return
		}
	}
}

func loopbackName(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// serverAddress checks the address the owner gave: https, or http to this
// computer, which an SSH tunnel gives.
func serverAddress(text string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(text))
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("Give the address as https://name, or as http://127.0.0.1:port for an SSH tunnel.")
	}
	if u.Scheme == "http" && !loopbackName(u.Hostname()) {
		return nil, errors.New("rig-roll does not use plain http to another computer: the key would be readable on the way. Use https, or an SSH tunnel and http://127.0.0.1:port.")
	}
	if u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("Give only the address, without a path, a name or a password.")
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}

// itself says whether u is this rig-roll's own address.
func (s *Server) itself(u *url.URL) bool {
	for _, own := range []string{s.Host, s.AllowHost} {
		host, port, _ := net.SplitHostPort(own)
		if own != "" && (u.Host == own || (port != "" && u.Port() == port && loopbackName(u.Hostname()) && loopbackName(host))) {
			return true
		}
	}
	return false
}

// removeServer forgets a server here; nothing on the server changes.
func (s *Server) removeServer(w http.ResponseWriter, r *http.Request) {
	if s.Hub != nil && s.findServer(r.PathValue("server")) != nil {
		s.Hub.LeaveServer(r.PathValue("server")) // while it can still be called
	}
	s.remotes.mu.Lock()
	var gone *remote
	var rest []*remote
	for _, rm := range s.remotes.list {
		if rm.entry.ID == r.PathValue("server") {
			gone = rm
		} else {
			rest = append(rest, rm)
		}
	}
	var err error
	if gone != nil {
		if err = s.saveServers(rest); err == nil {
			s.remotes.list = rest
			gone.stop()
		}
	}
	s.remotes.mu.Unlock()
	if gone != nil && err == nil {
		if gone.gone != nil {
			<-gone.gone // its ssh has ended when the page hears of it
		}
		err = s.Hub.DropServer(gone.entry.ID, gone.entry.Name)
	}
	switch {
	case gone == nil:
		fail(w, http.StatusNotFound, errors.New("No such server is connected."))
	case err != nil:
		fail(w, http.StatusInternalServerError, err)
	default:
		s.wakeServers()
		reply(w, 200, map[string]string{})
	}
}

// relayed says whether a call of path, under /api/, is one that is passed on
// to a server: a team's own, the models and packages of the computer it runs
// on, and the calls of the New factory window (design 6.1).
func relayed(method, path string) bool {
	parts := strings.Split(path, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return false
		}
	}
	switch parts[0] {
	case "f": // a mock goes through its own ports (mockrelay.go); a crew is made here only
		return len(parts) >= 2 && (len(parts) == 2 || parts[2] != "mock" && parts[2] != "crew")
	case "models":
		return len(parts) == 1
	case "offered":
		return len(parts) >= 2
	case "setup":
		return method == http.MethodGet && len(parts) == 1
	case "folders":
		return method == http.MethodPost && len(parts) == 1
	case "factories":
		return method == http.MethodPost && (len(parts) == 1 || len(parts) == 2 && parts[1] == "preview")
	case "builder":
		// The chat, never the builder's own tools.
		switch {
		case len(parts) < 2 || parts[1] != "chats":
		case len(parts) == 2:
			return method == http.MethodPost
		case len(parts) == 3:
			return method == http.MethodGet
		case len(parts) == 4:
			return method == http.MethodPost && (parts[3] == "say" || parts[3] == "confirm")
		}
	}
	return false
}

// unsent says whether a failed call never left this computer, so that
// nothing happened on the server.
func unsent(err error) bool {
	var op *net.OpError
	var cert *tls.CertificateVerificationError
	return errors.As(err, &cert) || errors.As(err, &op) && op.Op == "dial"
}

// passed are the content types of a server's answer that go on to the page:
// none of them can run as script.
var passed = map[string]bool{"application/json": true, "text/event-stream": true, "image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// away answers a call for a server that cannot be reached.
func away(w http.ResponseWriter, code int, words string) {
	reply(w, code, map[string]any{"error": words, "unreachable": true})
}

// relay passes one call of a server's team on, under /api/s/{server}/.
func (s *Server) relay(w http.ResponseWriter, r *http.Request) {
	rm := s.findServer(r.PathValue("server"))
	path := r.PathValue("path")
	if rm == nil || !relayed(r.Method, path) {
		fail(w, http.StatusNotFound, errors.New("rig-roll has no such server, or does not pass this call on."))
		return
	}
	rm.mu.Lock()
	up, changed, view := rm.up, rm.changed, rm.view
	rm.mu.Unlock()
	parts := strings.Split(path, "/")
	events := r.Method == http.MethodGet && len(parts) == 3 && parts[0] == "f" && parts[2] == "events"
	if up == nil {
		if events {
			s.waitFor(w, r, rm, changed)
			return
		}
		away(w, http.StatusBadGateway, view.Name+" cannot be reached. "+view.Error)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(up, cancel)()
	// The path goes on as the browser wrote it, without /api/s/{server}.
	to := "/api/" + strings.SplitN(r.URL.EscapedPath(), "/", 5)[4]
	if r.URL.RawQuery != "" {
		to += "?" + r.URL.RawQuery
	}
	hdr := http.Header{}
	for _, k := range []string{"Content-Type", "Last-Event-Id"} {
		if v := r.Header.Values(k); v != nil {
			hdr[k] = v
		}
	}
	var body io.Reader
	if r.ContentLength != 0 {
		body = r.Body
	}
	resp, err := rm.call(ctx, r.Method, to, body, r.ContentLength, hdr)
	// A call that makes a team may have done so though its answer is lost.
	making := r.Method == http.MethodPost && (path == "factories" || parts[0] == "builder" && parts[len(parts)-1] == "confirm")
	lost := func(words string) {
		if making {
			words = view.Name + " did not answer. The team may still be made there: before you try again, look for it under Remote server · " + view.Name + "."
		}
		away(w, http.StatusBadGateway, words)
	}
	var kind string
	if err == nil {
		defer resp.Body.Close()
		kind, _, _ = mime.ParseMediaType(resp.Header.Get("Content-Type"))
	}
	// A browser never asks for an event stream again after an error answer;
	// after a stream that ends, it does.
	if events && (err != nil || resp.StatusCode != http.StatusOK || kind != "text/event-stream") {
		sse(w)
		return
	}
	if err != nil {
		words := view.Name + " cannot be reached. " + rm.lost(err).words
		if unsent(err) {
			away(w, http.StatusBadGateway, words)
		} else {
			lost(words)
		}
		return
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		away(w, http.StatusBadGateway, rm.keyRefused().words)
		return
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		away(w, http.StatusBadGateway, view.Name+" sends this call on to another address; rig-roll does not follow it.")
		return
	case (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed) && kind != "application/json":
		fail(w, http.StatusNotFound, errors.New(view.Name+" runs an older rig-roll that cannot do this. Update rig-roll on "+view.Name+"."))
		return
	case making && (resp.StatusCode >= 500 || resp.StatusCode < 300 && !passed[kind]):
		lost("")
		return
	case !passed[kind]:
		away(w, http.StatusBadGateway, view.Name+" answered with something rig-roll does not pass on ("+resp.Status+").")
		return
	}
	stream := kind == "text/event-stream"
	var whole []byte
	if !stream {
		if whole, err = io.ReadAll(io.LimitReader(resp.Body, 64<<20)); err != nil {
			lost(view.Name + " stopped answering.")
			return
		}
		// What a change did shows at once, not at the server's next word.
		// Asking about a folder or a team's models changes nothing.
		if r.Method != http.MethodGet && path != "folders" && path != "factories/preview" && resp.StatusCode < 300 {
			s.fetch(ctx, rm)
		}
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.WriteHeader(resp.StatusCode)
	if !stream {
		w.Write(whole)
		return
	}
	out := http.NewResponseController(w)
	out.Flush()
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			w.Write(buf[:n])
			out.Flush()
		}
		if err != nil {
			return
		}
	}
}

// waitFor holds a team's event stream open, empty, while its server cannot
// be reached, and ends it when the server is back: the browser then asks
// again and reads the team anew.
func (s *Server) waitFor(w http.ResponseWriter, r *http.Request, rm *remote, changed chan struct{}) {
	fl, ok := sse(w)
	if !ok {
		return
	}
	for {
		fl.Flush()
		select {
		case <-changed:
			rm.mu.Lock()
			up := rm.up
			changed = rm.changed
			rm.mu.Unlock()
			if up != nil {
				return
			}
		case <-time.After(20 * time.Second):
			io.WriteString(w, ": still here\n\n")
		case <-rm.ctx.Done():
			return
		case <-r.Context().Done():
			return
		}
	}
}

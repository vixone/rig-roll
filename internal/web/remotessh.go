package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"rigroll/internal/hub"
	"rigroll/internal/sshlink"
)

// Testing, adding and changing a server, and the ssh that reaches a server
// saved with its SSH details (design §6.1).

const noSSHInDocker = "rig-roll runs in Docker here, where your SSH config and keys are not, so it cannot open an SSH connection. Connect the server by its https address."

// serverInput is what the page sends to test, add or change a server.
type serverInput struct {
	ID, Name, URL, Key string
	SSH                *sshlink.Dest
	Accept             string // the fingerprint the owner said yes to
}

// sameTarget says whether two entries lead to the same computer and ports, so
// that the key kept for one holds for the other.
func sameTarget(a, b serverEntry) bool {
	if a.SSH == nil || b.SSH == nil {
		return a.SSH == nil && b.SSH == nil && a.URL == b.URL
	}
	return a.SSH.Host == b.SSH.Host && a.SSH.Port == b.SSH.Port && a.SSH.ServerPort == b.SSH.ServerPort
}

// serverEntryOf checks what was sent. old is the entry that is changed, or
// nil: what is left empty is taken from it.
func (s *Server) serverEntryOf(in serverInput, old *serverEntry) (serverEntry, error) {
	e := serverEntry{Name: strings.TrimSpace(in.Name), Key: strings.TrimSpace(in.Key)}
	switch {
	case in.SSH != nil:
		d, err := in.SSH.Clean()
		if err != nil {
			return e, err
		}
		e.SSH = &d
	case in.URL == "" && old != nil:
		e.URL, e.SSH = old.URL, old.SSH
	default:
		u, err := serverAddress(in.URL)
		if err == nil && s.itself(u) {
			err = errors.New("That is this rig-roll itself.")
		}
		if err != nil {
			return e, err
		}
		e.URL = u.String()
	}
	if old != nil {
		e.ID = old.ID
		if e.Name == "" {
			e.Name = old.Name
		}
		// The fingerprint is the SSH server's: another rig-roll port keeps it.
		if o, n := old.SSH, e.SSH; o != nil && n != nil && o.Host == n.Host && o.Port == n.Port {
			e.Pin = old.Pin
		}
		if sameTarget(*old, e) {
			e.Host = old.Host
			if e.Key == "" {
				e.Key = old.Key
			}
		}
	}
	return e, nil
}

// connected refuses a server whose name or address another one has. Call
// with remotes.mu held.
func (s *Server) connected(e serverEntry) error {
	for _, rm := range s.remotes.list {
		o := rm.entry
		if o.ID == e.ID {
			continue // the one that is changed
		}
		if hub.Slug(o.Name) == hub.Slug(e.Name) {
			return errors.New("You already have a server named " + o.Name + ".")
		}
		if sameTarget(o, e) && (e.SSH == nil || o.SSH.User == e.SSH.User) {
			return errors.New("That address is already connected, as " + o.Name + ".")
		}
	}
	return nil
}

// freeID is the id of a new server: of its name, and never one in use, which
// a renamed server keeps. Call with remotes.mu held.
func (s *Server) freeID(name string) string {
	id := hub.Slug(name)
	for n := 2; ; n++ {
		free := true
		for _, rm := range s.remotes.list {
			free = free && rm.entry.ID != id
		}
		if free {
			return id
		}
		id = fmt.Sprintf("%s-%d", hub.Slug(name), n)
	}
}

// probe reaches a server once, as its follower will, and keeps nothing. An
// SSH server whose fingerprint nobody knows answers with that alone until it
// is accepted. The remote it returns holds an open ssh: follow it or hang up.
func (s *Server) probe(ctx context.Context, e serverEntry, accept string) (*remote, string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.remotes.ctx, cancel)()
	rm := newRemote(s.remotes.ctx, e)
	fail := func(err error) (*remote, string, error) {
		rm.hangUp()
		return nil, "", err
	}
	if d := e.SSH; d != nil {
		if s.Container {
			return fail(errors.New(noSSHInDocker))
		}
		t, err := s.SSH.Open(ctx, *d, e.Pin)
		var se *sshlink.Error
		if errors.As(err, &se) && se.Part == sshlink.Unknown && e.Pin == "" {
			fp, known, err := s.SSH.Fingerprint(ctx, *d)
			switch {
			case err != nil:
				return fail(err)
			case accept == "":
				rm.hangUp()
				return nil, fp, nil
			case accept != fp:
				return fail(errors.New("The fingerprint of " + d.Host + " is " + fp + " now, not the one you accepted, so rig-roll does not connect."))
			}
			rm.entry.Pin = known
			t, err = s.SSH.Open(ctx, *d, known)
			if err != nil {
				return fail(err)
			}
		} else if err != nil {
			return fail(err)
		}
		rm.tun = t
	}
	if err := s.fetch(ctx, rm); err != nil {
		return fail(err)
	}
	rm.view.Note = s.versionNote(ctx, rm)
	return rm, "", nil
}

// working counts a request that may start ssh, so that Close waits for it.
func (s *Server) working() (done func(), ok bool) {
	s.remotes.mu.Lock()
	defer s.remotes.mu.Unlock()
	if s.remotes.closed {
		return nil, false
	}
	s.remotes.wg.Add(1)
	return s.remotes.wg.Done, true
}

// followServer starts the follower of a server. Call with remotes.mu held.
func (s *Server) followServer(rm *remote) {
	rm.gone = make(chan struct{})
	s.remotes.wg.Add(1)
	go func() {
		defer s.remotes.wg.Done()
		defer close(rm.gone)
		s.follower(rm)
	}()
}

// Close stops watching the servers and ends every ssh, and waits for them.
func (s *Server) Close() {
	s.abandonWait()
	s.remotes.mu.Lock()
	s.remotes.closed = true
	if s.remotes.end != nil {
		s.remotes.end()
	}
	s.remotes.mu.Unlock()
	s.remotes.wg.Wait()
}

// reach follows a server once. An SSH server gets an ssh of its own for it,
// which ends with it, so that after sleep, a new network or a restart of the
// server nothing old is left in the way.
func (s *Server) reach(rm *remote) error {
	e := rm.conf()
	if e.SSH == nil {
		return s.hold(rm)
	}
	t := rm.tunnel() // the one its test left open
	if t == nil {
		if s.Container {
			return &farError{"unreachable", noSSHInDocker}
		}
		var err error
		if t, err = s.SSH.Open(rm.ctx, *e.SSH, e.Pin); err != nil {
			return sshFar(err)
		}
		rm.setTunnel(t)
	}
	defer t.Close()
	defer rm.setTunnel(nil) // first: no call goes to a port that is let go
	return s.hold(rm)
}

// sshFar is a connection that failed, for the page.
func sshFar(err error) *farError {
	var se *sshlink.Error
	if errors.As(err, &se) {
		switch se.Part {
		case sshlink.SignIn:
			return &farError{"signin", se.Words}
		case sshlink.Unknown:
			return &farError{"fingerprint", se.Words + " Press Change and then Save to check it."}
		case sshlink.Changed:
			return &farError{"fingerprint", se.Words}
		}
	}
	return &farError{"unreachable", err.Error()}
}

// sshHosts is what the SSH form offers to pick from.
func (s *Server) sshHosts(w http.ResponseWriter, _ *http.Request) {
	out := struct {
		Hosts       []string `json:"hosts"`
		Unavailable string   `json:"unavailable,omitempty"`
	}{Hosts: []string{}}
	if s.Container {
		out.Unavailable = noSSHInDocker
	} else {
		out.Hosts = append(out.Hosts, s.SSH.Hosts()...)
	}
	reply(w, 200, out)
}

// readServer reads the request of a test, an add or a change, and counts it.
func (s *Server) readServer(w http.ResponseWriter, r *http.Request) (in serverInput, done func(), ok bool) {
	if !read(w, r, &in) {
		return in, nil, false
	}
	if done, ok = s.working(); !ok {
		fail(w, http.StatusServiceUnavailable, errors.New("rig-roll is stopping."))
	}
	return in, done, ok
}

// testServer says whether a server can be reached and saves nothing. With an
// id alone it is a saved one.
func (s *Server) testServer(w http.ResponseWriter, r *http.Request) {
	in, done, ok := s.readServer(w, r)
	if !ok {
		return
	}
	defer done()
	saved := s.findServer(in.ID)
	var e serverEntry
	var err error
	switch {
	case in.ID != "" && saved == nil:
		fail(w, http.StatusNotFound, errors.New("No such server is connected."))
		return
	case saved == nil:
		e, err = s.serverEntryOf(in, nil)
	case in.SSH == nil && in.URL == "":
		e = saved.conf()
	default:
		old := saved.conf()
		e, err = s.serverEntryOf(in, &old)
	}
	var rm *remote
	var fp string
	if err == nil {
		rm, fp, err = s.probe(r.Context(), e, in.Accept)
	}
	switch {
	case err != nil:
		fail(w, http.StatusBadRequest, err)
	case rm == nil:
		reply(w, 200, map[string]string{"fingerprint": fp})
	default:
		rm.hangUp()
		if saved != nil {
			select { // it works now: do not wait for the next try
			case saved.kick <- struct{}{}:
			default:
			}
		}
		reply(w, 200, map[string]bool{"ok": true})
	}
}

func (s *Server) addServer(w http.ResponseWriter, r *http.Request) {
	in, done, ok := s.readServer(w, r)
	if !ok {
		return
	}
	defer done()
	if strings.TrimSpace(in.Name) == "" {
		fail(w, http.StatusBadRequest, errors.New("Give the server a name."))
		return
	}
	e, err := s.serverEntryOf(in, nil)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.remotes.mu.Lock()
	err = errors.Join(s.remotes.broken, s.connected(e))
	e.ID = s.freeID(e.Name)
	s.remotes.mu.Unlock()
	if s.KeyDir == "" {
		err = errors.New("This rig-roll has no home folder to keep a server in.")
	}
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	rm, fp, err := s.probe(r.Context(), e, in.Accept)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if rm == nil {
		reply(w, 200, map[string]string{"fingerprint": fp})
		return
	}
	// Nothing of an earlier server of this name goes to this one.
	if err := s.Hub.DropServer(e.ID, e.Name); err != nil {
		rm.hangUp()
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.remotes.mu.Lock()
	err = s.connected(rm.entry) // another window may have been faster
	if err == nil {
		rm.entry.ID = s.freeID(e.Name)
		rm.view.ID = rm.entry.ID
		list := append(s.remotes.list, rm)
		if err = s.saveServers(list); err == nil {
			s.remotes.list = list
			rm.setUp()
			s.followServer(rm)
		}
	}
	s.remotes.mu.Unlock()
	if err != nil {
		rm.hangUp()
		fail(w, http.StatusConflict, err)
		return
	}
	s.wakeServers()
	reply(w, 200, map[string]string{"id": rm.entry.ID})
}

// changeServer changes a saved server. Its id and its place in the list
// stay, and so do the addresses of its teams' pages. A change of the
// connection is saved only when it works.
func (s *Server) changeServer(w http.ResponseWriter, r *http.Request) {
	in, done, ok := s.readServer(w, r)
	if !ok {
		return
	}
	defer done()
	was := s.findServer(r.PathValue("server"))
	if was == nil {
		fail(w, http.StatusNotFound, errors.New("No such server is connected."))
		return
	}
	old := was.conf()
	e, err := s.serverEntryOf(in, &old)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.remotes.mu.Lock()
	err = s.connected(e)
	s.remotes.mu.Unlock()
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	was.mu.Lock()
	state := was.view.State
	was.mu.Unlock()
	// A rename alone needs no test, also of a server that is away.
	again := !sameTarget(old, e) || e.Key != old.Key || in.Accept != "" || state == "fingerprint" ||
		(e.SSH != nil && (e.SSH.User != old.SSH.User || e.SSH.KeyFile != old.SSH.KeyFile))
	var rm *remote
	if again {
		var fp string
		if rm, fp, err = s.probe(r.Context(), e, in.Accept); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		if rm == nil {
			reply(w, 200, map[string]string{"fingerprint": fp})
			return
		}
	}
	s.remotes.mu.Lock()
	i := 0
	for i < len(s.remotes.list) && s.remotes.list[i] != was {
		i++
	}
	switch {
	case i == len(s.remotes.list):
		err = errors.New("The server was changed or forgotten in another window.")
	case rm != nil:
		rm.entry.Order = was.conf().Order
		list := append([]*remote{}, s.remotes.list...)
		list[i] = rm
		if err = s.saveServers(list); err == nil {
			s.remotes.list = list
			was.stop()
			rm.setUp()
			s.followServer(rm)
		}
	default:
		was.rename(e.Name)
		if err = s.saveServers(s.remotes.list); err != nil {
			was.rename(old.Name)
		}
	}
	s.remotes.mu.Unlock()
	if err != nil {
		if rm != nil {
			rm.hangUp()
		}
		fail(w, http.StatusConflict, err)
		return
	}
	if rm != nil {
		<-was.gone
	}
	s.wakeServers()
	reply(w, 200, map[string]string{"id": e.ID})
}

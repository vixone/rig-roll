package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/store"
)

// The key that guards a rig-roll others can reach (design §6.1). Only its
// SHA-256 is kept, in <home>/key.json; the file is read at every check, so a
// new key works, and the old one stops, without a restart.

const keyHeader = "X-Rigroll-Key"

// keyPoll is how often an open request looks whether its key was replaced.
const keyPoll = 500 * time.Millisecond

type keyFile struct {
	SHA256 string `json:"sha256"`
}

func keyPath(dir string) string { return filepath.Join(dir, "key.json") }

// NewKey makes a key, keeps its hash in dir and returns it; replaced says
// there was one before.
func NewKey(dir string) (key string, replaced bool, err error) {
	b := make([]byte, 32)
	rand.Read(b)
	key = "rigroll_" + hex.EncodeToString(b)
	replaced = HasKey(dir)
	sum := sha256.Sum256([]byte(key))
	if err := store.WriteJSON(keyPath(dir), keyFile{hex.EncodeToString(sum[:])}); err != nil {
		return "", false, err
	}
	return key, replaced, nil
}

// HasKey says whether dir holds a key.
func HasKey(dir string) bool { return keyHash(dir) != nil }

// keyHash is the kept hash; nil when there is none or the file is damaged,
// which lets nobody in.
func keyHash(dir string) []byte {
	var k keyFile
	if ok, err := store.ReadJSON(keyPath(dir), &k); !ok || err != nil {
		return nil
	}
	b, err := hex.DecodeString(k.SHA256)
	if err != nil || len(b) != sha256.Size {
		return nil
	}
	return b
}

// Reachable says whether a start with these --listen and --allow-host could
// be reached from another computer, so that it needs a key. In the Docker
// image the server listens on every address inside, and a local --allow-host
// says the port is published on this computer only.
func Reachable(listen, allow string, docker bool) bool {
	if allow != "" && !loopback(allow) {
		return true // a proxy or a tunnel brings others
	}
	if listen == "" || loopback(listen) {
		return false
	}
	return !docker || allow == ""
}

func loopback(hostport string) bool {
	host, _, _ := net.SplitHostPort(hostport)
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// admit lets a request into a server others can reach: with the key, or
// from this computer with a token of its own. Else it answers 401. done
// must be called when the request ends.
func (s *Server) admit(w http.ResponseWriter, r *http.Request) (_ *http.Request, done func(), ok bool) {
	got := r.Header.Get(keyHeader)
	if got != "" {
		sum := sha256.Sum256([]byte(got))
		if want := keyHash(s.KeyDir); subtle.ConstantTimeCompare(sum[:], want) == 1 {
			// A new key ends what the old one opened, event streams too.
			ctx, cancel := context.WithCancel(r.Context())
			go watchKey(ctx, cancel, s.KeyDir, want)
			return r.WithContext(ctx), cancel, true
		}
	}
	if fromHere(r) && s.ownToken(r) {
		return r, func() {}, true
	}
	if got != "" {
		select {
		case <-time.After(s.guesses.wait(time.Now())):
		case <-r.Context().Done():
		}
	}
	w.Header().Set("WWW-Authenticate", factory.Challenge)
	fail(w, http.StatusUnauthorized, errors.New("This rig-roll answers only with its key."))
	return nil, nil, false
}

func watchKey(ctx context.Context, cancel func(), dir string, had []byte) {
	t := time.NewTicker(keyPoll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if subtle.ConstantTimeCompare(keyHash(dir), had) != 1 {
				cancel()
				return
			}
		}
	}
}

// fromHere says whether the call comes from this computer: from a loopback
// address, or from the very address it was made to.
func fromHere(r *http.Request) bool {
	ip := ipOf(r.RemoteAddr)
	if ip == nil {
		return false
	}
	local, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	return ip.IsLoopback() || (ok && ip.Equal(ipOf(local.String())))
}

func ipOf(hostport string) net.IP {
	host, _, _ := net.SplitHostPort(hostport)
	return net.ParseIP(host)
}

// ownToken says whether the request carries the command line's token, or a
// member's or the builder's on the path where it works.
func (s *Server) ownToken(r *http.Request) bool {
	is := func(got, want string) bool {
		return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
	}
	bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	switch {
	case is(r.Header.Get("X-Rigroll-Token"), s.Token):
		return true
	case strings.HasPrefix(r.URL.Path, "/api/agent/"):
		return is(bearer, s.Hub.AgentToken(r.Header.Get("X-Rigroll-Factory"), r.Header.Get("X-Rigroll-Member")))
	case strings.HasPrefix(r.URL.Path, "/api/builder/tool/"):
		return is(bearer, s.BuilderToken)
	}
	return false
}

// guesses slows wrong keys down: after five, each further one waits for the
// next free second, at most 30 seconds; a quarter of an hour without one
// starts over. The right key never waits. The key is 256 random bits, so
// this is not what keeps it safe.
type guesses struct {
	mu         sync.Mutex
	wrong      int
	last, next time.Time
}

// wait counts a wrong key and says how long its answer waits.
func (g *guesses) wait(now time.Time) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	if now.Sub(g.last) > 15*time.Minute {
		g.wrong, g.next = 0, time.Time{}
	}
	g.wrong, g.last = g.wrong+1, now
	if g.wrong <= 5 {
		return 0
	}
	if g.next.Before(now) {
		g.next = now
	}
	g.next = g.next.Add(time.Second)
	if limit := now.Add(30 * time.Second); g.next.After(limit) {
		g.next = limit
	}
	return g.next.Sub(now)
}

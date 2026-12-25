package factory

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"rigroll/internal/platform"
)

// One rig-roll per folder (task-architecture design §3.6): the hub that has
// a team open holds .rig-roll/hub.lock, with its process and its address. A
// second hub on the folder is refused while the first one is alive and
// answers. A lock left by a hub that was killed is taken over.

// hubLock is hub.lock's content.
type hubLock struct {
	PID int    `json:"pid"`
	URL string `json:"url,omitempty"` // none for a command with no server
	// ID tells two locks of one process apart, so a team that closes late
	// does not remove the lock of its own reopening.
	ID string `json:"id"`
	At string `json:"at"`
}

func lockPath(dir string) string { return filepath.Join(dir, "hub.lock") }

// Challenge is the WWW-Authenticate header of a rig-roll that answers only
// with its key: its answer to a call without one says it is a rig-roll.
const Challenge = `Bearer realm="rig-roll"`

// probeWait is how long another hub gets to answer.
const probeWait = 2 * time.Second

// takeLock takes the folder for this hub, whose address is own, or says who
// has it.
func takeLock(dir, own string) (*hubLock, error) {
	id := make([]byte, 8)
	rand.Read(id)
	mine := &hubLock{PID: os.Getpid(), URL: own, ID: hex.EncodeToString(id), At: now()}
	b, err := json.Marshal(mine)
	if err != nil {
		return nil, err
	}
	path := lockPath(dir)
	for try := 0; try < 100; try++ {
		fh, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_, err = fh.Write(append(b, '\n'))
			if cerr := fh.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				os.Remove(path)
				return nil, fmt.Errorf("%s could not be written: %w", path, err)
			}
			return mine, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("%s could not be made: %w", path, err)
		}
		held, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue // let go just now
		}
		if err != nil {
			return nil, err
		}
		var other hubLock
		if json.Unmarshal(held, &other) != nil || other.PID == 0 {
			// Another hub is between making it and filling it, or was killed
			// there.
			if fi, err := os.Stat(path); err == nil && time.Since(fi.ModTime()) < 3*time.Second {
				time.Sleep(100 * time.Millisecond)
				continue
			}
		} else if err := other.held(own); err != nil {
			return nil, err
		}
		if err := dropStale(path, held); err != nil {
			return nil, err
		}
		log.Printf("%s: took over a lock whose rig-roll is gone (process %d, %s, since %s)", path, other.PID, orNone(other.URL), other.At)
	}
	return nil, fmt.Errorf("%s could not be taken; another rig-roll is opening this team.", path)
}

func orNone(url string) string {
	if url == "" {
		return "no address"
	}
	return url
}

// dropStale removes the lock that was judged stale and no other: a second
// hub may have judged the same one, removed it and made its own meanwhile.
func dropStale(path string, judged []byte) error {
	aside := fmt.Sprintf("%s.stale-%d-%d", path, os.Getpid(), time.Now().UnixNano())
	if err := os.Rename(path, aside); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if b, err := os.ReadFile(aside); err == nil && string(b) != string(judged) {
		// Not the one that was judged: give it back, unless a new one is there.
		os.Link(aside, path)
	}
	return os.Remove(aside)
}

// held says, as an error, that the lock's hub still has the team open.
func (l *hubLock) held(own string) error {
	if l.URL == "" || l.URL == own || !platform.Alive(l.PID) {
		// This hub listens at that address itself (own), so the hub that
		// wrote the lock is gone; a container's processes get the same
		// numbers and port again at each start.
		return nil
	}
	if !answers(l.URL) {
		return nil
	}
	port := l.URL
	if u, err := url.Parse(l.URL); err == nil && u.Port() != "" {
		port = u.Port()
	}
	return fmt.Errorf("This team is open in another rig-roll at port %s.", port)
}

// OpenElsewhere says, as an error, that another hub has the project's team
// open; own is this hub's address. It may take a few seconds.
func OpenElsewhere(project, own string) error {
	b, err := os.ReadFile(lockPath(StateDir(project)))
	var l hubLock
	if err != nil || json.Unmarshal(b, &l) != nil || l.PID == 0 {
		return nil
	}
	return l.held(own)
}

// answers says whether a rig-roll is at the address: one that answers, or
// one that takes the call and is too busy to answer, as a hub is while it
// opens its teams.
func answers(at string) bool {
	u, err := url.Parse(at)
	if err != nil || u.Host == "" {
		return false
	}
	c, err := net.DialTimeout("tcp", u.Host, probeWait)
	if err != nil {
		return false
	}
	c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), probeWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", at+"/api/hub", nil)
	if err != nil {
		return false
	}
	tr := &http.Transport{DisableKeepAlives: true} // no proxy: it is this machine
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return ctx.Err() != nil
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized && resp.Header.Get("WWW-Authenticate") == Challenge {
		return true
	}
	var o struct {
		Factories *json.RawMessage `json:"factories"`
		Templates *json.RawMessage `json:"templates"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&o); err != nil {
		return ctx.Err() != nil
	}
	return resp.StatusCode == http.StatusOK && o.Factories != nil && o.Templates != nil
}

// release lets the folder go, if the lock is still this one.
func (l *hubLock) release(dir string) {
	if l == nil {
		return
	}
	var now hubLock
	b, err := os.ReadFile(lockPath(dir))
	if err == nil && json.Unmarshal(b, &now) == nil && now.ID == l.ID {
		os.Remove(lockPath(dir))
	}
}

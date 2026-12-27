package factory

import (
	"bytes"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func writeLock(t *testing.T, rr string, l hubLock) {
	t.Helper()
	b, _ := json.Marshal(l)
	if err := os.WriteFile(lockPath(rr), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// logged catches what the log says.
func logged(t *testing.T) *bytes.Buffer {
	var b bytes.Buffer
	log.SetOutput(&b)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &b
}

func rigRoll(t *testing.T, body string) (url, port string) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/hub" {
			w.Write([]byte(body))
		}
	}))
	t.Cleanup(ts.Close)
	_, port, _ = net.SplitHostPort(ts.Listener.Addr().String())
	return ts.URL, port
}

const hubAnswer = `{"factories":[],"templates":[],"waiting":[],"links":[]}`

func TestASecondHubOnTheFolderIsRefused(t *testing.T) {
	pitest.Use(t)
	dir := project(t, linear, "analyst:spec", "builder:implement")
	rr := filepath.Join(dir, ".rig-roll")
	url, port := rigRoll(t, hubAnswer)
	first, err := Open(Options{ID: "test", Name: "Test", Project: dir, URL: url})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(first.Close)
	// Only the lock: the open team is saving its other files meanwhile.
	old, err := os.ReadFile(lockPath(rr))
	if err != nil {
		t.Fatal(err)
	}
	second := Options{ID: "test", Name: "Test", Project: dir, URL: "http://127.0.0.1:1"}
	if _, err := Open(second); err == nil || err.Error() != "This team is open in another rig-roll at port "+port+"." {
		t.Fatalf("the second hub: %v", err)
	}
	if now, err := os.ReadFile(lockPath(rr)); err != nil || !bytes.Equal(now, old) {
		t.Fatal("the refused hub touched the first one's lock")
	}
	// Once the first lets go, while its server still answers (a rebuild's
	// restart, a stop and start), the second opens it.
	first.Close()
	gone(t, lockPath(rr))
	g, err := Open(second)
	if err != nil {
		t.Fatal(err)
	}
	g.Close()
	gone(t, lockPath(rr))
}

// A hub takes calls before it answers them, while it opens its teams.
func TestAHubThatIsStillStartingHoldsItsLock(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	l := hubLock{PID: os.Getpid(), URL: "http://" + ln.Addr().String(), ID: "x"}
	if err := l.held("http://127.0.0.1:1"); err == nil {
		t.Fatal("a hub that is starting was taken for gone")
	}
}

func TestAStaleLockIsTakenOverAndLogged(t *testing.T) {
	pitest.Use(t)
	dir := project(t, linear, "analyst:spec", "builder:implement")
	rr := filepath.Join(dir, ".rig-roll")
	dead := exec.Command(os.Args[0], "-test.run=^$")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	live, _ := rigRoll(t, hubAnswer)
	other, _ := rigRoll(t, "some other server")
	// A port that refuses: only root may listen below 1024, so no test beside
	// this one can take it. 1 is this hub's own address below.
	closed := "http://127.0.0.1:9"
	for name, l := range map[string]hubLock{
		"the process is gone":                    {PID: dead.Process.Pid, URL: live, ID: "a"},
		"nothing at the port":                    {PID: os.Getpid(), URL: closed, ID: "b"},
		"another program at the port":            {PID: os.Getpid(), URL: other, ID: "c"},
		"our own address (a container's reuse)":  {PID: os.Getpid(), URL: live, ID: "d"},
		"a command with no server, killed in it": {PID: os.Getpid(), ID: "e"},
	} {
		t.Run(name, func(t *testing.T) {
			said := logged(t)
			writeLock(t, rr, l)
			own := "http://127.0.0.1:1"
			if strings.HasPrefix(name, "our own") {
				own = live
			}
			f, err := Open(Options{ID: "test", Name: "Test", Project: dir, URL: own})
			if err != nil {
				t.Fatal(err)
			}
			b, _ := os.ReadFile(lockPath(rr))
			if !strings.Contains(string(b), f.lock.ID) || !strings.Contains(string(b), own) {
				t.Errorf("the lock is %s", b)
			}
			if !strings.Contains(said.String(), "took over a lock whose rig-roll is gone") {
				t.Errorf("logged %q", said)
			}
			// A lock that is another's now is left alone.
			writeLock(t, rr, hubLock{PID: 1, ID: "another"})
			f.Close()
			if _, err := os.Stat(lockPath(rr)); err != nil {
				t.Error("closing removed another hub's lock")
			}
		})
	}
	aside, _ := filepath.Glob(lockPath(rr) + ".stale-*")
	if len(aside) != 0 {
		t.Errorf("left %v", aside)
	}
}

// A lock cut short by a kill while it was written.
func TestAnEmptyLockIsTakenOver(t *testing.T) {
	rr := t.TempDir()
	os.WriteFile(lockPath(rr), nil, 0o644)
	// Older than the time another hub gets to fill it.
	old := time.Now().Add(-4 * time.Second)
	os.Chtimes(lockPath(rr), old, old)
	logged(t)
	l, err := takeLock(rr, "http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	l.release(rr)
	gone(t, lockPath(rr))
}

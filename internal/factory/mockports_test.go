package factory

import (
	"bufio"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// portLauncher is fakeLauncher with a helper that keeps the port it was
// given, as impeccable's does: live uses the one that runs.
const portLauncher = `#!/bin/sh
echo "$@" >> calls.log
note=.impeccable/live/server.json
helper() {
  [ -f $note ] && return
  mkdir -p .impeccable/live
  sleep 60 >/dev/null 2>&1 &
  echo "{\"pid\":$!,\"port\":$1}" > $note
}
case "$1 $2" in
"live-server --background") helper ${3#--port=}; cat $note ;;
"live-server stop")
  [ -f $note ] && kill $(sed 's/.*"pid":\([0-9]*\).*/\1/' $note) 2>/dev/null
  rm -f $note
  echo stopped ;;
live*) helper 8400; echo '{"ok":true}' ;;
*) echo "ok $1" ;;
esac
`

// dockerPorts stands in for a container: a second loopback address takes the
// part of the one Docker delivers to, and two places are published.
func dockerPorts(t *testing.T) (ip string, first int) {
	t.Helper()
	for _, a := range []string{"127.0.0.2", "::1"} {
		if ln, err := net.Listen("tcp", net.JoinHostPort(a, "0")); err == nil {
			ln.Close()
			ip = a
			break
		}
	}
	if ip == "" {
		t.Skip("no second loopback address here")
	}
	oldIP, oldSite := containerIP, mockSiteIP
	containerIP, mockSiteIP = func() (string, error) { return ip, nil }, "127.0.0.1"
	t.Cleanup(func() { containerIP, mockSiteIP = oldIP, oldSite })
	free := func(p int) bool {
		for _, a := range []string{"127.0.0.1", ip} {
			ln, err := net.Listen("tcp", net.JoinHostPort(a, strconv.Itoa(p)))
			if err != nil {
				return false
			}
			ln.Close()
		}
		return true
	}
	// Not the same start in every run, so that runs at once seldom meet.
	for first = 24610 + 4*rand.IntN(1000); first < 30000; first += 4 {
		if free(first) && free(first+1) && free(first+2) && free(first+3) {
			t.Setenv("RIGROLL_MOCK_PORTS", fmt.Sprintf("%d-%d", first, first+3))
			return ip, first
		}
	}
	t.Fatal("no free ports")
	return "", 0
}

// onDockerPorts runs steps on four ports that were free a moment before.
// Another program, such as a second test run, can take one before a mock
// does: steps then says what is not where it belongs and runs again on other
// ports. What rig-roll itself gets wrong goes wrong every time.
func onDockerPorts(t *testing.T, steps func(ip string, first int) error) {
	t.Helper()
	var err error
	for range 5 {
		ip, first := dockerPorts(t)
		if err = steps(ip, first); err == nil {
			return
		}
		t.Log("trying other ports:", err)
	}
	t.Fatal(err)
}

// dockerTeam opens a team of a rig-roll in Docker with a page written.
func dockerTeam(t *testing.T) (*Factory, string) {
	t.Helper()
	dir := designTeam(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, Container: true, Env: func(string) []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	if _, err := f.Design("lead", "write", "index.html", "<html><body><div data-pick=\"A\">A</div></body></html>", nil); err != nil {
		t.Fatal(err)
	}
	return f, filepath.Join(dir, ".rig-roll", "mocks")
}

// through asks the helper through its published address and gives the status.
func through(t *testing.T, addr, host, origin string) int {
	t.Helper()
	req, _ := http.NewRequest("GET", "http://"+addr+"/health", nil)
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode
}

func TestAMockInDockerIsAtPublishedPortsAndRefusesOthers(t *testing.T) {
	skill := fakeImpeccable(t)
	os.WriteFile(filepath.Join(skill, "scripts", "impeccable"), []byte(portLauncher), 0o755)
	pitest.Use(t)
	onDockerPorts(t, func(ip string, first int) error {
		f, mocks := dockerTeam(t)
		openedMu.Lock()
		before := len(opened)
		openedMu.Unlock()
		out, err := f.Design("lead", "start", "", "", nil)
		if err != nil {
			return err
		}
		s, h := strconv.Itoa(first), strconv.Itoa(first+1)
		site := "http://127.0.0.1:" + s
		if !strings.Contains(out, site+"/index.html") {
			return fmt.Errorf("start said: %s", out)
		}
		if !strings.Contains(out, "did not open a tab") || strings.Contains(out, "It opened") {
			t.Fatalf("start said: %s", out)
		}
		openedMu.Lock()
		after := len(opened)
		openedMu.Unlock()
		if after != before {
			t.Fatal("rig-roll tried to open a browser inside Docker")
		}
		calls, _ := os.ReadFile(filepath.Join(mocks, "calls.log"))
		if i, j := strings.Index(string(calls), "live-server --background --port="+h), strings.Index(string(calls), "live --allow"); i < 0 || j < i {
			t.Fatalf("the helper was not started on the published port first: %s", calls)
		}

		// The site: its own names only, and only its page writes to the Lead.
		f.design.mu.Lock()
		token := f.design.token
		f.design.mu.Unlock()
		const hub = "http://127.0.0.1:4600"
		body := `{"page":"index.html","pick":"A"}`
		for _, c := range []struct {
			host, origin string
			want         int
		}{
			{"evil.example", site, 403},
			{ip + ":" + s, site, 403},
			{"127.0.0.1:" + s, hub, 403},
			{"127.0.0.1:" + s, "http://evil.example", 403},
			{"127.0.0.1:" + s, site, 200},
		} {
			if got := mockPost(t, site, "/__rigroll/say", "POST", c.host, c.origin, token, "application/json", body); got != c.want {
				t.Errorf("say with Host %s, Origin %s: %d, want %d", c.host, c.origin, got, c.want)
			}
		}
		if got := ownerTurns(f); len(got) != 1 || got[0] != "Picked A on index.html" {
			t.Fatalf("the Lead's queue got %q", got)
		}

		// The helper: a stand-in on 127.0.0.1, reached from outside only through
		// rig-roll's proxy, which streams.
		ln, err := net.Listen("tcp", "127.0.0.1:"+h)
		if err != nil {
			return err
		}
		done := make(chan struct{})
		helper := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/events" {
				io.WriteString(w, "data: 1\n")
				w.(http.Flusher).Flush()
				<-done
			}
		})}
		go helper.Serve(ln)
		defer helper.Close()
		defer close(done)
		addr := net.JoinHostPort(ip, h)
		for _, c := range []struct {
			host, origin string
			want         int
		}{
			{"localhost:" + h, "", 200},
			{"127.0.0.1:" + h, "", 200},
			{"localhost:" + h, site, 200},
			{"localhost:" + h, "http://localhost:" + s, 200},
			{"localhost:" + h, hub, 403},
			{"localhost:" + h, "http://localhost:4600", 403},
			{"localhost:" + h, "http://evil.example", 403},
			{"localhost:" + h, "null", 403},
			{"evil.example", "", 403},
			{"evil.example:" + h, site, 403},
			{"localhost:" + s, site, 403},
		} {
			if got := through(t, addr, c.host, c.origin); got != c.want {
				t.Errorf("helper with Host %s, Origin %q: %d, want %d", c.host, c.origin, got, c.want)
			}
		}
		req, _ := http.NewRequest("GET", "http://"+addr+"/events", nil)
		req.Host = "localhost:" + h
		res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if line, err := bufio.NewReader(res.Body).ReadString('\n'); line != "data: 1\n" {
			t.Fatalf("the event stream: %q %v", line, err)
		}
		return nil
	})
}

// Two teams show a mock each; with every place taken the next is told so in
// plain words, and stopping one frees its place.
func TestMockPlacesInDockerAreSharedAndFreed(t *testing.T) {
	skill := fakeImpeccable(t)
	os.WriteFile(filepath.Join(skill, "scripts", "impeccable"), []byte(portLauncher), 0o755)
	pitest.Use(t)
	onDockerPorts(t, func(_ string, first int) error {
		start := func(f *Factory) (string, error) { return f.Design("lead", "start", "", "", nil) }
		at := func(out string, port int) bool {
			return strings.Contains(out, "http://127.0.0.1:"+strconv.Itoa(port)+"/index.html")
		}
		a, _ := dockerTeam(t)
		b, _ := dockerTeam(t)
		c, _ := dockerTeam(t)
		if out, err := start(a); err != nil || !at(out, first) {
			return fmt.Errorf("the first team: %q %v", out, err)
		}
		if out, err := start(b); err != nil || !at(out, first+2) {
			return fmt.Errorf("the second team: %q %v", out, err)
		}
		if _, err := start(c); err == nil || !strings.Contains(err.Error(), "All 2 places for a mock are taken") || !strings.Contains(err.Error(), "design stop") {
			t.Fatalf("the third team: %v", err)
		}
		if _, err := a.Design("lead", "stop", "", "", nil); err != nil {
			t.Fatal(err)
		}
		if out, err := start(c); err != nil || !at(out, first) {
			return fmt.Errorf("after a stop: %q %v", out, err)
		}
		// A helper left on another port is stopped before the new one starts.
		note := filepath.Join(a.mocksDir(), ".impeccable", "live", "server.json")
		os.MkdirAll(filepath.Dir(note), 0o755)
		old := exec.Command("sleep", "60")
		if err := old.Start(); err != nil {
			t.Fatal(err)
		}
		gone := make(chan struct{})
		go func() { old.Wait(); close(gone) }()
		defer old.Process.Kill()
		os.WriteFile(note, []byte(fmt.Sprintf(`{"pid":%d,"port":8400}`, old.Process.Pid)), 0o644)
		b.Close()
		if out, err := start(a); err != nil || !at(out, first+2) {
			return fmt.Errorf("after a team closed: %q %v", out, err)
		}
		if got, _ := os.ReadFile(note); !strings.Contains(string(got), `"port":`+strconv.Itoa(first+3)) {
			t.Fatalf("the helper's note: %s", got)
		}
		select {
		case <-gone:
		case <-time.After(5 * time.Second):
			t.Fatal("the helper on the other port was left running")
		}
		return nil
	})
}

func TestTheMockPortsSettingIsReadOrRefused(t *testing.T) {
	for in, want := range map[string]int{"": 4, "4610-4617": 4, "5000-5001": 1, "5000-5002": 1} {
		if lo, places, err := mockPorts(in); err != nil || places != want || lo == 0 {
			t.Errorf("%q: %d places from %d, %v", in, places, lo, err)
		}
	}
	for _, in := range []string{"4610", "a-b", "4617-4610", "4610-4610", "80-90", "65535-65540"} {
		if _, _, err := mockPorts(in); err == nil {
			t.Errorf("%q was taken", in)
		}
	}
}

// The stop of an unused mock frees its place as design stop does.
func TestAnUnusedMockInDockerGivesItsPlaceBack(t *testing.T) {
	oldIdle := mockIdle
	// Registered first, so it runs after the teams have closed.
	t.Cleanup(func() { mockIdle = oldIdle })
	skill := fakeImpeccable(t)
	os.WriteFile(filepath.Join(skill, "scripts", "impeccable"), []byte(portLauncher), 0o755)
	pitest.Use(t)
	onDockerPorts(t, func(_ string, first int) error {
		mockIdle = 200 * time.Millisecond
		a, _ := dockerTeam(t)
		at := "http://127.0.0.1:" + strconv.Itoa(first) + "/index.html"
		if out, err := a.Design("lead", "start", "", "", nil); err != nil || !strings.Contains(out, at) {
			return fmt.Errorf("the first team: %q %v", out, err)
		}
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(first))
			if err == nil {
				ln.Close()
				break
			}
			if time.Now().After(end) {
				return fmt.Errorf("the unused mock kept its port %d", first)
			}
		}
		b, _ := dockerTeam(t)
		if out, err := b.Design("lead", "start", "", "", nil); err != nil || !strings.Contains(out, at) {
			return fmt.Errorf("after the idle stop: %q %v", out, err)
		}
		return nil
	})
}

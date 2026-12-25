package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/platform"
)

// Mocks of a rig-roll in Docker. Only published ports reach the owner's
// computer there, so a mock takes a place: two ports that compose.yaml
// publishes on the computer's 127.0.0.1 under the same numbers, one for the
// mock site and one for impeccable's helper. The addresses, Host and Origin
// are then what they are outside Docker. Which places are taken is read off
// the ports themselves, so all teams share them and closing frees them.

// mockPortsDefault is the range compose.yaml publishes, unless
// RIGROLL_MOCK_PORTS says another.
const mockPortsDefault = "4610-4617"

// mockSiteIP is where the mock site listens in Docker; tests replace it.
var mockSiteIP = "0.0.0.0"

// containerIP is the container's own address, where Docker delivers what
// comes to a published port; tests replace it.
var containerIP = func() (string, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if ip, ok := a.(*net.IPNet); ok && !ip.IP.IsLoopback() && ip.IP.To4() != nil {
			return ip.IP.String(), nil
		}
	}
	return "", errors.New("This container has no network address, so a mock cannot reach your computer.")
}

// mockPorts reads RIGROLL_MOCK_PORTS: the first port and how many places.
func mockPorts(s string) (first, places int, err error) {
	if s == "" {
		s = mockPortsDefault
	}
	a, b, _ := strings.Cut(s, "-")
	first, e1 := strconv.Atoi(a)
	last, e2 := strconv.Atoi(b)
	if e1 != nil || e2 != nil || first < 1024 || last > 65535 || last <= first {
		return 0, 0, fmt.Errorf("RIGROLL_MOCK_PORTS is %q; give a range of at least two ports from 1024 up, such as %s.", s, mockPortsDefault)
	}
	return first, (last - first + 1) / 2, nil
}

// mockListen opens what a new mock site listens on: natively a port of its
// own on 127.0.0.1; in Docker a free place, and then helper is the port
// impeccable's helper must use (else 0). Closing the listener frees both.
func (f *Factory) mockListen() (ln net.Listener, helper int, err error) {
	if !f.opt.Container {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		return ln, 0, err
	}
	ln, out, helper, err := mockPlace()
	if err != nil {
		return nil, 0, err
	}
	site := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	return &placeListener{ln, helperProxy(out, site, strconv.Itoa(helper))}, helper, nil
}

// mockPlace takes a free place in Docker: the mock site's listener, and the
// one on the published port of its helper.
func mockPlace() (ln, out net.Listener, helper int, err error) {
	first, places, err := mockPorts(os.Getenv("RIGROLL_MOCK_PORTS"))
	if err != nil {
		return nil, nil, 0, err
	}
	ip, err := containerIP()
	if err != nil {
		return nil, nil, 0, err
	}
	for i := range places {
		site, helper := first+2*i, first+2*i+1
		ln, err := net.Listen("tcp", net.JoinHostPort(mockSiteIP, strconv.Itoa(site)))
		if err != nil {
			continue
		}
		// The helper's own address must be free, and the proxy's beside it.
		own, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(helper))
		if err != nil {
			ln.Close()
			continue
		}
		own.Close()
		out, err = net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(helper)))
		if err != nil {
			ln.Close()
			continue
		}
		return ln, out, helper, nil
	}
	return nil, nil, 0, placesTaken{first, places}
}

// placesTaken is mockPlace with no place left; its words are the Lead's.
type placesTaken struct{ first, places int }

func (p placesTaken) Error() string {
	return fmt.Sprintf("All %d places for a mock are taken (ports %d-%d). Stop another mock with design stop, then try again.", p.places, p.first, p.first+2*p.places-1)
}

// placeListener is the mock site's listener in Docker; the helper's proxy
// closes with it.
type placeListener struct {
	net.Listener
	proxy *http.Server
}

func (l *placeListener) Close() error {
	l.proxy.Close()
	return l.Listener.Close()
}

// helperProxy passes the owner's browser on to impeccable's helper, which
// listens on 127.0.0.1 only and checks neither Host nor Origin: only under
// its own names, and only for this mock's page. Event streams go through
// as they come.
func helperProxy(ln net.Listener, site, helper string) *http.Server {
	to := &url.URL{Scheme: "http", Host: "127.0.0.1:" + helper}
	pass := &httputil.ReverseProxy{FlushInterval: -1, Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(to)
		r.Out.Host = r.In.Host
	}}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o := r.Header.Get("Origin") // a script tag sends none
		if (r.Host != "127.0.0.1:"+helper && r.Host != "localhost:"+helper) ||
			(o != "" && o != "http://127.0.0.1:"+site && o != "http://localhost:"+site) {
			http.Error(w, "Not here.", http.StatusForbidden)
			return
		}
		pass.ServeHTTP(w, r)
	})}
	go srv.Serve(ln)
	return srv
}

// helperRuns is the port of the helper the mocks folder's note names, or 0.
func helperRuns(dir string) int {
	var n struct{ PID, Port int }
	raw, err := os.ReadFile(filepath.Join(dir, ".impeccable", "live", "server.json"))
	if err != nil || json.Unmarshal(raw, &n) != nil || n.PID <= 1 || !platform.Alive(n.PID) {
		return 0
	}
	return n.Port
}

// startHelper starts impeccable's helper on the place's port before live
// does, which then uses it: Docker publishes that port, not one live picks.
// Natively there is nothing to do.
func (f *Factory) startHelper(copy, launcher, dir string) error {
	f.design.mu.Lock()
	port := f.design.helper
	f.design.mu.Unlock()
	if port == 0 {
		return nil
	}
	if p := helperRuns(dir); p != 0 && p != port {
		if _, err := f.runLauncher(copy, launcher, dir, []string{"live-server", "stop"}); err != nil {
			return err
		}
	}
	// From here the helper may run, so stopping the mock stops it.
	f.design.mu.Lock()
	f.design.live, f.design.by = true, copy
	f.design.mu.Unlock()
	out, err := f.runLauncher(copy, launcher, dir, []string{"live-server", "--background", "--port=" + strconv.Itoa(port)})
	if err == nil && helperRuns(dir) != port {
		err = fmt.Errorf("impeccable's helper did not start on port %d, the one Docker publishes for this mock. %s", port, out)
	}
	return err
}

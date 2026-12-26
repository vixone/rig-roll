package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"rigroll/internal/platform"
	"rigroll/internal/worktree"
)

// The extra "design": impeccable, the design skill of the package
// pi-impeccable (offered.go), for a member
// that only reads, such as the Lead. Its Pi gets the skill with --skill,
// and the tool design runs the skill's launcher with fixed verbs, in the
// team's mocks folder (<project>/.rig-roll/mocks) and nowhere else, and
// writes only page files there. rig-roll serves that folder on 127.0.0.1
// so the owner opens the mock in a tab of his own browser, never inside
// rig-roll's page; the helper and that server stop when the member's Pi
// ends or the team closes, and by themselves when nobody uses them.

// ownerPiDir is the owner's own Pi folder, read only; tests replace it,
// and RIGROLL_OWNER_PI names another one (pitest.Main sets it, so no
// package's tests read the owner's folder). Else it is where his Pi's own
// PI_CODING_AGENT_DIR says.
var ownerPiDir = func() string {
	if d := os.Getenv("RIGROLL_OWNER_PI"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	if d := os.Getenv("PI_CODING_AGENT_DIR"); d != "" {
		if rest, ok := strings.CutPrefix(d, "~/"); ok {
			return filepath.Join(home, rest)
		}
		return d
	}
	return filepath.Join(home, ".pi", "agent")
}

// OpenInBrowser opens an address in the owner's browser; tests replace it.
var OpenInBrowser = platform.OpenURL

// designRunMost is the longest one launcher run may take: rig-roll's
// tools wait at most five minutes for an answer.
var designRunMost = 280 * time.Second

// designPollMost is the longest live-poll waits, in milliseconds.
const designPollMost = 240000

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// mockIdle is how long after its last use an unused mock stops, and
// mockPickedIdle the same once an option is picked; tests shorten them.
var (
	mockIdle       = 2 * time.Hour
	mockPickedIdle = 10 * time.Minute
)

// designRun is the team's mock site and impeccable's helper.
type designRun struct {
	mu     sync.Mutex
	helper int // the port impeccable's helper must use, in Docker only (mockports.go)

	site *http.Server
	// unasked are the site's connections that have sent no request yet.
	unasked *unasked
	url     string // http://127.0.0.1:port
	// token is the mock site's own secret: its bar sends it back with each
	// message for the Lead.
	token string
	live  bool   // the helper may run
	by    string // the copy that started them
	page  string // the page design start or open showed last
	shows int    // counts those showings (mockrelay.go)

	picked bool      // the owner picked an option of the page shown
	last   time.Time // the last use
	busy   int       // design actions running now
	timer  *time.Timer
	// stopping is held for the whole of a stop, and as an action starts, so
	// a late stop never kills the helper that action starts.
	stopping sync.Mutex
}

// idleFor is how long the mock may stay unused. Call with d.mu held.
func (d *designRun) idleFor() time.Duration {
	if d.picked {
		return mockPickedIdle
	}
	return mockIdle
}

// mockTouch notes a use of the mock, so its unused time starts again. Call
// with f.design.mu held.
func (f *Factory) mockTouch() {
	d := &f.design
	if d.site == nil {
		return
	}
	d.last = time.Now()
	if d.timer == nil {
		d.timer = time.AfterFunc(d.idleFor(), f.mockIdleStop)
	} else {
		d.timer.Reset(d.idleFor())
	}
}

// mockUsed is mockTouch for a page load or what the owner sends, and notes
// a pick.
func (f *Factory) mockUsed(pick bool) {
	d := &f.design
	d.mu.Lock()
	defer d.mu.Unlock()
	d.picked = d.picked || pick
	f.mockTouch()
}

// mockBusy keeps the mock while a design action runs; call what it gives
// when the action ends.
func (f *Factory) mockBusy() func() {
	d := &f.design
	d.stopping.Lock()
	defer d.stopping.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.busy++
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.busy--
		f.mockTouch()
	}
}

// mockIdleStop stops a mock that was left unused for its time.
func (f *Factory) mockIdleStop() {
	d := &f.design
	d.stopping.Lock()
	defer d.stopping.Unlock()
	d.mu.Lock()
	// A use since the timer fired has set it again, as has the end of an
	// action still running.
	due := d.site != nil && d.busy == 0 && time.Since(d.last) >= d.idleFor()
	d.mu.Unlock()
	if due {
		f.stopDesignLocked("")
	}
}

// mocksDir is the team's mocks folder.
func (f *Factory) mocksDir() string {
	return filepath.Join(f.dir, "mocks")
}

// prepareMocks makes the mocks folder, with a git repository of its own so
// impeccable keeps its files there and never in the project around it.
func (f *Factory) prepareMocks() (string, error) {
	dir := f.mocksDir()
	if f.dir == "" || inGitDir(dir) {
		// git init there would write to some repository's own config.
		return "", fmt.Errorf("rig-roll will not make a git repository in %q.", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		// worktree.Init drops GIT_DIR and the like: with GIT_DIR set to a
		// worktree's git folder, git init sets core.bare = true in the
		// owner's .git/config.
		if worktree.Init(dir) != nil {
			os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
		}
	}
	return dir, nil
}

// inGitDir says whether path lies inside a .git folder.
func inGitDir(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(path)), "/") {
		if part == ".git" {
			return true
		}
	}
	return false
}

// mockFiles are the kinds of file design writes.
var mockFiles = map[string]bool{".html": true, ".htm": true, ".css": true, ".js": true, ".svg": true, ".json": true, ".md": true}

// mockPath checks a file name given for the mocks folder.
func mockPath(name string) (string, error) {
	name = strings.TrimSpace(filepath.ToSlash(name))
	bad := errors.New("Give the file as a name inside the mocks folder, such as index.html or css/site.css.")
	if name == "" || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "~") || filepath.IsAbs(name) || strings.Contains(name, "\\") {
		return "", bad
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") {
			return "", bad
		}
	}
	if !mockFiles[strings.ToLower(filepath.Ext(name))] {
		return "", errors.New("design writes only page files: .html, .css, .js, .svg, .json or .md.")
	}
	return filepath.FromSlash(name), nil
}

// designVerbs are the launcher's verbs design runs; the rest (install,
// update, hooks, telemetry, ...) it refuses.
var designVerbs = map[string]bool{
	"context": true, "live": true, "live-generate": true, "live-poll": true, "live-status": true,
	"live-resume": true, "live-accept": true, "live-complete": true, "live-wrap": true,
	"live-insert": true, "live-server": true, "detect": true, "detect-csp": true,
}

// localURL says whether an address is on this computer.
func localURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// designPathFlags are the launcher's flags whose value is a file it reads
// or writes; the value must be a plain path inside the mocks folder.
var designPathFlags = map[string]bool{"--file": true, "--target": true, "--data-file": true, "--prompt-file": true}

// plainArg checks one argument, or the value of a --flag=value: an address
// only on this computer, and no path that leaves the mocks folder.
func plainArg(a string) error {
	if strings.Contains(a, "://") {
		if !localURL(a) {
			return fmt.Errorf("design opens only addresses on this computer (127.0.0.1 or localhost), not %q.", a)
		}
		return nil
	}
	if strings.HasPrefix(a, "/") || strings.HasPrefix(a, "~") || strings.HasPrefix(a, "\\") || filepath.IsAbs(a) {
		return errors.New("Give paths relative to the mocks folder, such as index.html.")
	}
	for _, part := range strings.Split(strings.ReplaceAll(a, "\\", "/"), "/") {
		if part == ".." {
			return errors.New("Give paths inside the mocks folder, without ..")
		}
	}
	return nil
}

// insideMocks checks that a relative path stays in the mocks folder: no
// .., and no link on the way that leads out of it.
func insideMocks(dir, rel string) error {
	bad := errors.New("Give the file as a plain path inside the mocks folder, such as index.html; a link there may not lead out of it.")
	rel = filepath.ToSlash(strings.TrimSpace(rel))
	if rel == "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "~") || filepath.IsAbs(rel) || strings.Contains(rel, "\\") || strings.Contains(rel, "://") {
		return bad
	}
	p := dir
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return bad
		}
		p = filepath.Join(p, part)
		st, err := os.Lstat(p)
		if err != nil {
			break // the rest does not exist yet, so it is no link
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return bad
		}
	}
	return nil
}

// designArgs checks the launcher's arguments, with paths against the
// mocks folder dir, and bounds live-poll's wait.
func designArgs(dir string, args []string) ([]string, error) {
	if len(args) == 0 || !designVerbs[args[0]] {
		return nil, errors.New("Give the launcher's verb first in args, e.g. [\"live-poll\"]. design runs context, live, live-generate, live-poll, live-status, live-resume, live-accept, live-complete, live-wrap, live-insert, live-server (stop or status), detect and detect-csp.")
	}
	verb := args[0]
	out := []string{verb}
	timeout := false
	for i := 1; i < len(args); i++ {
		a := args[i]
		if len(a) > 8000 {
			return nil, errors.New("One argument is too long; put long text in a file with action write and pass its name.")
		}
		if err := plainArg(a); err != nil {
			return nil, err
		}
		if flag, v, ok := strings.Cut(a, "="); ok && strings.HasPrefix(flag, "-") {
			if err := plainArg(v); err != nil {
				return nil, err
			}
			if designPathFlags[flag] {
				if err := insideMocks(dir, v); err != nil {
					return nil, err
				}
			}
		} else if designPathFlags[a] && i+1 < len(args) {
			if err := insideMocks(dir, args[i+1]); err != nil {
				return nil, err
			}
		}
		if verb == "live-poll" {
			if a == "--stream" {
				return nil, errors.New("design waits for one event at a time; leave out --stream.")
			}
			if v, ok := strings.CutPrefix(a, "--timeout="); ok || a == "--timeout" {
				if !ok && i+1 < len(args) {
					i++
					v = args[i]
				}
				n, err := strconv.Atoi(v)
				if err != nil || n <= 0 || n > designPollMost {
					n = designPollMost
				}
				out = append(out, "--timeout="+strconv.Itoa(n))
				timeout = true
				continue
			}
		}
		out = append(out, a)
	}
	if verb == "live-server" && (len(out) != 2 || (out[1] != "stop" && out[1] != "status")) {
		return nil, errors.New("live-server takes stop or status; live starts the helper.")
	}
	if verb == "live-poll" && !timeout {
		out = append(out, "--timeout="+strconv.Itoa(designPollMost))
	}
	return out, nil
}

// Design runs one action of the design tool for a copy: write, start,
// open, run, status or stop.
func (f *Factory) Design(copy, action, file, text string, args []string) (string, error) {
	m, _, err := f.toolMember(copy, "design")
	if err != nil {
		return "", err
	}
	skill, err := f.findImpeccable()
	if err != nil {
		return "", errors.New(f.Named(err.Error()))
	}
	select {
	case <-f.closed:
		return "", errors.New("This team is stopping; design does not run now.")
	default:
	}
	dir, err := f.prepareMocks()
	if err != nil {
		return "", err
	}
	launcher := filepath.Join(skill, "scripts", "impeccable")
	defer f.mockBusy()()
	switch action {
	case "write":
		p, err := mockPath(file)
		if err != nil {
			return "", err
		}
		if len(text) > 2<<20 {
			return "", errors.New("The file is too big for a mock (more than 2 MB).")
		}
		if err := insideMocks(dir, filepath.ToSlash(p)); err != nil {
			return "", err
		}
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			return "", err
		}
		return "Wrote " + filepath.ToSlash(p) + " in the mocks folder (" + dir + ").", nil
	case "start", "open":
		if file == "" {
			file = "index.html"
		}
		p, err := mockPath(file)
		if err != nil {
			return "", err
		}
		if !isFile(filepath.Join(dir, p)) {
			return "", fmt.Errorf("There is no %s in the mocks folder yet; write it first with action write.", filepath.ToSlash(p))
		}
		site, err := f.mockSite(m.Copy, dir)
		if err != nil {
			return "", err
		}
		f.design.mu.Lock()
		f.design.picked = false
		f.design.mu.Unlock()
		page := site + "/" + filepath.ToSlash(p)
		said := ""
		if action == "start" {
			if err := f.startHelper(m.Copy, launcher, dir); err != nil {
				return "", err
			}
			if err := liveConfig(dir); err != nil {
				said = pickOnIndexOnly + "\n\n"
			}
			a := []string{"live", "--allow-missing-context", "--dev-url", "--auto-config"}
			if filepath.ToSlash(p) != "index.html" {
				a = append(a, "--target", filepath.ToSlash(p))
			}
			out, err := f.runLauncher(m.Copy, launcher, dir, a)
			if err != nil {
				return "", err
			}
			said = out + "\n\n" + said
		}
		f.mockShown(filepath.ToSlash(p))
		opened := "It opened in a new tab of the owner's browser."
		if f.opt.Container {
			opened = "rig-roll runs in Docker and did not open a tab: the owner opens the page by your link."
		} else if err := OpenInBrowser(page); err != nil {
			opened = "It could not open the owner's browser (" + err.Error() + ")."
		}
		return said + "The mock is at " + page + " . " + opened + " Give the owner this address in your reply as well, as a link; it is on this computer only; when the owner watches this team from another computer, the page there shows your link with its own address, so give it as it is. The owner can answer in the \"Tell the Lead\" bar at the bottom of the page; that comes to you as his message. To catch a pick made in impeccable's own controls, wait with action run and args [\"live-poll\"].", nil
	case "run":
		a, err := designArgs(dir, args)
		if err != nil {
			return "", err
		}
		if a[0] == "live-server" && a[1] == "stop" {
			return f.stopDesign(""), nil
		}
		if a[0] == "live" || a[0] == "live-generate" {
			if _, err := f.mockSite(m.Copy, dir); err != nil {
				return "", err
			}
			if err := f.startHelper(m.Copy, launcher, dir); err != nil {
				return "", err
			}
		}
		out, err := f.runLauncher(m.Copy, launcher, dir, a)
		if a[0] == "live-poll" && acceptEvent.MatchString(out) {
			f.mockUsed(true) // a pick in impeccable's own controls
		}
		return out, err
	case "status", "":
		d := &f.design
		d.mu.Lock()
		site, live := d.url, d.live
		d.mu.Unlock()
		if site == "" && !live {
			return "No mock is shown now. The mocks folder is " + dir + ". Write a page with action write, then show it with action start.", nil
		}
		out, _ := f.runLauncher(m.Copy, launcher, dir, []string{"live-status"})
		return "The mock site runs at " + site + " from " + dir + ".\n" + out, nil
	case "stop":
		return f.stopDesign(""), nil
	}
	return "", fmt.Errorf("design has no action %q; use write, start, open, run, status or stop.", action)
}

// acceptEvent is live-poll's event for a variant the owner accepted.
var acceptEvent = regexp.MustCompile(`"type"\s*:\s*"accept"`)

// runLauncher runs impeccable's launcher in the mocks folder, no shell,
// and gives back what it said, with the launcher's long path shortened to
// "impeccable" and its file addresses turned into the mock site's.
func (f *Factory) runLauncher(copy, launcher, dir string, args []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), designRunMost)
	defer cancel()
	cmd := exec.CommandContext(ctx, launcher, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "IMPECCABLE_SKILL_DIR="+filepath.Dir(filepath.Dir(launcher)))
	// A file, not a pipe: the helper live starts in the background keeps
	// what it was given open, and a pipe would wait for it.
	tmp, err := os.CreateTemp("", "rigroll-design-*.out")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	cmd.Stdout, cmd.Stderr = tmp, tmp
	err = cmd.Run()
	out, _ := os.ReadFile(tmp.Name())
	if args[0] == "live" || args[0] == "live-generate" {
		d := &f.design
		d.mu.Lock()
		d.live, d.by = true, copy
		d.mu.Unlock()
	}
	s := f.designText(launcher, dir, string(out))
	if ctx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("impeccable %s took too long and was stopped. %s", args[0], s)
	}
	if err != nil && strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("impeccable %s failed: %v", args[0], err)
	}
	if err != nil {
		s = "impeccable " + args[0] + " ended with an error:\n" + s
	}
	return s, nil
}

// designText tidies what the launcher said for the member.
func (f *Factory) designText(launcher, dir, s string) string {
	s = strings.ReplaceAll(s, launcher, "impeccable")
	f.design.mu.Lock()
	site := f.design.url
	f.design.mu.Unlock()
	if site != "" {
		dirs := []string{dir}
		if real, err := filepath.EvalSymlinks(dir); err == nil && real != dir {
			dirs = append(dirs, real)
		}
		for _, d := range dirs {
			s = strings.ReplaceAll(s, "file://"+filepath.ToSlash(d)+"/", site+"/")
		}
	}
	const most = 30000
	if len(s) > most {
		s = strings.ToValidUTF8(s[:most], "") + "\n… cut here."
	}
	return strings.TrimRight(s, "\n")
}

// mockSite serves the mocks folder on 127.0.0.1 and gives its address.
func (f *Factory) mockSite(copy, dir string) (string, error) {
	d := &f.design
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.site != nil {
		return d.url, nil
	}
	ln, helper, err := f.mockListen()
	if err != nil {
		return "", err
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	token, err := newToken()
	if err != nil {
		ln.Close()
		return "", err
	}
	files := http.FileServer(http.Dir(dir))
	quiet := &unasked{m: map[net.Conn]bool{}}
	srv := &http.Server{ConnState: quiet.state, ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "127.0.0.1:"+port && r.Host != "localhost:"+port {
			http.Error(w, "Not here.", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, mockRoute) {
			f.mockSayHTTP(w, r, dir, port, token)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Only reading.", http.StatusMethodNotAllowed)
			return
		}
		for _, part := range strings.Split(r.URL.Path, "/") {
			if strings.HasPrefix(part, ".") {
				http.NotFound(w, r)
				return
			}
		}
		f.mockUsed(false)
		w.Header().Set("Cache-Control", "no-store")
		if servePage(w, r, dir, token) {
			return
		}
		files.ServeHTTP(w, r)
	})}
	go srv.Serve(ln)
	d.site, d.unasked, d.url, d.by, d.token = srv, quiet, "http://127.0.0.1:"+port, copy, token
	d.helper = helper
	f.changed()
	return d.url, nil
}

// unasked holds a server's connections that have sent no request yet. A
// browser opens such connections ahead of need, and so does Go's client
// when two requests follow each other closely. Shutdown waits for each of
// them until it is 5 seconds old, so a stop closes them first.
type unasked struct {
	mu sync.Mutex
	m  map[net.Conn]bool
}

// state is the server's ConnState.
func (u *unasked) state(c net.Conn, s http.ConnState) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if s == http.StateNew {
		u.m[c] = true
	} else {
		delete(u.m, c)
	}
}

func (u *unasked) close() {
	u.mu.Lock()
	defer u.mu.Unlock()
	for c := range u.m {
		c.Close()
	}
}

// stopDesign stops the mock site and impeccable's helper: all of them, or
// only when copy started them.
func (f *Factory) stopDesign(copy string) string {
	f.design.stopping.Lock()
	defer f.design.stopping.Unlock()
	return f.stopDesignLocked(copy)
}

// stopDesignLocked is stopDesign with f.design.stopping held.
func (f *Factory) stopDesignLocked(copy string) string {
	d := &f.design
	d.mu.Lock()
	if copy != "" && d.by != copy {
		d.mu.Unlock()
		return ""
	}
	site, quiet, live := d.site, d.unasked, d.live
	d.site, d.unasked, d.url, d.live, d.by, d.token, d.picked, d.page = nil, nil, "", false, "", "", false, ""
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	d.mu.Unlock()
	if site != nil {
		f.changed()
		// Requests being answered get 2 seconds to end; what is left then is
		// closed too.
		quiet.close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if site.Shutdown(ctx) != nil {
			site.Close()
		}
		cancel()
	}
	if live {
		dir := f.mocksDir()
		if skill, err := f.findImpeccable(); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			cmd := exec.CommandContext(ctx, filepath.Join(skill, "scripts", "impeccable"), "live-server", "stop")
			cmd.Dir = dir
			cmd.Run()
			cancel()
		}
		// If the helper is still there, its own note names it.
		var srv struct {
			PID int `json:"pid"`
		}
		if raw, err := os.ReadFile(filepath.Join(dir, ".impeccable", "live", "server.json")); err == nil && json.Unmarshal(raw, &srv) == nil && srv.PID > 1 {
			if platform.Alive(srv.PID) {
				if p, err := os.FindProcess(srv.PID); err == nil {
					p.Kill()
				}
			}
			os.Remove(filepath.Join(dir, ".impeccable", "live", "server.json"))
		}
	}
	if site == nil && !live {
		return "No mock was shown."
	}
	return "The mock site and impeccable's helper stopped. The pages stay in " + f.mocksDir() + "."
}

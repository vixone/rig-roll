package testhub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Call is one browser action a member asks for.
type Call struct {
	Action string `json:"action"`
	URL    string `json:"url"`    // open, goto
	Target string `json:"target"` // an element ref from the snapshot (e15) or a selector
	Text   string `json:"text"`   // fill, type, select
	Key    string `json:"key"`    // press
	Name   string `json:"name"`   // screenshot: the file's name, without .png
	Code   string `json:"code"`   // eval: a function, () => ...
	Width  int    `json:"width"`  // resize
	Height int    `json:"height"` // resize
	Full   bool   `json:"full"`   // screenshot: the whole page, not only what shows
	Steps  []Call `json:"steps"`  // steps: the calls to run in order
}

// MaxSteps is how many calls one steps call may hold.
const MaxSteps = 30

// Settle is run by eval before a screenshot, so that it shows the last
// change: wait until the page's content has been quiet for 250 ms (3 s at
// most, for a page that never is), then until two frames are drawn.
const Settle = `() => new Promise(done => { let quiet; const end = () => { seen.disconnect(); clearTimeout(quiet); clearTimeout(most); requestAnimationFrame(() => requestAnimationFrame(() => done())); }; const wait = () => { clearTimeout(quiet); quiet = setTimeout(end, 250); }; const seen = new MutationObserver(wait); const most = setTimeout(end, 3000); seen.observe(document, { subtree: true, childList: true, attributes: true, characterData: true }); wait(); })`

// Actions are the browser actions a member may use; nothing else runs.
var Actions = []string{"open", "goto", "snapshot", "click", "fill", "type", "press", "hover", "select", "check", "uncheck", "screenshot", "eval", "resize", "reload", "back", "console", "close", "steps"}

// Command is the program that drives the browser; a variable for tests.
var Command = "playwright-cli"

var browserTimeout = 90 * time.Second

// Local says whether a host is this computer.
func Local(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Origin is a URL's origin, scheme://host:port, the port always written.
func Origin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return u.Scheme + "://" + net.JoinHostPort(u.Hostname(), port)
}

// CheckURL lets a URL through only when it is on this computer and its
// origin is one of allowed (the test hub's, and what the owner added).
func CheckURL(raw string, allowed []string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%q is not a web address the browser may open; give a full http:// address of the test hub.", raw)
	}
	if !Local(u.Hostname()) {
		return fmt.Errorf("The browser only opens pages on this computer (localhost), not %s.", u.Hostname())
	}
	o := Origin(u)
	for _, a := range allowed {
		if au, err := url.Parse(a); err == nil && au.Host != "" && Origin(au) == o {
			return nil
		}
	}
	return fmt.Errorf("The browser only opens the test hub (%s); %s is not allowed. The owner can allow more addresses on this computer in the team's settings.", strings.Join(allowed, ", "), o)
}

// leaving finds code in an eval that would take the page somewhere else.
var leaving = regexp.MustCompile(`(?i)location|window\.open|\bopen\s*\(|https?:|//[a-z0-9.-]+[:/]|\bhref\b|navigate|document\.domain|<iframe|\bsrc\b`)

// flagLike is text playwright-cli would read as an option, not a value.
var flagLike = regexp.MustCompile(`^--?[A-Za-z]`)

var fileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,80}$`)

// Args is the playwright-cli command line for a call. session names the
// member's own browser; config is the file that holds the browser to the
// allowed origins; shots is where screenshots go.
func Args(session, config, shots string, c Call, allowed []string) ([]string, error) {
	if len(allowed) == 0 {
		return nil, errors.New("Start the test hub first (testhub with action start); the browser opens only its page.")
	}
	plain := func(what, s string) error {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("Say the %s for %s.", what, c.Action)
		}
		if flagLike.MatchString(s) {
			return fmt.Errorf("The %s may not start like an option (-x or --x).", what)
		}
		return nil
	}
	a := []string{"-s=" + session}
	switch c.Action {
	case "open", "goto":
		u := c.URL
		if u == "" && c.Action == "open" {
			u = allowed[0] + "/"
		}
		if err := CheckURL(u, allowed); err != nil {
			return nil, err
		}
		a = append(a, c.Action, u)
		if c.Action == "open" {
			a = append(a, "--config="+config)
		}
	case "snapshot", "reload", "close", "console":
		a = append(a, c.Action)
	case "back":
		a = append(a, "go-back")
	case "click", "hover", "check", "uncheck":
		if err := plain("target", c.Target); err != nil {
			return nil, err
		}
		a = append(a, c.Action, c.Target)
	case "fill", "select":
		if err := plain("target", c.Target); err != nil {
			return nil, err
		}
		if flagLike.MatchString(c.Text) {
			return nil, errors.New("The text may not start like an option (-x or --x).")
		}
		a = append(a, c.Action, c.Target, c.Text)
	case "type":
		if err := plain("text", c.Text); err != nil {
			return nil, err
		}
		a = append(a, "type", c.Text)
	case "press":
		if err := plain("key", c.Key); err != nil {
			return nil, err
		}
		a = append(a, "press", c.Key)
	case "resize":
		if c.Width < 200 || c.Height < 200 || c.Width > 4000 || c.Height > 4000 {
			return nil, errors.New("Give width and height between 200 and 4000.")
		}
		a = append(a, "resize", strconv.Itoa(c.Width), strconv.Itoa(c.Height))
	case "screenshot":
		name := strings.TrimSuffix(c.Name, ".png")
		if name == "" {
			name = "shot-" + time.Now().Format("150405")
		}
		if !fileName.MatchString(name) || strings.Contains(name, "..") {
			return nil, fmt.Errorf("%q is not a plain file name; use letters, digits, dashes and dots.", c.Name)
		}
		a = append(a, "screenshot")
		if c.Target != "" {
			if err := plain("target", c.Target); err != nil {
				return nil, err
			}
			a = append(a, c.Target)
		}
		a = append(a, "--filename="+filepath.Join(shots, name+".png"))
		if c.Full {
			a = append(a, "--full-page")
		}
	case "eval":
		if err := plain("code", c.Code); err != nil {
			return nil, err
		}
		if leaving.MatchString(c.Code) {
			return nil, errors.New("eval may only read the page; code that could take it to another address (location, open, href, src, a web address) is refused. Use goto for the test hub's pages.")
		}
		a = append(a, "eval", c.Code)
		if c.Target != "" {
			if err := plain("target", c.Target); err != nil {
				return nil, err
			}
			a = append(a, c.Target)
		}
	default:
		return nil, fmt.Errorf("The browser has no action %q. It has: %s.", c.Action, strings.Join(Actions, ", "))
	}
	return a, nil
}

// WriteConfig writes the browser's settings: a fresh profile kept in
// memory, no window, and only the allowed origins reachable. The browser
// itself refuses every other address, so the check in Args is not the only
// one.
func WriteConfig(path, outDir string, allowed []string) error {
	cfg := map[string]any{
		"browser": map[string]any{
			"isolated":      true,
			"launchOptions": map[string]any{"headless": true},
		},
		"network":   map[string]any{"allowedOrigins": allowed},
		"outputDir": outDir,
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// Run runs playwright-cli in dir and returns what it said.
func Run(dir string, args []string) (string, error) {
	return RunContext(context.Background(), dir, args)
}

// RunContext is Run that also gives up when parent is done.
func RunContext(parent context.Context, dir string, args []string) (string, error) {
	if _, err := exec.LookPath(Command); err != nil {
		return "", errors.New("The browser needs Playwright's command line, which is not installed here. The owner can install it with: npm install -g @playwright/cli, then: playwright-cli install-browser")
	}
	ctx, cancel := context.WithTimeout(parent, browserTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, Command, args...)
	cmd.Dir, cmd.Env = dir, env()
	out, err := cmd.CombinedOutput()
	if parent.Err() != nil {
		return "", errors.New("The browser ran out of time for this call; do the rest in another one.")
	}
	if ctx.Err() != nil {
		return output(out), fmt.Errorf("The browser did not answer within %s.", browserTimeout)
	}
	if err != nil {
		return "", fmt.Errorf("The browser said: %s", output(out))
	}
	return output(out), nil
}

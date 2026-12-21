package factory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"rigroll/internal/testhub"
)

// The extra tools a worker's spec can ask for (ExtraTools): a test copy of
// rig-roll and a browser on it, and git read only. run_checks runs in the
// member's own Pi (rigroll-tools.ts), as it may take minutes.

// testHubs are the test hubs the members run, by copy name.
type testHubs struct {
	mu   sync.Mutex // held while one starts, so a copy starts one at a time
	hubs map[string]*testhub.Hub
}

// toolMember is the member copy that calls an extra tool, and the folder
// its Pi runs in; it fails when the copy's spec does not give it the tool
// or the owner switched it off.
func (f *Factory) toolMember(copy, tool string) (*Member, string, error) {
	f.mu.Lock()
	m := f.copyNamed(copy)
	if m == nil {
		m = f.member(copy)
	}
	if m == nil {
		f.mu.Unlock()
		return nil, "", fmt.Errorf("There is no member %q.", copy)
	}
	ext := extOf(f.def.Workers[m.Name])
	off := false
	if ms := m.state(); ms != nil {
		off = contains(ms.ToolsOff, tool)
	}
	f.mu.Unlock()
	if !ext.hasExtraTool(tool) || off {
		return nil, "", fmt.Errorf("%s does not have the tool %s. The owner gives it in the role's spec (x-rig-roll extras) and switches it on the Tools and skills page.", m.DisplayName(), tool)
	}
	m.mu.Lock()
	dir := m.dir
	m.mu.Unlock()
	if dir == "" {
		dir = f.work
	}
	return m, dir, nil
}

// TestHub starts, stops or reports a copy's test hub: rig-roll built from
// the copy's worktree, on its own free port, with its own data folder and
// the fake Pi.
func (f *Factory) TestHub(copy, action string) (string, error) {
	m, dir, err := f.toolMember(copy, "testhub")
	if err != nil {
		return "", err
	}
	th := &f.tests
	th.mu.Lock()
	defer th.mu.Unlock()
	h := th.hubs[m.Copy]
	if h != nil && !h.Alive() {
		delete(th.hubs, m.Copy)
		h = nil
	}
	switch action {
	case "", "status":
		if h == nil {
			return "No test hub runs for you. Start one with action start.", nil
		}
		return "Your test hub runs at " + h.URL + " from " + filepath.Dir(h.Dir) + ".", nil
	case "start":
		if h != nil {
			return "Your test hub already runs at " + h.URL + ". Open it with the browser (action open).", nil
		}
		select {
		case <-f.closed:
			return "", errors.New("This team is stopping; no test hub starts now.")
		default:
		}
		if filepath.Clean(dir) == filepath.Clean(f.Project) {
			return "", errors.New("The test hub runs only from a task's worktree, never from the owner's own checkout.")
		}
		h, err := testhub.Start(dir, f.opt.HubHome)
		if err != nil {
			return "", err
		}
		th.hubs[m.Copy] = h
		return "The test hub runs at " + h.URL + ", built from " + dir + ", with its own data in " + h.Home + " and a fake Pi that answers every message with one fixed line. It has one team, Test team. Open it with the browser (action open). It stops when you call testhub with action stop, and when your Pi ends.", nil
	case "stop":
		if h == nil {
			return "No test hub runs for you.", nil
		}
		f.closeBrowser(m, dir)
		h.Stop()
		delete(th.hubs, m.Copy)
		return "The test hub stopped.", nil
	}
	return "", fmt.Errorf("testhub has no action %q; use start, stop or status.", action)
}

// session is the name of a copy's own browser.
func (f *Factory) session(m *Member) string {
	return "rr-" + f.ID + "-" + m.Copy
}

// browserAllowed are the origins the copy's browser may open: its test
// hub's, then what the owner added.
func (f *Factory) browserAllowed(m *Member) []string {
	var out []string
	f.tests.mu.Lock()
	if h := f.tests.hubs[m.Copy]; h != nil && h.Alive() {
		out = append(out, h.URL)
	}
	f.tests.mu.Unlock()
	if len(out) == 0 {
		return nil
	}
	f.mu.Lock()
	out = append(out, f.st.Config.BrowserAllow...)
	f.mu.Unlock()
	return out
}

// shotsDir is where a copy's screenshots go: its task's folder, which
// stays after the worktree is removed.
func (f *Factory) shotsDir(m *Member) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.currentConversation(m, ""); c != nil {
		return filepath.Join(f.convDir(c.ID), "shots")
	}
	return filepath.Join(f.dir, "shots")
}

// Browser runs one browser action for a copy, on its test hub's page.
func (f *Factory) Browser(copy string, c testhub.Call) (string, error) {
	m, dir, err := f.toolMember(copy, "browser")
	if err != nil {
		return "", err
	}
	allowed := f.browserAllowed(m)
	shots := f.shotsDir(m)
	run := testhub.LayoutOf(dir).Dir
	config := filepath.Join(run, "browser.json")
	args, err := testhub.Args(f.session(m), config, shots, c, allowed)
	if err != nil {
		return "", err
	}
	if c.Action == "open" {
		// A browser left open holds the settings it opened with, which may
		// name an older test hub's port: open always starts it afresh.
		f.closeBrowser(m, dir)
		if err := testhub.WriteConfig(config, "out", allowed); err != nil {
			return "", err
		}
	}
	if c.Action == "screenshot" {
		if err := os.MkdirAll(shots, 0o755); err != nil {
			return "", err
		}
	}
	out, err := testhub.Run(run, args)
	if err != nil {
		return "", err
	}
	if c.Action == "screenshot" {
		p := args[len(args)-1]
		if c.Full {
			p = args[len(args)-2]
		}
		p = strings.TrimPrefix(p, "--filename=")
		return "Saved the screenshot as " + p + ". Show it to the owner with send_file, and name it in your report.", nil
	}
	return out, nil
}

// closeBrowser closes a copy's browser, if it has one open.
func (f *Factory) closeBrowser(m *Member, dir string) {
	run := testhub.LayoutOf(dir).Dir
	if _, err := os.Stat(run); err == nil {
		testhub.Run(run, []string{"-s=" + f.session(m), "close"})
	}
}

// stopTestHub stops a copy's test hub and browser, when its Pi ends.
func (f *Factory) stopTestHub(m *Member) {
	f.tests.mu.Lock()
	h := f.tests.hubs[m.Copy]
	delete(f.tests.hubs, m.Copy)
	f.tests.mu.Unlock()
	if h != nil {
		f.closeBrowser(m, filepath.Dir(h.Dir))
		h.Stop()
	}
}

// stopTestHubs stops every test hub of the team, when it closes.
func (f *Factory) stopTestHubs() {
	f.tests.mu.Lock()
	hubs := f.tests.hubs
	f.tests.hubs = map[string]*testhub.Hub{}
	f.tests.mu.Unlock()
	var wg sync.WaitGroup
	for _, h := range hubs {
		wg.Add(1)
		go func() { defer wg.Done(); h.Stop() }()
	}
	wg.Wait()
}

var gitRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,100}$`)

var gitTimeout = 30 * time.Second

// GitView shows git's log, diff or status of the copy's folder, read only.
// The diff and log are against the base the task's branch started from.
func (f *Factory) GitView(copy, action, path, commit string) (string, error) {
	m, dir, err := f.toolMember(copy, "git_view")
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	base := ""
	if c := f.currentConversation(m, ""); c != nil && c.Run != nil {
		base = c.Run.Base
	}
	f.mu.Unlock()
	if path != "" && (strings.HasPrefix(path, "-") || filepath.IsAbs(path) || strings.Contains(path, "..")) {
		return "", errors.New("Give the path relative to your folder, inside it.")
	}
	var args []string
	switch action {
	case "status":
		args = []string{"status", "--short", "--branch"}
	case "log":
		args = []string{"log", "--oneline", "-n", "50"}
		if base != "" {
			args = append(args, base+"..HEAD")
		}
	case "diff", "stat":
		args = []string{"diff"}
		if action == "stat" {
			args = append(args, "--stat")
		}
		if base != "" {
			args = append(args, base+"...HEAD")
		}
	case "show":
		if !gitRef.MatchString(commit) {
			return "", errors.New("Name the commit to show, e.g. a1b2c3d.")
		}
		args = []string{"show", "--stat", "--patch", commit}
	default:
		return "", fmt.Errorf("git_view has no action %q; use log, diff, stat, status or show.", action)
	}
	if path != "" && action != "status" {
		args = append(args, "--", path)
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "-c", "core.quotepath=off"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s failed: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	s := strings.TrimRight(string(out), "\n")
	if s == "" {
		return "(nothing)", nil
	}
	const most = 60000
	if len(s) > most {
		s = s[:most] + "\n… cut here; ask for one path to see the rest."
	}
	if base != "" && (action == "diff" || action == "stat" || action == "log") {
		s = "Against " + base + ":\n" + s
	}
	return s, nil
}

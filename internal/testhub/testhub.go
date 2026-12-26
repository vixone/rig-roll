// Package testhub runs a test copy of rig-roll from a task's worktree, on
// its own free port, with its own data folder and the fake Pi, so a member
// can look at a page change in a browser without touching the owner's hub
// or the owner's data. It also drives that browser through the owner's
// playwright-cli, held to localhost.
package testhub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// Folder is the test hub's folder inside a worktree. It is never committed.
const Folder = ".testhub"

// Layout is where a test hub keeps its files.
type Layout struct {
	Dir     string // <work>/.testhub
	Bin     string // the rig-roll and fake Pi built from the worktree
	Home    string // RIGROLL_HOME of the test hub: its own data folder
	Project string // a scratch project the test hub's one factory works on
	Log     string // what the test hub prints
}

// LayoutOf is the layout of the test hub of a worktree.
func LayoutOf(work string) Layout {
	d := filepath.Join(work, Folder)
	return Layout{Dir: d, Bin: filepath.Join(d, "bin"), Home: filepath.Join(d, "home"), Project: filepath.Join(d, "project"), Log: filepath.Join(d, "serve.log")}
}

// Hub is a running test hub.
type Hub struct {
	Layout
	URL  string // http://127.0.0.1:PORT
	cmd  *exec.Cmd
	done chan struct{}
	mu   sync.Mutex
}

// Timeouts, variables so tests can shorten them.
var (
	buildTimeout = 5 * time.Minute
	startTimeout = 60 * time.Second
	stopTimeout  = 70 * time.Second
)

// IsRigRoll says whether a folder is a checkout of rig-roll.
func IsRigRoll(work string) bool {
	b, err := os.ReadFile(filepath.Join(work, "go.mod"))
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == "module rigroll" {
			return true
		}
	}
	return false
}

// same says whether two paths name the same folder, links resolved.
func same(a, b string) bool {
	clean := func(p string) string {
		p, _ = filepath.Abs(p)
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return clean(a) == clean(b)
}

// env is the environment for the test hub's programs: the hub's own, less
// anything that points at the owner's hub, with the test hub's settings.
func env(extra ...string) []string {
	var out []string
	// worktree.Env drops GIT_DIR and the like, so the scratch project's
	// git init cannot write to the worktree's shared .git/config.
	for _, kv := range worktree.Env() {
		if strings.HasPrefix(kv, "RIGROLL_") || strings.HasPrefix(kv, "FAKEPI_") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...)
}

func run(ctx context.Context, dir string, env []string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return fmt.Errorf("%s %s took too long and was stopped", name, strings.Join(args, " "))
	}
	if err != nil {
		return fmt.Errorf("%s %s failed: %v\n%s", name, strings.Join(args, " "), err, tail(string(out), 4000))
	}
	return nil
}

// Start builds rig-roll and the fake Pi from the worktree work and starts
// the test hub on a free port. ownerHome is the owner's RIGROLL_HOME; the
// test hub refuses to use it.
func Start(work, ownerHome string) (*Hub, error) {
	if !IsRigRoll(work) {
		return nil, fmt.Errorf("The test hub runs rig-roll from a task's worktree, and %s is not a rig-roll checkout.", work)
	}
	l := LayoutOf(work)
	if ownerHome != "" && same(l.Home, ownerHome) {
		return nil, errors.New("The test hub's data folder would be the owner's own; it was not started.")
	}
	for _, d := range []string{l.Bin, l.Home, l.Project} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()
	exe, fake := filepath.Join(l.Bin, "rig-roll"), filepath.Join(l.Bin, "fakepi")
	if err := run(ctx, work, env(), "go", "build", "-o", exe, "."); err != nil {
		return nil, fmt.Errorf("Building rig-roll from the worktree failed, so the test hub did not start: %w", err)
	}
	if err := run(ctx, work, env(), "go", "build", "-o", fake, "./internal/pirun/fakepi"); err != nil {
		return nil, fmt.Errorf("Building the fake Pi failed, so the test hub did not start: %w", err)
	}
	script := filepath.Join(l.Dir, "fakepi.json")
	if err := os.WriteFile(script, fakeScript(), 0o644); err != nil {
		return nil, err
	}
	// A test hub's data need not outlive a power cut, so its saves skip the
	// flush to disk: the seed tasks save often.
	// The test hub never calls Telegram: its phone talks to a stand-in.
	tg, tgClose, err := standIn(l)
	if err != nil {
		return nil, err
	}
	started := false
	defer func() {
		if !started {
			tgClose()
		}
	}()
	henv := env(store.NoSyncEnv+"=1", "RIGROLL_HOME="+l.Home, "RIGROLL_PI="+fake, "FAKEPI_SCRIPT="+script, "RIGROLL_TELEGRAM_API="+tg)
	fresh := false
	if _, err := os.Stat(filepath.Join(l.Project, ".rig-roll")); err != nil {
		fresh = true
		// The first start: a scratch project with one factory on it.
		g := func(args ...string) error {
			return run(ctx, l.Project, henv, "git", append([]string{"-c", "user.name=Test hub", "-c", "user.email=testhub@localhost"}, args...)...)
		}
		os.WriteFile(filepath.Join(l.Project, "README.md"), []byte("A scratch project for rig-roll's test hub.\n"), 0o644)
		if err := g("init", "-q", "-b", "main"); err != nil {
			return nil, err
		}
		if err := g("add", "README.md"); err != nil {
			return nil, err
		}
		if err := g("commit", "-q", "-m", "Start"); err != nil {
			return nil, err
		}
		if err := run(ctx, l.Project, henv, exe, "new", "--project", l.Project, "--from", "starter", "--name", "Test team"); err != nil {
			return nil, fmt.Errorf("The test hub's team could not be made: %w", err)
		}
		if err := writeNotes(l.Project); err != nil {
			return nil, err
		}
	}
	info := filepath.Join(l.Home, "server.json")
	os.Remove(info)
	logf, err := os.OpenFile(l.Log, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, "serve", "--port", "0")
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = l.Project, henv, logf, logf
	if err := cmd.Start(); err != nil {
		logf.Close()
		return nil, err
	}
	h := &Hub{Layout: l, cmd: cmd, done: make(chan struct{})}
	go func() { cmd.Wait(); logf.Close(); tgClose(); close(h.done) }()
	started = true
	deadline := time.Now().Add(startTimeout)
	for time.Now().Before(deadline) {
		select {
		case <-h.done:
			b, _ := os.ReadFile(l.Log)
			return nil, fmt.Errorf("The test hub stopped at once. The end of %s:\n%s", l.Log, tail(string(b), 2000))
		case <-time.After(100 * time.Millisecond):
		}
		var si struct {
			PID  int    `json:"pid"`
			Addr string `json:"addr"`
		}
		b, err := os.ReadFile(info)
		if err != nil || json.Unmarshal(b, &si) != nil || si.PID != cmd.Process.Pid || si.Addr == "" {
			continue
		}
		url := "http://" + si.Addr
		c := http.Client{Timeout: 2 * time.Second}
		if resp, err := c.Get(url + "/api/hub"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				h.URL = url
				if fresh {
					err := seedScalingAt(url)
					if err == nil {
						err = seedTasksAt(url)
					}
					if err == nil {
						err = seedLanesAt(url)
					}
					if err != nil {
						h.Stop()
						return nil, fmt.Errorf("The test hub started but its seed tasks did not get to their lanes, so it was stopped: %w. Start it again to use it with the tasks as they are.", err)
					}
				}
				return h, nil
			}
		}
	}
	h.Stop()
	return nil, fmt.Errorf("The test hub did not answer within %s. See %s.", startTimeout, l.Log)
}

// Alive says whether the test hub still runs.
func (h *Hub) Alive() bool {
	select {
	case <-h.done:
		return false
	default:
		return true
	}
}

// Fake is a test hub with no process behind it, for tests of the tools
// that hold test hubs.
func Fake(url string) *Hub {
	return &Hub{URL: url, done: make(chan struct{})}
}

// Stop stops the test hub as rig-roll stop does: its members end in order.
func (h *Hub) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.Alive() {
		return
	}
	if h.cmd == nil {
		close(h.done)
		return
	}
	h.cmd.Process.Signal(os.Interrupt)
	select {
	case <-h.done:
	case <-time.After(stopTimeout):
		h.cmd.Process.Kill()
		<-h.done
	}
}

// tail is the end of s, at most n bytes.
func tail(s string, n int) string {
	s = strings.TrimRight(s, "\n")
	if len(s) <= n {
		return s
	}
	return "…" + strings.ToValidUTF8(s[len(s)-n:], "")
}

// output cuts a command's output for a member's tool answer.
func output(b []byte) string {
	return tail(string(bytes.TrimSpace(b)), 12000)
}

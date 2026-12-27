// Package update builds rig-roll from its own checkout and swaps the new
// binary in, keeping the one before it, so the page can offer "Build and
// restart".
package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// buildTimeout bounds one build.
const buildTimeout = 10 * time.Minute

// Build is what the running binary was built from.
type Build struct {
	Tag      string `json:"tag,omitempty"`      // the commit's version tag
	Revision string `json:"revision,omitempty"` // the commit, empty when unknown
	Modified bool   `json:"modified,omitempty"` // built with uncommitted changes
	Time     string `json:"time,omitempty"`     // the commit's time
}

// Status is what the page shows about updating.
type Status struct {
	Running Build `json:"running"`
	// Version is the running build in words.
	Version string `json:"version"`
	// ReadyMade says scripts/release.sh built the running program.
	ReadyMade bool   `json:"readyMade,omitempty"`
	Source    string `json:"source,omitempty"` // the checkout rig-roll builds from
	Branch    string `json:"branch,omitempty"`
	Head      string `json:"head,omitempty"`
	// Newer counts the checkout's commits the running binary lacks; -1 when
	// that cannot be told (the running commit is not in the checkout).
	Newer int  `json:"newer"`
	Dirty bool `json:"dirty,omitempty"` // the checkout has uncommitted changes
	// State is idle, building, waiting, failed or restarting.
	State string `json:"state"`
	// Step names, in plain words, what a rebuild is doing now: Building,
	// then the restart's steps (Stopping 3 members, Starting).
	Step   string `json:"step,omitempty"`
	Output string `json:"output,omitempty"` // the end of a failed build's output
	Error  string `json:"error,omitempty"`  // why updating is not possible
}

// Updater builds and swaps the binary.
type Updater struct {
	exe     string // the running binary
	Source  string // rig-roll's checkout; empty when unknown
	Running Build
	Restart func() // stops the server, which then starts exe again
	// Container says rig-roll runs in its Docker image: without a source
	// there, updating means rebuilding the image.
	Container bool
	// Wait, when set, is asked after a build that worked, before the swap:
	// it returns once a restart cuts nothing, and reports whether to go on.
	Wait func() bool

	mu     sync.Mutex
	state  string
	step   string
	output string
}

// SetStep names the step a restart is on, for the page.
func (u *Updater) SetStep(step string) {
	u.mu.Lock()
	u.step = step
	u.mu.Unlock()
}

// New finds the running build and its checkout. sourceFile is a file of
// package main as the compiler saw it, from runtime.Caller.
func New(exe, sourceFile string, restart func()) *Updater {
	u := &Updater{exe: exe, Restart: restart, Running: Running(), state: "idle"}
	u.Source = sourceDir(sourceFile)
	return u
}

// sourceDir is rig-roll's checkout, the folder of sourceFile (a file of
// package main as the compiler saw it), or "" when that is not rig-roll.
func sourceDir(sourceFile string) string {
	// A binary built with -trimpath (the Docker image) has only a relative
	// path, which says nothing about where the checkout is.
	if sourceFile == "" || !filepath.IsAbs(sourceFile) {
		return ""
	}
	if dir := filepath.Dir(sourceFile); IsRigRoll(dir) {
		return dir
	}
	return ""
}

// SourceFrom is rig-roll's checkout: the folder dir names (RIGROLL_SOURCE)
// when it is set, else what sourceDir finds from sourceFile.
func SourceFrom(dir, sourceFile string) string {
	if dir != "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return ""
		}
		return sourceDir(filepath.Join(abs, "main.go"))
	}
	return sourceDir(sourceFile)
}

// imageUpdate is how rig-roll is updated in its Docker image.
const imageUpdate = "git pull, then docker compose up --build"

// IsRigRoll says whether a folder is a checkout of rig-roll.
func IsRigRoll(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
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

// Busy says whether an Updater in state has a build or a restart under way.
func Busy(state string) bool {
	return state == "building" || state == "waiting" || state == "restarting"
}

// State is idle, building, waiting, failed or restarting.
func (u *Updater) State() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.state
}

// Status reports the running build against the checkout.
func (u *Updater) Status() Status {
	u.mu.Lock()
	st := Status{Running: u.Running, Source: u.Source, State: u.state, Step: u.step, Output: u.output, Newer: -1}
	u.mu.Unlock()
	st.Version, st.ReadyMade = st.Running.Words(), readyMade != ""
	if u.Source == "" && u.Container {
		st.Error = "This container has no rig-roll source to build from. Update by rebuilding the image: " + imageUpdate + "."
		return st
	}
	if u.Source == "" && st.ReadyMade {
		st.Error = "This is a ready-made program, so it has no Rebuild. To update: run git pull in your clone of rig-roll, then scripts/release.sh, run rig-roll stop, put the new program from dist/ in place of " + u.exe + ", and run rig-roll up."
		return st
	}
	if u.Source == "" {
		st.Error = "rig-roll does not know where its source is. Build it once by hand from its checkout: go build -o " + u.exe + " ."
		return st
	}
	if !IsRigRoll(u.Source) {
		st.Error = "rig-roll's checkout is no longer at " + u.Source + "."
		return st
	}
	st.Branch = git(u.Source, "rev-parse", "--abbrev-ref", "HEAD")
	st.Head = git(u.Source, "rev-parse", "HEAD")
	st.Dirty = git(u.Source, "status", "--porcelain", "--untracked-files=no") != ""
	if u.Running.Revision != "" && st.Head != "" {
		if n, err := strconv.Atoi(git(u.Source, "rev-list", "--count", u.Running.Revision+"..HEAD")); err == nil {
			st.Newer = n
		}
	}
	return st
}

func git(dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ErrBusy says a build is already under way.
var ErrBusy = errors.New("rig-roll is already being built.")

// Rebuild builds the checkout in the background. On success it keeps the
// running binary as <exe>.prev, puts the new one in its place and restarts;
// on failure nothing is replaced and Status carries the output.
func (u *Updater) Rebuild() error {
	if u.Source == "" || !IsRigRoll(u.Source) {
		return errors.New(u.Status().Error)
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		return errors.New("Go is not installed, or not on the server's PATH, so rig-roll cannot be built.")
	}
	u.mu.Lock()
	if Busy(u.state) {
		u.mu.Unlock()
		return ErrBusy
	}
	u.state, u.step, u.output = "building", "Building", ""
	u.mu.Unlock()
	go u.build(goBin)
	return nil
}

func (u *Updater) build(goBin string) {
	next := u.exe + ".next"
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, goBin, "build", "-o", next, ".")
	cmd.Dir = u.Source
	start := time.Now()
	out, err := cmd.CombinedOutput()
	if err == nil && u.Wait != nil {
		u.mu.Lock()
		u.state, u.step = "waiting", "Waiting"
		u.mu.Unlock()
		if !u.Wait() {
			os.Remove(next)
			u.mu.Lock()
			u.state, u.step = "idle", ""
			u.mu.Unlock()
			return
		}
	}
	if err == nil {
		err = u.swap(next)
	}
	if err == nil {
		fmt.Println(time.Now().Format(time.RFC3339), "built in", time.Since(start).Round(100*time.Millisecond))
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if err != nil {
		os.Remove(next)
		u.state, u.step = "failed", ""
		u.output = tail(strings.TrimSpace(string(out))+"\n"+err.Error(), 4000)
		return
	}
	u.state, u.step = "restarting", "Stopping"
	if u.Restart != nil {
		go u.Restart()
	}
}

// swap keeps the running binary as .prev and moves next into its place.
func (u *Updater) swap(next string) error {
	if err := copyFile(u.exe, u.exe+".prev"); err != nil {
		return fmt.Errorf("Could not keep the previous binary: %v", err)
	}
	return os.Rename(next, u.exe)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	tmp := to + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	b := []byte(s[len(s)-n:])
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		b = b[i+1:]
	}
	return strings.ToValidUTF8(string(b), "")
}

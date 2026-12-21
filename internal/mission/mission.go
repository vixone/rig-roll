// Package mission is rig-roll's only caller of mx, the owner's mission
// store: the plan and the memory of a project, shared across sessions and
// teams. It finds mx, runs it safely (the binary itself, no shell, a time
// limit, output cut to a size), reads its JSON answers, and says whether a
// team's link to the store is on, or why it is off.
package mission

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The states of a team's link to the mission store: on, or why it is off.
const (
	On      = "on"
	NoMx    = "mx not found"
	NoID    = "no mission set"
	NoTools = "rig-roll's tools are off"
)

var (
	// Timeout bounds one call of mx.
	Timeout = 30 * time.Second
	// MaxOutput is where a command's text answer is cut, in characters.
	MaxOutput = 20000
	// MaxJSON bounds a JSON answer, which cannot be cut and still read.
	MaxJSON = 8 << 20
	// RecheckEvery is how often a link that is off looks for mx again.
	RecheckEvery = 5 * time.Minute
)

// ErrNoMx is the error when mx is in none of the places rig-roll looks.
var ErrNoMx = errors.New("the mx command was not found (looked at MX_BIN, ~/.local/bin/mx and PATH)")

// Find is the path of mx, looked for as mission-stack does: MX_BIN when it
// is set (and then only there), else ~/.local/bin/mx, else PATH. It costs a
// stat or a walk of PATH; it never runs mx.
func Find() (string, error) {
	if bin := os.Getenv("MX_BIN"); bin != "" {
		if runnable(bin) {
			return bin, nil
		}
		return "", ErrNoMx
	}
	if home, err := os.UserHomeDir(); err == nil {
		if p := filepath.Join(home, ".local", "bin", "mx"); runnable(p) {
			return p, nil
		}
	}
	if p, err := exec.LookPath("mx"); err == nil {
		return p, nil
	}
	return "", ErrNoMx
}

func runnable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ValidID says whether s can be a mission id: letters, digits, dots,
// dashes and underscores, starting with a letter or digit, so an id is
// never taken for a flag.
func ValidID(s string) bool { return idRe.MatchString(s) }

func checkID(id string) error {
	if !ValidID(id) {
		return fmt.Errorf("%q is not a mission id; an id has only letters, digits, dots, dashes and underscores, like mission-abcd.", id)
	}
	return nil
}

// Link is a team's link to the mission store. While it is off for want of
// mx it looks again only every RecheckEvery, or at once after Recheck; while
// on it checks mx is still there on every call. The zero Link is ready.
type Link struct {
	mu      sync.Mutex
	off     bool      // mx was not found at the last look
	checked time.Time // when it last looked
}

// State is the link's state for a team: On, or the reason it is off.
// tools says whether the team has rig-roll's tools; id is its mission.
func (l *Link) State(tools bool, id string) string {
	switch {
	case !tools:
		return NoTools
	case id == "":
		return NoID
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.off && time.Since(l.checked) < RecheckEvery {
		return NoMx
	}
	_, err := Find()
	l.off, l.checked = err != nil, time.Now()
	if l.off {
		return NoMx
	}
	return On
}

// Recheck makes the next State look for mx at once: at start, and when the
// team's mission changes.
func (l *Link) Recheck() {
	l.mu.Lock()
	l.off = false
	l.mu.Unlock()
}

// Run runs mx with args in the folder dir: the binary itself, no shell,
// the arguments as a list, stdin as its input (free text goes here, so text
// that starts with "-" is never a flag). The environment passes through,
// MX_DB included. The answer is stdout and stderr together, cut at
// MaxOutput; a call longer than Timeout is stopped.
func Run(ctx context.Context, dir string, args []string, stdin string) (string, error) {
	raw, _, err := run(ctx, dir, args, stdin, true)
	out := string(raw)
	if len(out) > MaxOutput {
		out = out[:MaxOutput] + "\n(cut: the output was longer than " + fmt.Sprint(MaxOutput) + " characters; ask for less, for example with --limit)"
	}
	if err != nil {
		return "", runErr(err, out)
	}
	if strings.TrimSpace(out) == "" {
		out = "(mx printed nothing)"
	}
	return out, nil
}

type timeoutErr struct{}

func (timeoutErr) Error() string { return "timeout" }

// run runs mx; combined puts stderr into the answer, otherwise it is
// returned apart.
func run(ctx context.Context, dir string, args []string, stdin string, combined bool) (out, errOut []byte, err error) {
	bin, err := Find()
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = strings.NewReader(stdin)
	var o, e bytes.Buffer
	cmd.Stdout = &o
	if combined {
		cmd.Stderr = &o
	} else {
		cmd.Stderr = &e
	}
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		err = timeoutErr{}
	}
	return o.Bytes(), e.Bytes(), err
}

// runErr puts a failed call in plain words, with what mx printed.
func runErr(err error, out string) error {
	var ee *exec.ExitError
	switch {
	case errors.As(err, new(timeoutErr)):
		return fmt.Errorf("mx took longer than %s and was stopped.\n%s", Timeout, out)
	case errors.As(err, &ee):
		return fmt.Errorf("mx failed (exit code %d):\n%s", ee.ExitCode(), out)
	}
	return fmt.Errorf("mx could not be run: %v", err)
}

// Note appends text to an issue's notes; Comment adds it as a comment.
// The text goes on stdin.
func Note(ctx context.Context, dir, id, text string) error {
	return write(ctx, dir, "note", id, text)
}

// Comment adds text as a comment on an issue, on stdin.
func Comment(ctx context.Context, dir, id, text string) error {
	return write(ctx, dir, "comment", id, text)
}

func write(ctx context.Context, dir, cmd, id, text string) error {
	if err := checkID(id); err != nil {
		return err
	}
	_, err := Run(ctx, dir, []string{cmd, id, "--stdin"}, text)
	return err
}

// Item is one issue of the store as mx --json gives it; fields rig-roll
// does not use are left out.
type Item struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Type        string   `json:"issue_type"`
	Parent      string   `json:"parent"`
	Labels      []string `json:"labels"`
	Priority    int      `json:"priority"`
	CreatedAt   string   `json:"created_at"`
	ClosedAt    string   `json:"closed_at"`
}

// Show is one issue.
func Show(ctx context.Context, dir, id string) (Item, error) {
	if err := checkID(id); err != nil {
		return Item{}, err
	}
	items, err := runJSON[[]Item](ctx, dir, "show", id, "--json")
	if err != nil {
		return Item{}, err
	}
	if len(items) == 0 {
		return Item{}, fmt.Errorf("mx has no %s.", id)
	}
	return items[0], nil
}

// Children are an issue's direct children.
func Children(ctx context.Context, dir, id string) ([]Item, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	return runJSON[[]Item](ctx, dir, "children", id, "--json")
}

// List lists issues; filters are mx list's own flags, such as "--all" or
// "--type", "epic".
func List(ctx context.Context, dir string, filters ...string) ([]Item, error) {
	return runJSON[[]Item](ctx, dir, append([]string{"list", "--json"}, filters...)...)
}

func runJSON[T any](ctx context.Context, dir string, args ...string) (T, error) {
	var zero T
	out, errOut, err := run(ctx, dir, args, "", false)
	if err != nil {
		return zero, runErr(err, cut(string(out)+string(errOut), MaxOutput))
	}
	if len(out) > MaxJSON {
		return zero, fmt.Errorf("mx %s gave an answer longer than %d bytes; ask for less.", args[0], MaxJSON)
	}
	return parse[T](args[0], out)
}

func parse[T any](cmd string, out []byte) (T, error) {
	var v T
	if err := json.Unmarshal(out, &v); err != nil {
		return v, fmt.Errorf("mx %s gave an answer rig-roll could not read (%v):\n%s", cmd, err, cut(string(out), 500))
	}
	return v, nil
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

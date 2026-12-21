package factory

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// The mission store is the owner's own tool, mx: the plan and the memory of
// a project, shared across sessions. The Lead reads and writes it with the
// tool mx; every other member reads it with mx_read.

// The states of the mission store a team can be in.
const (
	MissionOn      = "on"
	MissionNoMx    = "mx not found"
	MissionNoID    = "no mission set"
	MissionNoTools = "rig-roll's tools are off"
)

// MxReadOnlyText is the refusal a member gets for anything but a read.
const MxReadOnlyText = "Only the Lead writes to the mission store. Put it in your hand-over under 'For the mission store:' and the Lead will record it."

// mxTimeout and mxMaxOutput bound one call of mx.
var (
	mxTimeout   = 30 * time.Second
	mxMaxOutput = 20000
)

// mxReads are the mx commands that only read, with the subcommands that
// only read for the commands that have them (nil: the command itself reads).
var mxReadCmds = map[string][]string{
	"version":   nil,
	"help":      nil,
	"list":      nil,
	"show":      nil,
	"children":  nil,
	"ready":     nil,
	"search":    nil,
	"history":   nil,
	"memories":  nil,
	"recall":    nil,
	"memory":    {"lookup", "check-duplicate", "status"},
	"knowledge": {"get", "resolve"},
}

var missionID = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// missionLocked is the team's mission id and the state of its mission
// store. Call with f.mu held.
func (f *Factory) missionLocked() (id, state string) {
	id = f.st.Config.Mission
	switch {
	case !f.opt.TeamTools:
		return id, MissionNoTools
	case id == "":
		return id, MissionNoID
	}
	if _, err := exec.LookPath("mx"); err != nil {
		return id, MissionNoMx
	}
	return id, MissionOn
}

// Mission is the team's mission id and the state of its mission store.
func (f *Factory) Mission() (id, state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.missionLocked()
}

// mxToolOf is the mission store tool a member gets: "mx" for the Lead,
// "mx_read" for the others, "" when the store is off. Call with f.mu held.
func (f *Factory) mxToolOf(m *Member, state string) string {
	switch {
	case state != MissionOn:
		return ""
	case m.Name == f.def.Foreman:
		return "mx"
	}
	return "mx_read"
}

// MxTool runs mx for a member's tool call. write is the Lead's tool mx,
// which takes any command; mx_read takes only the commands that read.
func (f *Factory) MxTool(member string, args []string, write bool) (string, error) {
	id, state := f.Mission()
	if write && member != f.Lead() {
		return "", errors.New("Only the Lead can use mx. Read the mission store with mx_read.")
	}
	if state != MissionOn {
		return "", fmt.Errorf("The mission store is off for this team (%s).", state)
	}
	if len(args) == 0 {
		return "", fmt.Errorf("Give mx a command, for example [\"show\", %q].", id)
	}
	if !write && !mxReads(args) {
		return "", errors.New(MxReadOnlyText)
	}
	return f.runMx(args)
}

// mxReads says whether a call of mx only reads.
func mxReads(args []string) bool {
	var words []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			words = append(words, a)
			if len(words) == 2 {
				break
			}
		}
	}
	if len(words) == 0 {
		return false
	}
	subs, ok := mxReadCmds[words[0]]
	if !ok {
		return false
	}
	if subs == nil {
		return true
	}
	return len(words) == 2 && contains(subs, words[1])
}

// runMx runs the mx binary itself, with no shell, in the project folder,
// for at most mxTimeout, and returns its output cut at mxMaxOutput.
func (f *Factory) runMx(args []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), mxTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "mx", args...)
	cmd.Dir = f.Project
	cmd.WaitDelay = 2 * time.Second
	raw, err := cmd.CombinedOutput()
	out := string(raw)
	if len(out) > mxMaxOutput {
		out = out[:mxMaxOutput] + "\n(cut: the output was longer than " + fmt.Sprint(mxMaxOutput) + " characters; ask for less, for example with --limit)"
	}
	if ctx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("mx took longer than %s and was stopped.\n%s", mxTimeout, out)
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", fmt.Errorf("mx failed (exit code %d):\n%s", ee.ExitCode(), out)
		}
		return "", fmt.Errorf("mx could not be run: %v", err)
	}
	if strings.TrimSpace(out) == "" {
		out = "(mx printed nothing)"
	}
	return out, nil
}

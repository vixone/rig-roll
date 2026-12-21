package factory

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"rigroll/internal/mission"
)

// The mission store is the owner's own tool, mx: the plan and the memory of
// a project, shared across sessions. The Lead reads and writes it with the
// tool mx; every other member reads it with mx_read.

// The states of the mission store a team can be in (package mission's).
const (
	MissionOn      = mission.On
	MissionNoMx    = mission.NoMx
	MissionNoID    = mission.NoID
	MissionNoTools = mission.NoTools
)

// MxReadOnlyText is the refusal a member gets for anything but a read.
const MxReadOnlyText = "Only the Lead writes to the mission store. Put it in your hand-over under 'For the mission store:' and the Lead will record it."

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

// missionLocked is the team's mission id and the state of its mission
// store. Call with f.mu held.
func (f *Factory) missionLocked() (id, state string) {
	id = f.st.Config.Mission
	return id, f.mx.State(f.opt.TeamTools, id)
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

// runMx runs mx in the project folder (see mission.Run).
func (f *Factory) runMx(args []string) (string, error) {
	return mission.Run(context.Background(), f.Project, args, "")
}

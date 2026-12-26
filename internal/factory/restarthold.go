package factory

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// A restart of rig-roll cuts no running command (T-273). The web server
// builds while the members work, then holds them (internal/web/restartwait.go):
// the extension asks Hold before every tool call and every model call
// (rigroll-tools.ts) and waits there, so each member finishes the command it
// is in and starts no other. The hold has two steps: while running checks
// and merges end, the members go on; no new check or merge starts, and no new
// stage, as in a drain. Once none runs, HoldMembers holds the members.

// restartWaits is what a held copy shows as its status.
const restartWaits = "Waits for rig-roll's restart, goes on by itself"

// openCall is one tool call a member is in. at is when it began, counted its
// work time so far; told says a look showed it to the Lead (longwatch.go).
type openCall struct {
	id, tool, words string
	at              time.Time
	counted         time.Duration
	told            bool
	// end gets, once, whether the Lead's message ended the call (endcmd.go).
	end chan bool
}

// SetHold starts a restart's hold, or ends it and lets the members go on.
func (f *Factory) SetHold(on bool) {
	f.mu.Lock()
	if (f.hold != nil) == on || f.shut {
		f.mu.Unlock()
		return
	}
	if on {
		f.hold = make(chan struct{})
		f.drain = true
		for _, m := range f.members {
			m.mu.Lock()
			m.held = false
			m.mu.Unlock()
		}
		f.scaleLogLine("", "rig-roll restarts soon: no new stage, check or merge starts. Once those running have ended, each member finishes the command it is in and waits.")
		f.saveState()
		f.mu.Unlock()
		f.changed()
		return
	}
	close(f.hold)
	f.hold, f.holdMembers = nil, false
	var freed []*Member
	for _, m := range f.members {
		m.mu.Lock()
		if m.held {
			m.held = false
			freed = append(freed, m)
		}
		m.mu.Unlock()
	}
	f.mu.Unlock()
	for _, m := range freed {
		f.emitMember(m)
	}
	f.SetDrain(false) // parked tasks and merges go on
}

// HoldMembers is the hold's second step: from now on each member waits
// before its next command or model call.
func (f *Factory) HoldMembers() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.holdMembers = f.hold != nil
}

// HoldsMembers says whether that step was taken.
func (f *Factory) HoldsMembers() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.holdMembers
}

// CheckOrMerge says whether a check or a merge runs now.
func (f *Factory) CheckOrMerge() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.checks.Load() > 0 {
		return true
	}
	for _, it := range f.items {
		if it.Merging {
			return true
		}
	}
	return false
}

// heldInfo names the role's copies that wait for the restart, the Lead's
// second session too. Call with f.mu held.
func (f *Factory) heldInfo(info *MemberInfo, r *Role) {
	working := 0
	for _, m := range f.members {
		if m.role != r {
			continue
		}
		m.mu.Lock()
		if m.status == "working" {
			working++
			if m.held {
				info.Held = append(info.Held, m.Copy)
			}
		}
		m.mu.Unlock()
	}
	if len(info.Held) > 0 && len(info.Held) == working {
		info.StatusText = restartWaits
	}
}

// Hold answers a member's question before a command or a model call: "wait"
// while a restart holds it, else "go". A handover note written in idle time
// is not held.
func (f *Factory) Hold(copyName string) string {
	m := f.Member(copyName)
	if m == nil {
		return "go"
	}
	f.mu.Lock()
	on := f.holdMembers
	f.mu.Unlock()
	m.mu.Lock()
	was := m.held
	m.held = on && !m.idleNote
	held := m.held
	m.mu.Unlock()
	if held != was {
		f.emitMember(m) // the page says so
	}
	if held {
		return "wait"
	}
	return "go"
}

func (m *Member) openCall(id, tool string, args map[string]any) {
	words, _ := args["command"].(string)
	if words == "" {
		words = strings.TrimSpace(tool + " " + argsSaid(args))
	}
	words, _, _ = strings.Cut(strings.TrimSpace(words), "\n")
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, openCall{id: id, tool: tool, words: ClipRunes(words, 100), at: longNow(), end: make(chan bool, 1)})
	m.noteStep(memberStep{id: id, words: tool + ": " + ClipRunes(words, 100), open: true})
}

func (m *Member) endCall(id string, byLead bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.endStep(id)
	for i, c := range m.calls {
		if c.id == id {
			c.end <- byLead
			m.calls = append(m.calls[:i:i], m.calls[i+1:]...)
			return
		}
	}
}

// AtWork lists what a restart would cut now: the members that are not held,
// each with the command it is in, the running checks and the merges.
// merging says a merge is among them; a merge is never cut.
func (f *Factory) AtWork() (what []string, merging bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.members {
		m.mu.Lock()
		working, noting, held, call := m.status == "working", m.idleNote, m.held, ""
		if n := len(m.calls); n > 0 {
			call = m.calls[n-1].words
		}
		m.mu.Unlock()
		switch {
		case held || !working && !noting:
		case call != "":
			what = append(what, f.workerLabel(m)+" runs "+call)
		case noting:
			what = append(what, f.workerLabel(m)+" is writing its handover note")
		default:
			what = append(what, f.workerLabel(m)+" is writing a reply")
		}
	}
	if n := f.checks.Load(); n > 0 {
		what = append(what, fmt.Sprintf("%d %s running", n, plural2(int(n), "check is", "checks are")))
	}
	var merges []string
	for id, it := range f.items {
		if it.Merging {
			merges = append(merges, fmt.Sprintf("%s %q is merging", id, it.Title))
		}
	}
	sort.Strings(merges)
	return append(what, merges...), len(merges) > 0
}

// lockCheck takes the check worktree for id's check and counts it as
// running, once no restart holds the team. A check that is part of a merge
// under way gets through: the restart waits for that merge. A held check
// leaves the worktree free meanwhile. It reports false, with nothing taken,
// when the team closes first: the check runs after the restart. It reports
// false too for a review's check c that was dropped while it waited.
func (f *Factory) lockCheck(id string, merge bool, c ...*reviewCheck) bool {
	var drop chan struct{}
	if len(c) > 0 {
		drop = c[0].drop
	}
	for {
		if !f.checkMu.lockOr(merge, drop) {
			return false
		}
		if f.isClosed() {
			f.checkMu.Unlock()
			return false
		}
		f.mu.Lock()
		hold, it := f.hold, f.items[id]
		// Under f.mu, as the drop is: the check is dropped or it runs.
		if !shut(drop) && (hold == nil || it != nil && it.Merging) {
			if len(c) > 0 {
				c[0].taken = true
			}
			f.checks.Add(1)
			f.mu.Unlock()
			return true
		}
		f.mu.Unlock()
		f.checkMu.Unlock()
		select {
		case <-hold:
		case <-drop:
			return false
		case <-f.closed:
			return false
		}
	}
}

// mergeHeld says whether a merge's Yes waits for the restart. Call with
// f.mu held.
func (f *Factory) mergeHeld(it *Item, d *Decision) bool {
	if f.hold == nil || d.Answer != "yes" {
		return false
	}
	it.Summary = drainWait + " the merge runs after it."
	f.saveItem(it)
	return true
}

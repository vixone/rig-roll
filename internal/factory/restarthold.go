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

// SetHold starts a restart's hold, or ends it and lets the members go on. A
// pause (pause.go) keeps them waiting.
func (f *Factory) SetHold(on bool) {
	f.mu.Lock()
	if f.restarting == on || f.shut {
		f.mu.Unlock()
		return
	}
	f.restarting = on
	if on {
		f.openHold()
		f.drain = true
		for _, m := range f.members {
			m.mu.Lock()
			m.held = m.held && f.st.Pause != nil
			m.mu.Unlock()
		}
		f.scaleLogLine("", "rig-roll restarts soon: no new stage, check or merge starts. Once those running have ended, each member finishes the command it is in and waits.")
		f.saveState()
		f.mu.Unlock()
		f.changed()
		return
	}
	f.holdMembers = false
	f.closeHold()
	var freed []*Member
	if f.st.Pause == nil {
		for _, m := range f.members {
			m.mu.Lock()
			if m.held {
				m.held = false
				freed = append(freed, m)
			}
			m.mu.Unlock()
		}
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
	f.holdMembers = f.restarting // a pause opens f.hold too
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

// heldWords is what a held copy says it waits for. Call with f.mu held.
func (f *Factory) heldWords() string {
	if f.st.Pause != nil {
		return heldPaused
	}
	return restartWaits
}

// heldInfo names the role's copies that wait for the restart or the pause,
// the Lead's second session too. Call with f.mu held.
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
		info.StatusText = f.heldWords()
	}
}

// Hold answers a member's question before a command or a model call: "wait"
// while a restart or a pause holds it, else "go". A restart does not hold a
// handover note written in idle time.
func (f *Factory) Hold(copyName string) string {
	m := f.Member(copyName)
	if m == nil {
		return "go"
	}
	f.mu.Lock()
	paused := f.st.Pause != nil && !f.leadAnswers(m)
	on := f.holdMembers
	m.mu.Lock()
	was := m.held
	m.held = on && !m.idleNote || paused
	held := m.held
	m.mu.Unlock()
	if paused {
		f.pauseHeld(m)
	}
	f.mu.Unlock()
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
// running, once no restart or pause holds the team. A check that is part of a
// merge under way gets through: a restart waits for that merge. A held check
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

// mergeHeld says whether a merge's Yes waits for the restart or the pause.
// Call with f.mu held.
func (f *Factory) mergeHeld(it *Item, d *Decision) bool {
	if f.hold == nil || d.Answer != "yes" {
		return false
	}
	it.Summary = drainWait + " the merge runs after it."
	if f.st.Pause != nil {
		it.Summary = pauseWait + " the merge runs after Resume."
	}
	f.saveItem(it)
	return true
}

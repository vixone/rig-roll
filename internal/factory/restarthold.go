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
// is in and starts no other. Running checks and merges end; no new one
// starts. The hold includes the drain: no new stage starts either.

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

// SetHold holds the members for a restart, or lets them go on. A pause
// (pause.go) keeps them waiting.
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
		f.scaleLogLine("", "rig-roll restarts soon: each member finishes the command it is in and waits. No new stage, check or merge starts.")
		f.saveState()
		f.mu.Unlock()
		f.changed()
		return
	}
	f.closeHold()
	f.mu.Unlock()
	f.SetDrain(false) // parked tasks and merges go on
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
	defer f.mu.Unlock()
	paused := f.st.Pause != nil && !f.leadAnswers(m)
	m.mu.Lock()
	m.held = f.restarting && !m.idleNote || paused
	held := m.held
	m.mu.Unlock()
	if paused {
		f.pauseHeld(m)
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
	m.calls = append(m.calls, openCall{id: id, tool: tool, words: clip(words, 100), at: longNow(), end: make(chan bool, 1)})
	m.noteStep(memberStep{id: id, words: tool + ": " + clip(words, 100), open: true})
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

// addCheck counts one more running check, once no restart or pause holds
// the team. It
// reports false when the team closes first: the check runs after the restart.
func (f *Factory) addCheck() bool {
	for {
		f.mu.Lock()
		hold := f.hold
		if hold == nil {
			f.checks.Add(1)
			f.mu.Unlock()
			return true
		}
		f.mu.Unlock()
		select {
		case <-hold:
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

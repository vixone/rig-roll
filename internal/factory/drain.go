package factory

import (
	"errors"
	"fmt"
	"strings"
)

// A rebuild of rig-roll waits until no member works. With a full line that
// never happens on its own, so a rebuild drains the factory first: while
// the drain is on no new stage (and no new task) starts, the stages already
// running finish, and every task parks where it is. The hub rebuilds and
// restarts once all is quiet; the line goes on by itself after the
// restart, or at once when the drain is cancelled.

// drainWait starts the line of a task parked for a rebuild.
const drainWait = "Waiting for the rebuild:"

// drainQueued is the line of a new task held for a rebuild.
const drainQueued = "Queued: " + drainWait + " no new task starts until rig-roll has restarted."

// errDrain is takeMember's answer when the drain began while the task
// waited for a copy: the stage does not start.
var errDrain = errors.New("waiting for the rebuild")

// SetDrain switches the drain on or off. Off, the parked tasks go on.
func (f *Factory) SetDrain(on bool) {
	f.mu.Lock()
	if f.drain == on || f.shut {
		f.mu.Unlock()
		return
	}
	f.drain = on
	if on {
		f.scaleLogLine("", fmt.Sprintf("A rebuild of rig-roll waits: no new stage starts. It waits for %s.", stagesWord(f.drainStages())))
	} else {
		f.scaleLogLine("", "The rebuild no longer waits: the line goes on.")
		for _, it := range f.line() {
			if drainWords(it.Summary) {
				f.goOnWords(it)
			}
		}
	}
	f.free.Broadcast()
	f.saveState()
	f.mu.Unlock()
	f.wakeEngine()
	f.changed()
}

// Draining says whether a rebuild drains the factory now.
func (f *Factory) Draining() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.drain
}

// DrainStages is how many stages still run: copies in a stage, the
// tasks' turns of the Lead, running or waiting, and handover notes
// written in idle time. A rebuild waits for them.
func (f *Factory) DrainStages() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.drainStages()
}

func (f *Factory) drainStages() int {
	n := len(f.busy) + len(f.ending)
	for _, m := range f.members {
		if f.st.Pause != nil && m.isHeld() {
			// It waits for Resume: a rebuild does not wait for it.
			if _, stage := f.busy[m.Copy]; stage {
				n--
			}
			continue
		}
		if m.idleNoting() {
			n++ // a handover note in idle time (idle.go)
		}
	}
	lead := f.member(f.def.Foreman)
	for _, t := range f.st.LeadQueue {
		if t.onCall() && !t.Running {
			// It waits for its command, also the Lead's own stage: a
			// rebuild does not wait for that (calls.go).
			// One a pause holds is already taken off, above.
			if t.Kind == "stage" && lead != nil && f.busy[lead.Copy] == t.Task && !(f.st.Pause != nil && lead.isHeld()) {
				n--
			}
		} else if t.Task != "" && !f.heldTurn(t) {
			n++
		}
	}
	return n
}

// stagesWord says "1 stage" or "3 stages".
func stagesWord(n int) string {
	return fmt.Sprintf("%d %s", n, plural2(n, "stage", "stages"))
}

// parkForDrain parks a task before a stage starts while the drain is on, and
// before any step while the team is paused. It reports whether it did. Call
// with f.mu held.
func (f *Factory) parkForDrain(it *Item) bool {
	if !f.noStarts() {
		return false
	}
	switch it.Run.Step {
	case "merge", "conflict", "goal", "goalsync", "done":
		// rig-roll's own steps go on through a drain: they start no member.
		if f.st.Pause == nil {
			return false
		}
		if it.pending() != nil {
			return true // its card says what it waits for
		}
	}
	if s, _ := askWait(it); s != "" {
		it.Summary = f.named(s) // it waits for an answer, with the drain or without
	} else if f.st.Pause != nil {
		it.Summary = pauseSummary
	} else {
		it.Summary = drainWait + " no new stage starts."
	}
	f.saveItem(it)
	return true
}

// drainWords says whether a task's line says it waits for a rebuild.
func drainWords(s string) bool {
	return strings.HasPrefix(s, drainWait) || s == drainQueued
}

// staleWait says whether a task's line names a wait that is over: the
// rebuild's (no drain is on), or another task's merge that has ended.
// Call with f.mu held.
func (f *Factory) staleWait(it *Item) bool {
	switch s := it.Summary; {
	case strings.HasPrefix(s, pauseWait), strings.HasPrefix(s, "Queued: "+pauseWait):
		return f.st.Pause == nil
	case drainWords(s):
		return !f.drain
	case waitsForMerge(s), strings.HasPrefix(s, togetherPrefix):
		return f.mergeAhead(it) == ""
	}
	return false
}

// goOnWords gives a task whose wait is over the words that are true now:
// "Going on." once it has started, else its place in line. Its lane reason
// follows (refresh). Call with f.mu held.
func (f *Factory) goOnWords(it *Item) {
	if started(it) {
		it.Summary = "Going on."
	} else {
		it.Summary = f.startLine(it)
	}
	f.saveItem(it)
}

// freshenWaits runs at team open. The drain is not saved, so a restart
// begins with it off and nothing else would end the words of a task parked
// for the rebuild; a task that waited for a merge finished before the
// restart reads stale words too. Both get the words that are true now; the
// engine drives them on as soon as a copy is free. Call with f.mu held.
func (f *Factory) freshenWaits() {
	for _, it := range f.line() {
		if f.staleWait(it) {
			f.goOnWords(it)
		}
	}
}

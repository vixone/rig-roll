package factory

import (
	"errors"
	"fmt"
)

// A rebuild of rig-roll waits until no member works. With a full line that
// never happens on its own, so a rebuild drains the factory first: while
// the drain is on no new stage (and no new task) starts, the stages already
// running finish, and every task parks where it is. The hub rebuilds and
// restarts once all is quiet; the line goes on by itself after the
// restart, or at once when the drain is cancelled.

// drainWait starts the line of a task parked for a rebuild.
const drainWait = "Waiting for the rebuild:"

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
		for _, id := range f.st.Queue {
			it := f.items[id]
			if it == nil || it.Run == nil {
				continue
			}
			if s := it.Summary; len(s) >= len(drainWait) && s[:len(drainWait)] == drainWait || s == "Queued: "+drainWait+" no new task starts until rig-roll has restarted." {
				if started(it) {
					it.Summary = "Going on."
				} else if it.Summary = f.queuedText(); it.Summary == "" {
					it.Summary = "Starting."
				}
				f.saveItem(it)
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
		if m.idleNoting() {
			n++ // a handover note in idle time (idle.go)
		}
	}
	for _, t := range f.st.LeadQueue {
		if t.Task != "" {
			n++
		}
	}
	return n
}

// stagesWord says "1 stage" or "3 stages".
func stagesWord(n int) string {
	return fmt.Sprintf("%d %s", n, plural2(n, "stage", "stages"))
}

// parkForDrain parks a task before a stage starts while the drain is on.
// It reports whether it did. Call with f.mu held.
func (f *Factory) parkForDrain(it *Item) bool {
	if !f.drain {
		return false
	}
	switch it.Run.Step {
	case "merge", "conflict", "done":
		// rig-roll's own steps go on: they start no member.
		return false
	}
	it.Summary = drainWait + " no new stage starts."
	f.saveItem(it)
	return true
}

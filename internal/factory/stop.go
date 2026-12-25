package factory

import (
	"errors"
	"fmt"
	"strings"
)

// A task is stopped by hand, by the owner or the Lead: its member's turn
// ends, it leaves the line, its open cards are closed unanswered, and the
// next task starts. Nothing is merged and the branch is kept, so Reopen (or
// a message about it) goes on from the stage it stopped at.

// stoppable says whether a task can be stopped: a task whose run is not
// finished. One in the Backlog has nothing to stop: it is closed. The
// caller holds f.mu.
func stoppable(it *Item) bool {
	return it.Kind == "conversation" && it.Run != nil && it.Run.Step != "done" && it.State != "done" && !inBacklog(it)
}

// stoppedByHand says whether the owner or the Lead stopped this task. The
// engine checks it after every wait, so it does not undo the stop. The
// caller holds f.mu.
func stoppedByHand(it *Item) bool {
	return isTask(it) && it.Lane == LaneStopped && it.Ended == EndStopped && it.Run.Step != "done"
}

// where names the point a run goes on from, in plain words.
func where(r *Run) string {
	if r.Stage != "" {
		return r.Stage
	}
	return "the start"
}

// activeOf says whether a task is running or waits in line, which is when
// it can be stopped from the page. The caller
// holds f.mu.
func (f *Factory) activeOf(it *Item) string {
	if it.Kind != "conversation" {
		return ""
	}
	if f.isActive(it.ID) {
		return "running"
	}
	if f.inLine(it) || released(it) && it.Lane == LaneBlocked { // a goal at work through its pieces
		return "queued"
	}
	return ""
}

// stopTask stops a task. who is "you" or "the Lead".
func (f *Factory) stopTask(id, who, reason string) error {
	f.mu.Lock()
	it := f.items[id]
	if it == nil || it.Kind != "conversation" {
		err := f.noItem("task", id)
		f.mu.Unlock()
		return err
	}
	if !stoppable(it) {
		f.mu.Unlock()
		return fmt.Errorf("%s is already finished.", id)
	}
	r := it.Run
	r.noAsk()
	for _, d := range it.Decisions {
		if d.Answer == "" && !d.Withdrawn {
			d.Withdrawn = true
		}
	}
	f.park(it, LaneStopped, EndStopped)
	said := "Stopped by " + who
	if reason = strings.TrimRight(strings.TrimSpace(reason), "."); reason != "" {
		said += ": " + reason
	}
	said += "."
	it.Summary = said
	kept := "Nothing was merged."
	if it.Branch != "" {
		kept += " The work so far stays on the branch " + it.Branch + "."
	}
	kept += " Reopen it, or send a message about " + id + ", to go on from " + where(r) + "."
	goal := released(it)
	if goal {
		kept = "Its unfinished pieces stop too; their work stays on their branches. Continue it to go on with them."
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: said + " " + kept, At: now()})
	// The member working a stage for this task now ends its turn. The Lead
	// is shared by every task, so its turn is not cut: the run stops once
	// its answer is in.
	var m *Member
	if f.isActive(id) {
		if m = f.holder(id); m != nil {
			// The copy no longer holds the task; it is not given out
			// again until its turn has ended.
			f.ending[m.Copy] = id
		}
		f.releaseTask(id)
		if wi := f.items[r.WorkItem]; r.Step == "work" && wi != nil && wi.State != "done" {
			wi.Summary = "Stopped."
			f.saveItem(wi)
		}
	} else {
		if m = f.holder(id); m != nil {
			f.ending[m.Copy] = id
		}
		f.releaseTask(id)
		// No one works there: the task's own folder goes, as on a close.
		// Uncommitted changes are saved on the branch, and Reopen makes
		// the folder again from it.
		f.dropWork(it)
	}
	// Its turns waiting for the Lead go; one the Lead is on now finishes.
	f.dropLeadTurns(id, false)
	// A task waiting in line for a member stops waiting.
	f.free.Broadcast()
	f.saveItem(it)
	f.saveState()
	lead := f.def.Foreman
	f.mu.Unlock()
	f.emit(Event{Kind: "note", Member: lead, Text: said[:len(said)-1] + " (" + id + ")."})
	if m != nil {
		if who == "you" {
			m.stop()
		} else {
			// The Lead may be stopping its own turn: let its tool call
			// answer first.
			go m.stop()
		}
	}
	if goal {
		f.stopPieces(id, who)
	}
	f.wakeEngine()
	return nil
}

// reopen takes a stopped task on at the stage it stopped at. note is passed
// on to the next prompt. The caller holds f.mu and saves.
func (f *Factory) reopen(it *Item, note string) {
	if note != "" {
		it.Run.Notes = append(it.Run.Notes, note)
	}
	f.resume(it)
}

// StopTask lets the Lead stop a task.
func (f *Factory) StopTask(member, id, reason string) (string, error) {
	if member != f.def.Foreman {
		return "", errors.New("Only the Lead can stop tasks.")
	}
	id = strings.TrimSpace(id)
	f.mu.Lock()
	it, none := f.items[id], f.noItem("task", id)
	f.mu.Unlock()
	if it == nil {
		return "", none
	}
	if it.Kind != "conversation" {
		return "", fmt.Errorf("%s is a piece of work, not a task. Stop the task it belongs to.", id)
	}
	f.mu.Lock()
	if !stoppable(it) && it.State != "done" && !f.isActive(id) {
		// Open, but there is no run to stop: a stuck task. The Lead may
		// close it; it still cannot merge.
		if err := f.ownersInBacklog(it); err != nil {
			f.mu.Unlock()
			return "", err
		}
		f.closeTask(it, "the Lead", reason)
		f.mu.Unlock()
		f.emit(Event{Kind: "note", Member: f.def.Foreman, Text: "The Lead closed " + id + "."})
		f.wakeEngine()
		f.changed()
		return "Closed " + id + ". Nothing was merged; its branch is kept. The owner sees your reason.", nil
	}
	f.mu.Unlock()
	if err := f.stopTask(id, "the Lead", reason); err != nil {
		return "", err
	}
	return "Stopped " + id + ". Its branch is kept.", nil
}

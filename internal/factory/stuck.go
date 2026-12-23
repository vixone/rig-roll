package factory

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// A stuck task is open, yet nothing will ever run it: it is not running,
// not in line, not stopped with a Continue button and not waiting on a
// card. They came about from the old Reopen, which set a finished task open
// without putting it in line; from a task whose card went without the task
// moving on; and from state that does not agree with itself (a closed run
// on an open task, a waiting task with no card). Reopen now always puts a
// task back in line, and on start rig-roll mends what it can and marks the
// rest "Not in line. Run it or close it." for the owner's Run it and Close
// buttons, and for the Lead's task_list and task_stop.

// stuckText is the summary of a stuck task.
const stuckText = "Not in line. Run it or close it."

// stuckOf says whether a task is stuck. The caller holds f.mu.
func (f *Factory) stuckOf(it *Item) bool {
	if it.Kind != "conversation" || it.State == "done" || f.isActive(it.ID) || it.pending() != nil {
		return false
	}
	if r := it.Run; r != nil && r.Step != "done" {
		switch r.Paused {
		case "stopped", "declined":
			return false // it has its Continue button
		case "blocked":
			return false // it waits for the tasks it needs
		case "backlog":
			return false // it waits for someone to move it to Waiting
		case "":
			if inList(f.st.Queue, it.ID) {
				return false
			}
		}
	}
	return true
}

// sweepStuck mends stuck tasks on start, and marks those it cannot mend.
// Call with f.mu held, after resumeRuns.
func (f *Factory) sweepStuck() {
	var ids []string
	for id, it := range f.items {
		if it.Kind == "conversation" && it.State != "done" {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return idNum(ids[i]) < idNum(ids[j]) })
	for _, id := range ids {
		it := f.items[id]
		changed := false
		if it.State == "waiting" && it.pending() == nil {
			// Its card was answered or closed: it waits on no one.
			it.State = "open"
			changed = true
		}
		if r := it.Run; r != nil && r.Step != "done" && r.Paused == "decision" && it.pending() == nil {
			// Its card is gone and the run never went on: it goes on now.
			f.carryOn(it)
			changed = true
		}
		if f.stuckOf(it) && it.Summary != stuckText {
			it.Summary = stuckText
			text := it.ID + " is open, but it is not in line and nothing will run it. Press Run it to put it back in line, or Close to end it."
			if it.Lane == LaneDone {
				// Its run is finished, and Done is final (T-100).
				text = it.ID + " is open, but it is not in line and its run is finished. Press Close to end it; more work is a new task."
			}
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", At: now(), Text: text})
			changed = true
		}
		if changed {
			f.saveItem(it)
		}
	}
}

// restartRun sends a finished task round the blueprint again from the
// Lead, with notes for its next prompt. The caller holds f.mu and saves.
func (f *Factory) restartRun(it *Item, notes ...string) {
	r := it.Run
	if it.Ended == EndMerged {
		// Its work is in the owner's branch: a new run on a new branch.
		f.freshStart(it, strings.Join(append([]string{"This task was reopened after its merge."}, notes...), "\n"))
		return
	}
	report := lastFrom(it, f.def.Foreman)
	r.Notes = append(r.Notes, "This task was finished earlier. The Lead's report then:\n"+report)
	r.Notes = append(r.Notes, notes...)
	r.Step, r.Stage, r.Gate, r.WorkItem, r.Paused = "restart", "", 0, "", ""
	it.Result, it.MergeCommit, it.Ended = nil, "", "" // a new record when it ends again
	r.Visits = map[string]int{}
	r.noAsk()
	it.State = "open"
	f.st.Config.StoppedOn = ""
	f.enqueue(it.ID)
}

// backInLine puts a finished or stuck task back in line: the owner's Reopen
// and Run it. A run that ended starts again from the Lead; one that stopped
// part way goes on where it stopped. The caller holds f.mu; it saves.
func (f *Factory) backInLine(it *Item, how string) error {
	r := it.Run
	if it.Lane == LaneDone {
		return errDone(it.ID)
	}
	if r == nil {
		return fmt.Errorf("%s has nothing to run. Close it.", it.ID)
	}
	if r.Step == "done" {
		f.restartRun(it, "The owner reopened this task. Go on from what was done before.")
	} else {
		f.reopen(it, "The owner stopped this task earlier and has now reopened it. Go on from where the work stopped; what was done before is on the branch.")
	}
	it.Ended = ""
	if it.pending() != nil {
		it.State = "waiting"
	}
	it.Summary = how + " Back in the queue."
	at := "the start"
	if r.Step != "restart" {
		at = where(r)
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: how + " " + it.ID + " is back in the queue and goes on at " + at + ".", At: now()})
	f.saveItem(it)
	f.saveState()
	return nil
}

// closeTask ends a task that is not running: the Lead's task_stop on a
// stuck task. Nothing is merged; the branch is kept. The caller holds f.mu.
func (f *Factory) closeTask(it *Item, who, reason string) {
	f.dequeue(it.ID)
	it.State, it.Ended = "done", EndClosed
	if it.Run != nil {
		it.Run.Paused = "closed"
		it.Run.noAsk()
	}
	for _, d := range it.Decisions {
		if d.Answer == "" && !d.Withdrawn {
			d.Withdrawn = true
		}
	}
	said := "Closed by " + who
	if reason = strings.TrimRight(strings.TrimSpace(reason), "."); reason != "" {
		said += ": " + reason
	}
	said += "."
	it.Summary = said
	kept := "Nothing was merged."
	if it.Branch != "" {
		kept += " The branch " + it.Branch + " is kept."
	}
	if it.Lane != LaneBacklog { // from there it goes to Done, which is final
		kept += " Reopen it to put it back in line."
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: said + " " + kept, At: now()})
	f.dropWork(it)
	f.dropLeadTurns(it.ID, true)
	f.free.Broadcast()
	f.saveItem(it)
	f.saveState()
}

// notInLine lists the open tasks that are neither running nor in line, for
// the Lead's task_list. The caller holds f.mu.
func (f *Factory) notInLine() []string {
	var ids []string
	for id, it := range f.items {
		if it.Kind != "conversation" || it.State == "done" || f.isActive(id) || inBacklog(it) {
			continue
		}
		if inList(f.st.Queue, id) && !f.stuckOf(it) {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return idNum(ids[i]) < idNum(ids[j]) })
	var out []string
	for _, id := range ids {
		it := f.items[id]
		why := "waiting on a card"
		switch {
		case f.stuckOf(it):
			why = "stuck: nothing will run it. Close it with task_stop, or tell the owner to press Run it"
		case it.Run != nil && (it.Run.Paused == "stopped" || it.Run.Paused == "declined"):
			why = "stopped: needs the owner's Continue"
		}
		out = append(out, fmt.Sprintf("%s %q (%s)", id, it.Title, why))
	}
	return out
}

// openCard is one card that waits on someone.
type openCard struct {
	item *Item
	d    *Decision
}

// openCards lists every open card, on tasks and on team items, done or not,
// oldest first. The caller holds f.mu.
func (f *Factory) openCards() []openCard {
	var out []openCard
	for _, it := range f.items {
		for _, d := range it.Decisions {
			if d.Answer == "" && !d.Withdrawn {
				out = append(out, openCard{it, d})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return idNum(out[i].d.ID) < idNum(out[j].d.ID) })
	return out
}

// cardsList is the open cards for the Lead's task_list, with who each
// waits on. The caller holds f.mu.
func (f *Factory) cardsList() []string {
	var out []string
	for _, c := range f.openCards() {
		on := "waits on the owner; you may answer it with team_card"
		switch {
		case c.d.To == "lead" && c.d.Kind == "ask":
			on = "waits on you: answer it with card_answer"
		case c.d.To == "lead":
			on = "waits on you: settle it with team_card, or pass it to the owner with a reason"
		case c.d.Passed:
			on = "you handed it to the owner: " + c.d.Reason
		case c.d.Kind == "approve":
			on = "waits on the owner's own Yes to something you asked; do not answer it"
		case c.d.Kind == "retro":
			on = "a proposal of your retro; only the owner answers it"
		}
		out = append(out, fmt.Sprintf("%s on %s %q: %s (%s)", c.d.ID, c.item.ID, c.item.Title, c.d.Question, on))
	}
	return out
}

// leadCardsLine names the cards that wait on the owner and the Lead has not
// been told of; it marks them told. It goes at the start of the Lead's next
// turn, so the Lead never says nothing waits while the page shows a card.
// A card the Lead holds, or may answer in auto mode, is left out: it comes
// to the Lead as a turn of its own (cardturn.go). Only cards the Lead may
// not answer, and cards it handed on, are named. Call with f.mu held.
func (f *Factory) leadCardsLine() string {
	open := map[string]bool{}
	var names []string
	for _, c := range f.openCards() {
		open[c.d.ID] = true
		if c.d.To != "" || f.st.Told[c.d.ID] || f.leadSettles(c.d) {
			continue
		}
		if f.st.Told == nil {
			f.st.Told = map[string]bool{}
		}
		f.st.Told[c.d.ID] = true
		names = append(names, fmt.Sprintf("%s %q (%s)", c.item.ID, c.item.Title, c.d.ID))
	}
	for id := range f.st.Told {
		if !open[id] {
			delete(f.st.Told, id) // answered or closed: no need to remember
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "Waiting on the owner, not on you: " + strings.Join(names, ", ") + ". Until the owner answers, do not say that nothing is waiting."
}

// errNothingToRun is Continue's answer on a task that has nothing to go on
// with.
func errNothingToRun(id string) error {
	return errors.New(id + " has not stopped, so there is nothing to continue.")
}

// leadSettles says whether an open card waiting on the owner is the Lead's
// to settle in auto mode: one it may answer and has not handed on. Call
// with f.mu held.
func (f *Factory) leadSettles(d *Decision) bool {
	if !f.st.Config.Auto || d.Passed {
		return false
	}
	return !ownerKeeps(d.Kind) && f.leadMayAnswer(d, "no", true) == nil
}

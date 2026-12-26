package factory

import (
	"fmt"
	"time"

	"rigroll/internal/ofs"
)

// The check of a commit under review runs beside the review (T-200). The
// Reviewer's verdict is held until the check has a result; a failed check
// stops the turn and gives the review again with that result. "changes
// needed" does not wait for a check that has not got the check folder: that
// one is dropped (T-375).

// reviewCheck is one such check, from its wait for the check folder on.
type reviewCheck struct {
	commit, command string
	done            chan struct{} // closed when it ended
	drop            chan struct{} // closed when it is not to run
	taken           bool          // it has the folder; under f.mu
}

func (c *reviewCheck) over() bool { return shut(c.done) }

// shut says whether ch is closed; a nil one is not.
func shut(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// sendsBack says whether a review's reply sends the work back to be changed,
// so no check of this commit is waited for in line. A review that may answer
// old criteria is given again, so it does not.
func sendsBack(r *Run, kind, reply string) bool {
	return kind == "review" && verdict(reply) == "changes needed" && (r.Conflict != nil || !staleVerdict(r, reply))
}

// dropReviewCheck takes a check that still waits out of the line: its
// goroutine ends without running it. Call with f.mu held.
func (f *Factory) dropReviewCheck(id string, c *reviewCheck) {
	close(c.drop)
	delete(f.reviewChecks, id) // the next review starts a new one
	f.checkMu.wake()
}

// noteReview notes the commit a new review is of; a result for another
// commit goes. Without a check command nothing changes. Call with f.mu held.
func (f *Factory) noteReview(it *Item, head string) {
	command := f.st.Config.Check
	if command == "" {
		head = ""
	} else if c := it.Check; c != nil && (c.Commit != head || c.Command != command) {
		it.Check = nil
		f.saveItem(it)
	}
	it.Run.ReviewCommit = head
}

// unchecked says whether the commit under review has no result yet. Call
// with f.mu held.
func (f *Factory) unchecked(it *Item) bool {
	command, commit, c := f.st.Config.Check, it.Run.ReviewCommit, it.Check
	return command != "" && commit != "" && (c == nil || c.Commit != commit || c.Command != command)
}

// reviewVoid says whether the check failed after the review's brief said it
// was not done: what the Reviewer says to that brief does not count.
func (it *Item) reviewVoid() bool {
	r, c := it.Run, it.Check
	return r.BriefPending && c != nil && !c.OK && c.Commit == r.ReviewCommit
}

// reviewCheckOf is the check of the commit under review that waits or runs,
// started now when none does; nil when the result is there. Call with f.mu
// held.
func (f *Factory) reviewCheckOf(it *Item) *reviewCheck {
	if !f.unchecked(it) {
		return nil
	}
	id, commit, command := it.ID, it.Run.ReviewCommit, f.st.Config.Check
	if c := f.reviewChecks[id]; c != nil && !c.over() && c.commit == commit && c.command == command {
		// One that waited through a move of the task is still its check:
		// the page says so again (atwork.go).
		if m := f.underCheck[id]; m != nil && m.gens[id] != it.Gen {
			m.gens[id] = it.Gen
			f.tellItem(it)
		}
		return c
	}
	c := &reviewCheck{commit: commit, command: command, done: make(chan struct{}), drop: make(chan struct{})}
	if f.reviewChecks == nil {
		f.reviewChecks = map[string]*reviewCheck{}
	}
	f.reviewChecks[id] = c
	f.checkJobs.Add(1) // a rebuild waits for it (selfupdate.go)
	started := f.job(func() {
		r := f.runCheck(id, command, commit, false, c)
		f.mu.Lock()
		// r is nil when a restart or a move stopped the check, or a
		// "changes needed" dropped it.
		if it := f.items[id]; r != nil && it != nil && it.Run != nil && it.Run.ReviewCommit == commit {
			it.Check = r
			f.saveItem(it)
		}
		f.checkJobs.Add(-1)
		close(c.done)
		f.free.Broadcast()
		f.mu.Unlock()
		f.changed()
	})
	if !started {
		f.checkJobs.Add(-1)
		close(c.done)
	}
	return c
}

// stopOnFailedCheck stops m's turn on a task when the check its brief waits
// for fails, so the review does not go on for nothing. The returned call
// ends the watch, once the turn is over. Call both without f.mu.
func (f *Factory) stopOnFailedCheck(id string, m *Member) (end func()) {
	f.mu.Lock()
	it, c := f.items[id], f.reviewChecks[id]
	pending := it != nil && it.Run != nil && it.Run.BriefPending
	f.mu.Unlock()
	if !pending || c == nil {
		return func() {}
	}
	over, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		select {
		case <-c.done:
		case <-over:
			return
		}
		f.mu.Lock()
		failed := it.reviewVoid()
		note := ""
		if r := it.Check; r != nil && r.OK && r.Commit == c.commit {
			note = r.Note
		}
		f.mu.Unlock()
		if note != "" {
			m.tellNote(note, over)
		}
		for failed {
			// Again until the turn ends: a stop sent before the brief
			// reaches Pi does nothing.
			m.stop()
			select {
			case <-over:
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	}()
	return func() { close(over); <-ended }
}

// holdVerdict keeps a task whose review is done until the commit under
// review has its check's result. With back, the review sends the work back,
// so a check that still waits for its turn is dropped instead. It reports
// false when the wait ended another way: the factory closes, or the task was
// stopped or moved. Call with f.mu held; it is held again on return.
func (f *Factory) holdVerdict(it *Item, back bool) bool {
	g := it.Gen
	for {
		if f.isClosed() {
			return false // the review runs again after the restart
		}
		if stoppedByHand(it) || f.moved(it, g, "review verdict") {
			it.Run.Fresh = false
			it.Run.noAsk()
			f.saveItem(it)
			return false
		}
		c := f.reviewCheckOf(it)
		if c == nil {
			return true
		}
		if back && !c.taken {
			f.dropReviewCheck(it.ID, c)
			it.Run.BriefPending = false // nothing is left to fail this review
			return true
		}
		if s := "Reviewed; rig-roll's check still runs."; it.Summary != s {
			it.Summary = s
			f.saveItem(it)
		}
		for !c.over() && !f.isClosed() && !stoppedByHand(it) && it.Gen == g {
			f.free.Wait()
		}
	}
}

// voidReview drops a review whose check failed meanwhile: nothing of it is
// recorded, and the same visit of the stage goes on with the result. notes
// are what the dropped review's brief was told, for the next one. Call with
// f.mu held.
func (f *Factory) voidReview(it *Item, stage *ofs.Stage, who string, notes []string) {
	r := it.Run
	r.Visits[stage.Name]--
	r.Fresh = false
	r.noAsk()
	r.BriefPending = true // still reviewVoid: the next step keeps the commit
	r.Notes = append(notes, r.Notes...)
	it.Summary = "rig-roll's check failed. The review starts again with its result."
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("rig-roll's check failed on commit %s while %s reviewed it, so that review does not count. It starts again with the check's result.", short(r.ReviewCommit), f.memberName(who)), At: now()})
	f.saveItem(it)
}

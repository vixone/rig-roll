package factory

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"rigroll/internal/ofs"
)

// The check of a commit under review runs beside the review (T-200). The
// Reviewer's verdict is held until the check has a result; a failed check
// stops the turn and gives the review again with that result. Neither
// "changes needed" (T-375) nor "ready" (T-376) waits for a check that has
// not got the check folder: that one is dropped, and after "ready" the
// commit is checked before its merge.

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

// dropsOn is the verdict of a review's reply that waits for no check still
// in line, else "": "changes needed" sends the work back, and "ready" goes on
// to the check before the merge. A review that may answer old criteria is
// given again, so it drops nothing. Call with f.mu held.
func (f *Factory) dropsOn(it *Item, kind, reply string) string {
	v := verdict(reply)
	if kind != "review" || it.Run.Conflict == nil && staleVerdict(it.Run, reply) || v == "ready" && !f.checkedAtMerge(it) {
		return ""
	}
	return v
}

// dropReviewCheck takes a check that still waits out of the line: its
// goroutine ends without running it. Call with f.mu held.
func (f *Factory) dropReviewCheck(id string, c *reviewCheck) {
	close(c.drop)
	delete(f.reviewChecks, id) // the next review starts a new one
	f.checkMu.wake()
}

// checkedAtMerge says whether a task's own merge step can check it: a goal
// and its pieces merge by their own road, and a task another team handed over
// is only handed back there. Call with f.mu held.
func (f *Factory) checkedAtMerge(it *Item) bool {
	return !f.onGoalRoad(it) && !handedIn(it)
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
	it.Run.ReviewCommit, it.Run.Unchecked = head, false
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
// review has its check's result. With a verdict from dropsOn, a check that
// still waits for its turn is dropped instead. It reports false when the wait
// ended another way: the factory closes, or the task was stopped or moved.
// Call with f.mu held; it is held again on return.
func (f *Factory) holdVerdict(it *Item, drop string) bool {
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
		if drop != "" && !c.taken {
			f.dropReviewCheck(it.ID, c)
			it.Run.BriefPending = false // nothing is left to fail this review
			it.Run.Unchecked = drop == "ready"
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

// backUnchecked sends a task that came to the merge without a result
// (T-376) and failed its check there back to its Builder. Call with f.mu
// held; the caller saves.
func (f *Factory) backUnchecked(it *Item, impl *ofs.Stage, check *CheckResult) {
	r := it.Run
	if r.Conflict != nil {
		r.dropConflict()
	}
	r.Notes = append(r.Notes, "rig-roll's check before the merge card failed on your branch. Fix what fails and commit.\n\n"+f.failedCheckWords(it.ID, check))
	r.clearMarks() // the code will change
	r.Lacked, r.Unchecked = nil, false
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("The check failed before the merge. Sending it back to %s. Nothing was changed in your checkout.", f.heldName(it, impl)), At: now()})
	f.advance(it, "work", impl.Name)
	it.Summary = "Fixing a check that failed before the merge."
}

// failedCheckWords tells a Builder how a check failed: the command, the exit
// code, where all of its output is and how it ends.
func (f *Factory) failedCheckWords(id string, check *CheckResult) string {
	tail := check.Output
	if len(tail) > 2000 {
		tail = "…" + tail[len(tail)-2000:]
	}
	how := fmt.Sprintf("exited with %d", check.Code)
	if check.Error != "" {
		how = "was stopped: " + strings.TrimSuffix(check.Error, ".")
	}
	return fmt.Sprintf("The check `%s` %s. All of its output is in %s. It ends:\n\n%s", check.Command, how, filepath.Join(f.convDir(id), "check.txt"), tail)
}

// tookTooLong starts the error of a check stopped at CheckTimeout (flaky.go).
const tookTooLong = "The check took longer than "

// checkRan says whether the command itself failed or ran out of time; a
// check that could not be checked out or started says nothing of the code.
func checkRan(c *CheckResult) bool {
	return c.Error == "" || strings.HasPrefix(c.Error, tookTooLong)
}

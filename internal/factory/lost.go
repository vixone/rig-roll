package factory

// A save or a commit that failed is told on the task, and nothing goes on
// without the work.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"rigroll/internal/worktree"
)

// commitLoose commits what the team left uncommitted in work. A folder that
// is gone has nothing left in it.
func commitLoose(work, id, title string) error {
	if _, err := os.Stat(work); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := worktree.CommitAll(work, fmt.Sprintf("%s: %s (changes the team left uncommitted)", id, title)); err != nil {
		return fmt.Errorf("rig-roll could not commit the work left in this task's folder, so it went no further: %w", err)
	}
	return nil
}

// runStopped stops a task whose run met an error; a goal's piece goes to the
// Lead instead. Call with f.mu held.
func (f *Factory) runStopped(it *Item, err error) {
	if err == errClosed || !isSignIn(err) && f.pieceTrouble(it, "its run stopped: "+err.Error()) {
		return
	}
	f.park(it, LaneStopped, "")
	it.Failed = true
	it.Summary = "Stopped: " + err.Error()
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "The run stopped: " + err.Error() + " Press Continue to go on, or send a message about this task.", At: now()})
	f.saveItem(it)
}

// lostTogether follows a shared check that did not run because work in lost
// could not be committed: those tasks stop, and the others each wait for
// their turn again. It says whether the step of it goes on. still says
// whether a task still waits for the shared check. Call with f.mu held.
func (f *Factory) lostTogether(it *Item, all []*Item, lost map[string]error, still func(*Item) bool) (goOn bool) {
	if f.isClosed() {
		return false // a restart: the shared check runs again
	}
	defer f.wakeEngine()
	goOn = lost[it.ID] == nil && still(it)
	for _, x := range all {
		if !still(x) {
			continue
		}
		if err := lost[x.ID]; err != nil {
			f.runStopped(x, err)
			continue
		}
		x.Run.Together = nil
		if x != it {
			x.Summary = mergeWait(it.ID)
		}
		f.saveItem(x)
	}
	return goOn
}

// recheckBranch is checkBranch for a second check, which has no run to stop:
// a commit that failed is the check's result, so that an open merge card says
// why, and the task says it too.
func (f *Factory) recheckBranch(id string) *CheckResult {
	r, err := f.checkBranch(id, true)
	if err == nil {
		return r
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if it := f.items[id]; it != nil {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "The check did not run. " + sentence(err.Error()), At: now()})
	}
	return &CheckResult{Command: f.st.Config.Check, At: now(), Code: -1, Error: err.Error()}
}

// notWritten tells on the task that a file the team works to could not be
// written. Call with f.mu held; the caller saves the item.
func (f *Factory) notWritten(it *Item, path string, err error) {
	text := fmt.Sprintf("rig-roll could not write %s: %s If a file of that name is there, it is old.", path, sentence(err.Error()))
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
	f.emit(Event{Kind: "error", Text: it.ID + ": " + text})
}

package factory

import (
	"fmt"
	"os"
	"path/filepath"

	"rigroll/internal/ofs"
	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// The check a task passes right before its merge card runs on code that holds
// its base (the branch it merges into) as it was when rig-roll queued that
// check: the base is merged into the task's branch first, whichever files it
// changed (syncBase "merge", clash.go). Run.Lacked remembers that merge, so a
// failure that came only with it goes back to the Builder.

// Lacked is a base merged into a task at the merge step: the branch's head
// before and after, and whether the task's check passed on Before.
type Lacked struct {
	Before string `json:"before"`
	Merged string `json:"merged"`
	Passed bool   `json:"passed,omitempty"`
}

// tookBase records a clean merge of the base, at the merge step, into the
// task's branch that was at before. Call with f.mu held; the caller saves.
func (f *Factory) tookBase(it *Item, before string) {
	r := it.Run
	head, err := worktree.Head(f.Project, it.Branch)
	if err != nil || head == before {
		return
	}
	// Still on its own, or a failed shared check would be run again and again.
	if r.Solo == before {
		r.Solo = head
	}
	c := it.Check
	passed := c != nil && c.OK && c.Command == f.st.Config.Check && (c.Commit == before || c.Stands == before)
	if old := r.Lacked; !passed && old != nil && old.Merged == before {
		r.Lacked = &Lacked{Before: old.Before, Merged: head, Passed: old.Passed}
		return
	}
	r.Lacked = &Lacked{Before: before, Merged: head, Passed: passed}
}

// baseAfterFix brings in what the base got after a clash was solved. It
// reports true when that clashes too: the task then goes back to its
// Builder. Call with f.mu held; the caller saves.
func (f *Factory) baseAfterFix(it *Item, impl *ofs.Stage) bool {
	if f.prepareWork(it) != nil {
		return false
	}
	work := f.workOf(it)
	if _, err := worktree.CommitAll(work, fmt.Sprintf("%s: %s (changes the team left uncommitted)", it.ID, it.Title)); err != nil {
		return false // no merge over work that is not safe
	}
	before, err := worktree.Head(work, "HEAD")
	if err != nil {
		return false
	}
	if f.newerBase(it, impl) {
		return true
	}
	f.carryOwnFailure(it, before)
	f.tookBase(it, before)
	return false
}

// failsWithBaseOnly says whether the failed check of the merged branch
// passes on the branch without the base: it ran there before, or it runs now.
// The failed run's check.txt is kept. Call without f.mu.
func (f *Factory) failsWithBaseOnly(id string, l *Lacked, check *CheckResult) bool {
	if l == nil || check == nil || check.OK || check.Error != "" || check.Commit != l.Merged {
		return false
	}
	if l.Passed {
		return true
	}
	path := filepath.Join(f.convDir(id), "check.txt")
	failed, err := os.ReadFile(path)
	f.checkJobs.Add(1) // a rebuild waits for it (selfupdate.go)
	defer f.checkJobs.Add(-1)
	without := f.runCheck(id, check.Command, l.Before, true)
	if err == nil {
		if err := store.WriteFile(path, failed); err != nil {
			f.mu.Lock()
			if it := f.items[id]; it != nil {
				f.notWritten(it, path, err)
				f.saveItem(it)
			}
			f.mu.Unlock()
		}
	}
	return without != nil && without.OK // nil: stopped, the step runs again
}

// backWithMerged sends a task whose check failed only with the newer base
// back to its Builder. This is no try to fix a clash. Call with f.mu held;
// the caller saves.
func (f *Factory) backWithMerged(it *Item, impl *ofs.Stage, check *CheckResult) {
	r := it.Run
	if r.Conflict != nil {
		r.dropConflict()
	}
	tail := check.Output
	if len(tail) > 2000 {
		tail = "…" + tail[len(tail)-2000:]
	}
	r.Notes = append(r.Notes, fmt.Sprintf("rig-roll's check before the merge card failed with work merged meanwhile: the task's branch passes it without the newest %s and fails with it. %s is already merged into the branch. Fix what fails and commit.\n\nThe check `%s` exited with %d. All of its output is in %s. It ends:\n\n%s",
		r.Base, r.Base, check.Command, check.Code, filepath.Join(f.convDir(it.ID), "check.txt"), tail))
	r.clearMarks() // the code will change
	r.Lacked = nil
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("The check failed with work merged meanwhile: the task passes it without the newest %s and fails with it. Sending it back to %s before the merge card. Nothing was changed in your checkout.", r.Base, f.heldName(it, impl)), At: now()})
	f.advance(it, "work", impl.Name)
	it.Summary = "Fixing a check that failed with work merged meanwhile."
}

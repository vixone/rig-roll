package factory

// A held team does no work: a team restored from a save, or moved away
// with one, so that two copies of a team do not work on the same tasks
// (design 4.11). It opens and shows everything, but no loop runs, no member
// starts and the page changes nothing, until the owner releases it. No lock
// reaches from one computer to another: releasing both copies is the
// owner's own choice.

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
)

// HeldSaid is what a held team answers, with its id.
func HeldSaid(id string) string {
	return fmt.Sprintf("This team is held. Run: rig-roll release %s", id)
}

func (f *Factory) errHeld() error { return errors.New(HeldSaid(f.ID)) }

// Held reports whether the team is held.
func (f *Factory) Held() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st.Held
}

// Release lets a held team work: it goes on as after a restart.
func (f *Factory) Release() {
	f.mu.Lock()
	if !f.st.Held || f.shut {
		f.mu.Unlock()
		return
	}
	f.st.Held = false
	f.resumeRuns()
	f.watchOnce()
	f.tickSchedules() // as at a restart
	f.saveState()
	f.mu.Unlock()
	f.startWork()
	f.changed()
}

// SetHeld holds or releases a team that is not open, in its saved state,
// and says whether it was held.
func SetHeld(project string, held bool) (was bool, err error) {
	dir := StateDir(project)
	release, err := LockFolder(project)
	if err != nil {
		return false, err
	}
	defer release()
	err = editState(filepath.Join(dir, "state.json"), func(st *State) { was, st.Held = st.Held, held })
	return was, err
}

// Restored marks the state of a team just restored: held or not, and the
// folders it came from, which it may read and does not change.
func Restored(project string, from []string, held bool) error {
	return editState(filepath.Join(StateDir(project), "state.json"), func(st *State) {
		st.Held = held
		for _, old := range from {
			st.MovedFrom = old
			if !slices.Contains(st.LinkedFolders, old) {
				st.LinkedFolders = append(st.LinkedFolders, old)
			}
		}
	})
}

// movedLine tells a member of a restored team where its folder was. Call
// with f.mu held.
func (f *Factory) movedLine() string {
	if f.st.MovedFrom == "" || f.st.MovedFrom == f.Project {
		return ""
	}
	return fmt.Sprintf("\nThis team was restored from a save. Its project folder was %s and is now %s: what your earlier conversation names under the old folder is under the new one. Do not change anything in the old folder.\n", f.st.MovedFrom, f.Project)
}

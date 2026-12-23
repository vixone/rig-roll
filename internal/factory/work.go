package factory

import (
	"fmt"
	"os"
	"path/filepath"

	"rigroll/internal/worktree"
)

// Each task works in a git worktree of its own, <project>/.rig-roll/tasks/<id>,
// on its own branch (Item.Work, relative to .rig-roll). Tasks from before
// that have no Work and go on in the shared worktree .rig-roll/work, which
// is also where members work outside any task.

// workRoot is where members work, as the page shows it: the folder of the
// tasks' worktrees, or the project when it is not a git repository.
func (f *Factory) workRoot() string {
	if !f.git {
		return f.work
	}
	return filepath.Join(f.dir, "tasks")
}

// taskWork is the Work of a new task.
func taskWork(id string) string { return filepath.Join("tasks", id) }

// workOf is the folder the members work in for an item: its task's own
// worktree, the shared one for older tasks, or the project when it is not
// a git repository. Call with f.mu held.
func (f *Factory) workOf(it *Item) string {
	if it != nil && it.Kind != "conversation" {
		if c := f.items[it.Parent]; c != nil {
			it = c
		}
	}
	if f.git && it != nil && it.Work != "" {
		return filepath.Join(f.dir, it.Work)
	}
	return f.work
}

// prepareWork makes sure the task's worktree is there and on its branch: a
// task's own worktree is made again from its branch when it was removed,
// and an older task puts the shared worktree on its branch. Call with f.mu
// held.
func (f *Factory) prepareWork(it *Item) error {
	if !f.git || it == nil || it.Branch == "" || it.Run == nil {
		return nil
	}
	if it.Work == "" {
		return worktree.Start(f.work, it.Branch, it.Run.Base)
	}
	base := it.Run.BaseCommit
	if base == "" {
		base = it.Run.Base
	}
	if it.MergeCommit != "" {
		base = it.MergeCommit // its branch may be gone: its work is in here
	}
	dir := f.workOf(it)
	_, missing := os.Stat(dir)
	if err := worktree.AddTask(f.Project, dir, it.Branch, base); err != nil {
		return err
	}
	if missing != nil {
		// The folder was made again: a Pi still running in the old one
		// starts again there, in the same session.
		for _, m := range f.members {
			m.mu.Lock()
			if m.proc != nil && filepath.Clean(m.dir) == filepath.Clean(dir) {
				m.needRestart = true
			}
			m.mu.Unlock()
		}
	}
	return nil
}

// dropWork removes a task's own worktree once it no longer needs it. The
// branch is not touched here (tidy.go). A failure is told on the task and
// does not hold anything up; the next sweep tries again. Call with f.mu held.
func (f *Factory) dropWork(it *Item) {
	if !f.git || it == nil || it.Work == "" || it.Run != nil && it.Run.Conflict != nil {
		return
	}
	dir := f.workOf(it)
	if _, err := os.Stat(dir); err != nil {
		return
	}
	// A member still at work there keeps the folder until its turn ends:
	// its Pi would lose the folder under its feet.
	if m := f.inFolder(dir); m != nil {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "rig-roll kept this task's worktree at " + dir + " for now, because " + m.displayName() + " is still working there. It is removed when that turn ends.", At: now()})
		return
	}
	e := TidyEntry{Group: "folders", What: filepath.ToSlash(it.Work), Task: it.ID, Why: firstLine(it.Summary), Size: sizeOf(dir)}
	if e.Why == "" {
		e.Why = it.ID + " does not need it now"
	}
	err := f.removeFolder(it.ID)
	f.tidied(e, err)
	if err != nil {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "rig-roll could not remove this task's folder " + dir + ": " + err.Error() + ". Its work is safe on the branch " + it.Branch + ", and the merge or close went ahead. rig-roll tries again at the next tidy-up (when it starts, once a day, and on Tidy now in Settings), or you can remove the folder yourself with: git worktree remove --force " + dir, At: now()})
	}
}

// removeFolder removes tasks/<id>, the one way a task's folder goes: what
// was left uncommitted is committed on its branch first. Members whose
// session ran there go back to their role's own chat in the shared worktree,
// and a test hub started from it stops. A folder that git knows nothing of
// is only deleted. The caller has made sure that nobody works there and
// writes the log line. Call with f.mu held.
func (f *Factory) removeFolder(id string) error {
	work := taskWork(id)
	dir := filepath.Join(f.dir, work)
	for _, m := range f.members {
		if m.sess().Work == work {
			// Back to its role's own chat; the task's session keeps its record.
			f.backToChat(m)
			m.mu.Lock()
			m.needRestart = true
			m.ctx = ContextUsage{}
			m.mu.Unlock()
		}
	}
	f.saveState()
	f.stopHubsIn(dir)
	if !exists(filepath.Join(dir, ".git")) {
		return os.RemoveAll(dir)
	}
	title := ""
	if it := f.items[id]; it != nil {
		title = it.Title
	}
	return worktree.RemoveTask(f.Project, dir, fmt.Sprintf("%s: %s (changes the team left uncommitted)", id, title))
}

// memberDir is the folder a member's Pi runs in: the one its session was
// made in, since Pi finds a session again only from there. A task's
// worktree that was removed is made again from its branch. Call with f.mu
// held.
func (f *Factory) memberDir(m *Member) (string, error) {
	s := m.sess()
	if s.Work == "" || !f.git {
		return f.work, nil
	}
	dir := filepath.Join(f.dir, s.Work)
	if _, err := os.Stat(dir); err == nil {
		return dir, nil
	}
	for _, it := range f.items {
		if it.Kind == "conversation" && it.Work == s.Work {
			if err := f.prepareWork(it); err != nil {
				return "", fmt.Errorf("could not make the worktree of %s again: %w", it.ID, err)
			}
			return dir, nil
		}
	}
	// It belongs to no task any more: back to the role's own chat.
	f.backToChat(m)
	return f.work, nil
}

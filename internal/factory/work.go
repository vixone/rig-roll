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

// dropWork removes a task's own worktree once the task has ended. The branch
// is kept. A failure is told on the task and does not hold anything up; the
// next start tries again. Members whose session ran there go back to their
// own session in the shared worktree. Call with f.mu held.
func (f *Factory) dropWork(it *Item) {
	if !f.git || it == nil || it.Work == "" || it.Run != nil && it.Run.Conflict != nil {
		return
	}
	dir := f.workOf(it)
	if _, err := os.Stat(dir); err != nil {
		return
	}
	// A member still at work there keeps the folder until rig-roll next
	// starts: its Pi would lose the folder under its feet.
	for _, m := range f.members {
		m.mu.Lock()
		there := m.busy && m.proc != nil && filepath.Clean(m.dir) == filepath.Clean(dir)
		m.mu.Unlock()
		if there {
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "rig-roll kept this task's worktree at " + dir + " for now, because " + m.displayName() + " is still working there. It is removed when rig-roll next starts; the branch " + it.Branch + " is kept.", At: now()})
			return
		}
	}
	for _, m := range f.members {
		if ms := m.state(); ms != nil && ms.Work == it.Work {
			ms.SessionID, ms.Work, ms.Fresh, ms.Handover = f.ID+"-"+m.Name, "", 0, ""
			m.mu.Lock()
			m.needRestart = true
			m.ctx = ContextUsage{}
			m.mu.Unlock()
		}
	}
	f.saveState()
	if err := worktree.RemoveTask(f.Project, dir, fmt.Sprintf("%s: %s (changes the team left uncommitted)", it.ID, it.Title)); err != nil {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "rig-roll could not remove this task's folder " + dir + ": " + err.Error() + ". The branch " + it.Branch + " is kept, and the merge or close went ahead. rig-roll tries again when it next starts, or you can remove the folder yourself with: git worktree remove --force " + dir, At: now()})
	}
}

// ended reports whether a task is over, so its worktree can go.
func ended(it *Item) bool {
	if it.Kind != "conversation" || it.State != "done" || it.Run == nil || it.Run.Conflict != nil {
		return false
	}
	return it.Run.Step == "done" || it.Run.Paused == "closed"
}

// tidyWork removes the worktrees of tasks that ended while rig-roll was not
// there to do it, for example after a crash. Call with f.mu held.
func (f *Factory) tidyWork() {
	if !f.git {
		return
	}
	for _, it := range f.items {
		if it.Work == "" || !ended(it) || f.st.Running == it.ID {
			continue
		}
		if _, err := os.Stat(f.workOf(it)); err == nil {
			f.dropWork(it)
			f.saveItem(it)
		}
	}
}

// memberDir is the folder a member's Pi runs in: the one its session was
// made in, since Pi finds a session again only from there. A task's
// worktree that was removed is made again from its branch. Call with f.mu
// held.
func (f *Factory) memberDir(m *Member) (string, error) {
	ms := m.state()
	if ms == nil || ms.Work == "" || !f.git {
		return f.work, nil
	}
	dir := filepath.Join(f.dir, ms.Work)
	if _, err := os.Stat(dir); err == nil {
		return dir, nil
	}
	for _, it := range f.items {
		if it.Kind == "conversation" && it.Work == ms.Work {
			if err := f.prepareWork(it); err != nil {
				return "", fmt.Errorf("could not make the worktree of %s again: %w", it.ID, err)
			}
			return dir, nil
		}
	}
	// It belongs to no task any more: back to the member's own session.
	ms.SessionID, ms.Work, ms.Fresh, ms.Handover = f.ID+"-"+m.Name, "", 0, ""
	f.saveState()
	return f.work, nil
}

package hub

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// Removal is what removing a factory stops and what goes with it: what the
// confirm window says before the owner decides.
type Removal struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Project string `json:"project"`
	// Folder is the team's own folder, which goes only when the files are
	// deleted too.
	Folder string `json:"folder"`
	// Clone says rig-roll cloned the project folder for a crew; it stays.
	Clone   bool              `json:"clone,omitempty"`
	Running []factory.TaskRef `json:"running"`
	Links   []RemovalLink     `json:"links"`
	// Unsaved are the worktrees with changes no commit holds.
	Unsaved []Unsaved `json:"unsaved"`
	// Refused says why the files cannot be deleted; empty when they can.
	Refused string `json:"refused,omitempty"`
}

// RemovalLink is a link that goes, by the names of its two factories.
type RemovalLink struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Unsaved is a worktree with uncommitted changes: its task, or no task for
// the worktree older tasks share. Files is 0 when git could not say.
type Unsaved struct {
	factory.TaskRef
	Files int `json:"files"`
}

// NoFactoryError is returned for a factory id that is not registered.
type NoFactoryError struct{ ID string }

func (e *NoFactoryError) Error() string { return fmt.Sprintf("There is no factory %q.", e.ID) }

// RefusedError says why a team's files are not deleted. Nothing has changed.
type RefusedError struct{ Why string }

func (e *RefusedError) Error() string { return e.Why }

// LeftError says that the factory was removed, but not everything that was
// to go with it.
type LeftError struct {
	Folder string // the folder that is left; empty when the files were to stay
	Err    error
}

func (e *LeftError) Error() string {
	if e.Folder == "" {
		return "The factory was removed, but not everything was cleaned up: " + e.Err.Error()
	}
	return "The factory was removed, but its files could not all be deleted. What is left is in " + e.Folder + ". The reason: " + e.Err.Error()
}

func (e *LeftError) Unwrap() error { return e.Err }

// testHubWait is how long deleting waits for a test hub that is still
// being built in a task's worktree.
var testHubWait = 3 * time.Minute

// RemovalPreview says what removing the factory would stop and take along.
// It reads the folder itself, so it works for a factory that cannot start.
func (h *Hub) RemovalPreview(id string) (*Removal, error) {
	h.mu.Lock()
	i := h.entryLocked(id)
	if i < 0 {
		h.mu.Unlock()
		return nil, &NoFactoryError{id}
	}
	e, f := h.reg[i], h.factories[id]
	refused := h.refuseLocked(e)
	r := &Removal{ID: id, Name: e.Name, Project: e.Project, Clone: e.CrewOf != "", Folder: factory.StateDir(e.Project), Running: []factory.TaskRef{}, Links: []RemovalLink{}, Unsaved: []Unsaved{}}
	names := map[string]string{}
	for _, x := range h.reg {
		names[x.ID] = x.Name
	}
	var mine []Link
	for _, l := range h.links {
		if l.From == id || l.To == id {
			mine = append(mine, l)
		}
	}
	h.mu.Unlock()
	name := func(ref string) string {
		if isFar(ref) {
			return h.endName(ref)
		}
		return names[ref]
	}
	for _, l := range mine {
		if from, to := name(l.From), name(l.To); from != "" && to != "" {
			r.Links = append(r.Links, RemovalLink{from, to})
		}
	}
	if f != nil {
		r.Running = f.RunningTasks()
	}
	if refused == nil {
		refused = h.openElsewhere(e.Project)
	}
	if refused != nil {
		r.Refused = refused.Error()
		return r, nil
	}
	r.Unsaved = unsaved(r.Folder)
	return r, nil
}

// unsaved looks through the team's worktrees for uncommitted changes.
func unsaved(folder string) []Unsaved {
	out := []Unsaved{}
	look := func(dir string, t factory.TaskRef) {
		// Without a .git of its own git would answer for the project.
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
			return
		}
		files, err := worktree.Uncommitted(dir)
		if err != nil || len(files) > 0 {
			out = append(out, Unsaved{t, len(files)})
		}
	}
	tasks, _ := os.ReadDir(filepath.Join(folder, "tasks"))
	sort.Slice(tasks, func(i, j int) bool { return taskNum(tasks[i].Name()) < taskNum(tasks[j].Name()) })
	for _, d := range tasks {
		var it struct{ Title string }
		store.ReadJSON(filepath.Join(folder, "items", d.Name()+".json"), &it)
		look(filepath.Join(folder, "tasks", d.Name()), factory.TaskRef{ID: d.Name(), Title: it.Title})
	}
	look(filepath.Join(folder, "work"), factory.TaskRef{})
	return out
}

func taskNum(id string) int {
	n, _ := strconv.Atoi(id[strings.LastIndex(id, "-")+1:])
	return n
}

// Remove forgets a factory and stops its members. Its files stay.
func (h *Hub) Remove(id string) error { return h.remove(id, false) }

// RemoveWithFiles forgets a factory, stops it, and then deletes the team's
// own folder, <project>/.rig-roll. The project's files and its git branches
// stay. A *RefusedError means nothing has changed; a *LeftError that the
// factory is gone but not all of the folder.
func (h *Hub) RemoveWithFiles(id string) error { return h.remove(id, true) }

func (h *Hub) remove(id string, files bool) error {
	if files {
		h.mu.Lock()
		project := ""
		if i := h.entryLocked(id); i >= 0 {
			project = h.reg[i].Project
		}
		h.mu.Unlock()
		if project != "" {
			if err := h.openElsewhere(project); err != nil {
				return err
			}
		}
	}
	e, f, lerr, err := h.drop(id, files)
	if err != nil {
		return err
	}
	defer func() {
		h.mu.Lock()
		delete(h.removing, e.Project)
		h.mu.Unlock()
		h.removals.Done()
		h.notify()
	}()
	h.notify() // its card goes at once
	if f != nil {
		f.Close()
	}
	// A git key rig-roll kept for the team goes with it (clone.go).
	if err := os.RemoveAll(filepath.Join(h.keysDir(), e.ID)); err != nil && lerr == nil {
		lerr = fmt.Errorf("Its git key could not be deleted: %w", err)
	}
	if files {
		folder := factory.StateDir(e.Project)
		if f != nil && !f.WaitTestHubs(testHubWait) {
			return &LeftError{folder, errors.New("A member's test hub was still starting there.")}
		}
		h.mu.Lock()
		err := h.refuseLocked(e) // it may have been swapped meanwhile
		h.mu.Unlock()
		if err == nil {
			err = h.openElsewhere(e.Project) // our own lock is let go by now
		}
		if err != nil {
			return &LeftError{folder, err}
		}
		trees := worktree.Under(e.Project, folder)
		err = deleteFolder(folder)
		ferr := worktree.Forget(e.Project, trees)
		if err != nil {
			return &LeftError{folder, err}
		}
		if ferr != nil {
			return &LeftError{"", fmt.Errorf("Git still lists the team's worktrees: %w", ferr)}
		}
	}
	if lerr != nil {
		return &LeftError{"", lerr}
	}
	return nil
}

// drop takes the factory out of the registry, with its links, and keeps its
// project folder from getting a new one until remove is through. An error
// means nothing has changed; lerr that the links could not be saved.
func (h *Hub) drop(id string, files bool) (e Entry, f *factory.Factory, lerr, err error) {
	h.dmu.Lock()
	defer h.dmu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	i := h.entryLocked(id)
	if i < 0 {
		return e, nil, nil, &NoFactoryError{id}
	}
	if h.closing {
		return e, nil, nil, errors.New("rig-roll is stopping. Remove the factory once it runs again.")
	}
	e, f = h.reg[i], h.factories[id]
	if files {
		if err := h.refuseLocked(e); err != nil {
			return e, nil, nil, err
		}
	}
	next := append(append([]Entry{}, h.reg[:i]...), h.reg[i+1:]...)
	if err := store.WriteJSON(filepath.Join(h.opt.Home, "registry.json"), next); err != nil {
		return e, nil, nil, fmt.Errorf("The factory was not removed: %w", err)
	}
	h.reg = next
	delete(h.factories, id)
	delete(h.broken, id)
	h.removing[e.Project] = true
	h.removals.Add(1)
	return e, f, h.dropLinksLocked(id), nil
}

func (h *Hub) entryLocked(id string) int {
	for i, e := range h.reg {
		if e.ID == id {
			return i
		}
	}
	return -1
}

// refuseLocked says why the team folder of e is not deleted, or nil. A
// folder that is already gone is fine. The caller holds h.mu.
func (h *Hub) refuseLocked(e Entry) error {
	folder := factory.StateDir(e.Project)
	info, err := os.Lstat(folder)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return &RefusedError{"The team's files cannot be deleted: " + err.Error()}
	case info.Mode()&fs.ModeSymlink != 0:
		return &RefusedError{folder + " is a link to another folder, so rig-roll does not delete it."}
	case !info.IsDir():
		return &RefusedError{folder + " is not a folder, so rig-roll does not delete it."}
	case worktree.Inside(folder, h.opt.Home):
		return &RefusedError{folder + " also holds rig-roll's own files (" + h.opt.Home + "), so it is not deleted."}
	}
	for _, x := range h.reg {
		if x.ID != e.ID && worktree.Inside(folder, x.Project) {
			return &RefusedError{fmt.Sprintf("The factory %q works in %s, inside %s, so the folder is not deleted. Remove that factory first.", x.Name, x.Project, folder)}
		}
	}
	return nil
}

// openElsewhere refuses to delete the files of a team that another rig-roll
// has open. It asks that rig-roll, so the caller holds no lock.
func (h *Hub) openElsewhere(project string) error {
	if err := factory.OpenElsewhere(project, h.opt.URL); err != nil {
		return &RefusedError{strings.TrimSuffix(err.Error(), ".") + ", so its files are not deleted."}
	}
	return nil
}

// deleteFolder deletes the team's folder and says what kept it from it.
func deleteFolder(folder string) error {
	err := os.RemoveAll(folder)
	for try := 0; try < 3; try++ {
		if _, serr := os.Lstat(folder); errors.Is(serr, fs.ErrNotExist) {
			return nil
		}
		// Folders without write permission (Go's module cache has them), or
		// a request that was still writing when the team stopped.
		filepath.WalkDir(folder, func(p string, d fs.DirEntry, werr error) error {
			if werr == nil && d.IsDir() {
				os.Chmod(p, 0o700)
			}
			return nil
		})
		time.Sleep(50 * time.Millisecond)
		err = os.RemoveAll(folder)
	}
	return err
}

package hub

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// Folder reads a project folder as it was typed: a leading ~ is the home
// folder and the path must be full. isNew says it is not there yet: Create
// makes it, with every missing folder above it.
func Folder(p string) (dir string, isNew bool, err error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", false, errors.New("Name the project folder the factory works in.")
	}
	if p, err = expandHome(p); err != nil {
		return "", false, err
	}
	if !filepath.IsAbs(p) {
		return "", false, fmt.Errorf("%s is not a full path. Use one that starts with / or ~.", p)
	}
	p = filepath.Clean(p)
	st, err := os.Stat(p)
	switch {
	case err == nil && st.IsDir():
		return p, false, nil
	case err == nil || errors.Is(err, syscall.ENOTDIR):
		return "", false, fmt.Errorf("%s cannot be used: it, or a folder in it, is a file.", p)
	case !errors.Is(err, fs.ErrNotExist):
		return "", false, fmt.Errorf("%s cannot be used: %v.", p, err)
	}
	return p, true, nil
}

// expandHome turns a leading ~ into the home folder.
func expandHome(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`) {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, p[1:]), nil
}

// makeFolder makes project and the missing folders above it, one at a time.
// A project folder it made becomes a git repository of its own. undo takes
// away what was made, as far as nothing but rig-roll's own files is in it.
func makeFolder(project string) (note string, undo func(), err error) {
	var missing []string // the deepest first
	for d := project; d != filepath.Dir(d); d = filepath.Dir(d) {
		if _, err := os.Stat(d); err == nil {
			break
		}
		missing = append(missing, d)
	}
	var made []string // the deepest last
	ours := false     // the project folder itself is one of them
	undo = func() {
		if ours {
			removeOwn(project)
		}
		for i := len(made) - 1; i >= 0; i-- {
			os.Remove(made[i]) // only an empty folder goes
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		err := os.Mkdir(missing[i], 0o755)
		if errors.Is(err, fs.ErrExist) {
			if st, serr := os.Stat(missing[i]); serr == nil && st.IsDir() {
				continue
			}
		}
		if err != nil {
			undo()
			return "", nil, fmt.Errorf("The folder %s could not be made: %v", project, err)
		}
		made = append(made, missing[i])
		ours = missing[i] == project
	}
	if !ours {
		return "", undo, nil
	}
	if _, err := exec.LookPath("git"); err != nil {
		return "git is not installed, so the new folder has no git and tasks in it run one at a time.", undo, nil
	}
	if err := worktree.NewRepo(project); err != nil {
		undo()
		return "", nil, fmt.Errorf("The git repository in %s could not be made: %w", project, err)
	}
	return "", undo, nil
}

// removeOwn empties a folder rig-roll made, when nothing but rig-roll's own
// files is in it.
func removeOwn(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Name() != ".git" && e.Name() != ".rig-roll" {
			return
		}
	}
	for _, e := range entries {
		os.RemoveAll(filepath.Join(dir, e.Name()))
	}
}

// forget takes a factory that was just registered out again.
func (h *Hub) forget(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.factories, id)
	delete(h.broken, id)
	for i, e := range h.reg {
		if e.ID == id {
			h.reg = append(h.reg[:i:i], h.reg[i+1:]...)
			break
		}
	}
	// When writing the registry is what failed, the file never got the entry.
	store.WriteJSON(filepath.Join(h.opt.Home, "registry.json"), h.reg)
}

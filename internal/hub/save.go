package hub

// A whole team to one file and back (internal/backup, design 4.11). The
// server does it for the teams it has open; with the server stopped, the
// command line does it itself.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rigroll/internal/backup"
	"rigroll/internal/factory"
	"rigroll/internal/store"
)

// SavedTeam is what a save says.
type SavedTeam struct {
	ID       string   `json:"id"`
	File     string   `json:"file"`
	Bytes    int64    `json:"bytes"`
	Held     bool     `json:"held"` // moved: it works here no more
	Warnings []string `json:"warnings,omitempty"`
}

// RestoredTeam is what a restore says.
type RestoredTeam struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Project  string   `json:"project"`
	Held     bool     `json:"held"`
	Notes    []string `json:"notes,omitempty"`
	SignIns  []string `json:"signIns,omitempty"`
	Packages []string `json:"packages,omitempty"`
}

// team returns a registered factory, and it as open here, if it is.
func (h *Hub) team(id string) (Entry, *factory.Factory, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closing {
		return Entry{}, nil, errors.New("rig-roll is stopping. Try again once it runs.")
	}
	i := h.entryLocked(id)
	if i < 0 {
		return Entry{}, nil, &NoFactoryError{id}
	}
	return h.reg[i], h.factories[id], nil
}

// SaveTeam saves team id to file. The team goes on, unless move: then it is
// held here, so that it works only where it is restored.
func (h *Hub) SaveTeam(id, file string, move bool) (_ *SavedTeam, err error) {
	h.dmu.Lock() // the team is not removed or opened meanwhile
	defer h.dmu.Unlock()
	e, f, err := h.team(id)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(file) {
		return nil, fmt.Errorf("%s is not a full path.", file)
	}
	if move {
		// Closed, held and saved, then opened again: nothing it does here
		// after the save is lost or done twice.
		if f != nil {
			f.Close()
			h.mu.Lock()
			delete(h.factories, id)
			h.mu.Unlock()
			defer func() {
				h.open(e)
				h.notify()
			}()
			f = nil
		}
		was, herr := factory.SetHeld(e.Project, true)
		if herr != nil {
			return nil, fmt.Errorf("The team could not be held, so it was not saved: %w", herr)
		}
		defer func() { // runs before the team is opened again
			if err != nil && !was {
				factory.SetHeld(e.Project, false)
			}
		}()
	}
	hold := func(fn func()) { fn() }
	if f != nil {
		hold = f.Frozen
	} else {
		release, err := factory.LockFolder(e.Project)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	m, err := backup.Save(backup.Team{ID: e.ID, Name: e.Name, Project: e.Project, Created: e.Created}, h.opt.Home, file, hold)
	if err != nil {
		return nil, err
	}
	out := &SavedTeam{ID: id, File: file, Held: move, Warnings: m.Warnings}
	if info, err := os.Stat(file); err == nil {
		out.Bytes = info.Size()
	}
	return out, nil
}

// RestoreTeam restores the team saved in file into the project folder and
// registers it. It is held until Release, unless goOn.
func (h *Hub) RestoreTeam(file, project string, goOn bool) (*RestoredTeam, error) {
	saved, err := backup.Read(file)
	if err != nil {
		return nil, err
	}
	m := saved.Manifest
	name := strings.TrimSpace(m.Team.Name)
	if name == "" || Slug(m.Team.ID) != m.Team.ID {
		return nil, fmt.Errorf("%s is damaged: it names no team. Nothing was changed.", file)
	}
	h.cmu.Lock() // one factory is made at a time
	defer h.cmu.Unlock()
	project, _, err = h.Folder(project)
	if err != nil {
		return nil, err
	}
	h.dmu.Lock()
	defer h.dmu.Unlock()
	e := Entry{ID: m.Team.ID, Name: name, Project: project, Created: m.Team.Created}
	h.mu.Lock()
	err = h.freeLocked(project)
	if err == nil {
		err = h.cloningLocked(project)
	}
	// The id stays: the members' sessions are named with it.
	if h.entryLocked(e.ID) >= 0 {
		err = fmt.Errorf("There is a factory %q here already. Nothing was changed. Remove it first (rig-roll remove %s), or restore on another computer.", e.ID, e.ID)
	}
	h.mu.Unlock()
	if err != nil {
		return nil, err
	}
	r, err := saved.Restore(project, h.opt.Home, !goOn)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.orphanLocked(e.ID)
	h.reg = append(h.reg, e)
	if err = store.WriteJSON(filepath.Join(h.opt.Home, "registry.json"), h.reg); err != nil {
		h.reg = h.reg[:len(h.reg)-1]
	}
	started := h.started
	h.mu.Unlock()
	if err != nil {
		r.Undo()
		return nil, errors.New("The team could not be restored, and nothing was kept: " + err.Error())
	}
	r.Done() // only now: cut short before this, the next restore starts again
	out := &RestoredTeam{ID: e.ID, Name: e.Name, Project: project, Held: !goOn,
		Notes: append(r.Notes, m.Warnings...), SignIns: m.SignIns, Packages: m.Packages}
	if started {
		if _, err := h.open(e); err != nil {
			out.Notes = append(out.Notes, "The team was restored, but it cannot start: "+err.Error())
		}
		h.notify()
	}
	return out, nil
}

// Release lets a held team work.
func (h *Hub) Release(id string) error {
	h.dmu.Lock()
	defer h.dmu.Unlock()
	e, f, err := h.team(id)
	if err != nil {
		return err
	}
	held := false
	if f != nil {
		held = f.Held()
		f.Release()
	} else if held, err = factory.SetHeld(e.Project, false); err != nil {
		return err
	}
	if !held {
		return fmt.Errorf("The team %q is not held.", id)
	}
	h.notify()
	return nil
}

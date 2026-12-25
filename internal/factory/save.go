package factory

// What a save and a restore of a team (internal/backup) ask of the factory.

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"rigroll/internal/offered"
	"rigroll/internal/ofs"
	"rigroll/internal/store"
)

// Frozen runs fn while the team writes none of its state, tasks or
// messages. The team goes on; it only waits for fn.
func (f *Factory) Frozen(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveState()
	fn()
}

// LockFolder takes the lock of a team that is not open, so no rig-roll
// opens it meanwhile.
func LockFolder(project string) (release func(), err error) {
	dir := StateDir(project)
	l, err := takeLock(dir, "")
	if err != nil {
		return nil, err
	}
	return func() { l.release(dir) }, nil
}

// TeamNeeds is what a team needs from the computer it runs on.
type TeamNeeds struct {
	Providers []string // model providers to be signed in to
	Packages  []string // offered packages its members ask for
	Skills    []string // the added skills' folders under <hub home>/skills
}

// Needs reads them from the team's definition and its state.json.
func Needs(project string, state []byte) (TeamNeeds, error) {
	var n TeamNeeds
	var st State
	if len(state) > 0 {
		if err := json.Unmarshal(state, &st); err != nil {
			return n, fmt.Errorf("state.json is damaged: %w", err)
		}
	}
	for _, m := range st.Members {
		if m != nil && m.Model != nil {
			n.Providers = append(n.Providers, m.Model.Provider)
		}
	}
	for _, r := range st.Config.ModelFallbacks {
		if p, _, ok := strings.Cut(r.Fallback, "/"); ok && !r.Off {
			n.Providers = append(n.Providers, p)
		}
	}
	def, err := ofs.Load(DefDir(project))
	if err != nil {
		return n, err
	}
	for _, w := range def.Workers {
		for _, x := range extOf(w).Extras {
			if e, ok := offered.Get(x); ok {
				n.Packages = append(n.Packages, e.Title+" ("+e.Name+")")
			}
		}
	}
	for _, s := range st.AddedSkills {
		if filepath.IsLocal(s.Folder) {
			n.Skills = append(n.Skills, filepath.ToSlash(s.Folder))
		}
	}
	for _, l := range []*[]string{&n.Providers, &n.Packages, &n.Skills} {
		slices.Sort(*l)
		*l = slices.Compact(*l)
	}
	return n, nil
}

// editState changes state.json of a team that is not open; fields this
// rig-roll does not know stay.
func editState(path string, edit func(*State)) error {
	var all map[string]json.RawMessage
	var st State
	if ok, err := store.ReadJSON(path, &all); err != nil || !ok {
		return fmt.Errorf("%s cannot be read: %v", path, err)
	}
	if _, err := store.ReadJSON(path, &st); err != nil {
		return fmt.Errorf("%s is damaged: %w", path, err)
	}
	edit(&st)
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	var now map[string]json.RawMessage
	if err := json.Unmarshal(b, &now); err != nil {
		return err
	}
	for _, k := range []string{"held", "movedFrom", "linkedFolders"} {
		if v, ok := now[k]; ok {
			all[k] = v
		} else {
			delete(all, k)
		}
	}
	return store.WriteJSON(path, all)
}

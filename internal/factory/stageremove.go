package factory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"rigroll/internal/ofs"
	"rigroll/internal/store"
)

// RemoveStage takes a stage out of the blueprint: the start and every stage
// that led to it go where it went. It is refused, with nothing changed, when
// that cannot be worked out or while a task stands at the stage. Running
// turns go on. The caller writes the line in the team's activity.
func (f *Factory) RemoveStage(name string) error {
	name = strings.TrimSpace(name)
	f.yamlMu.Lock()
	defer f.yamlMu.Unlock()
	path := filepath.Join(DefDir(f.Project), "factory.yaml")
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	def, err := ofs.Load(DefDir(f.Project))
	if err != nil {
		return err
	}
	next, from, err := bypass(def.Blueprint.Root, name)
	if err != nil {
		return err
	}
	data, err := withoutStage(old, name, next, from)
	if err != nil {
		return err
	}
	// Held from the look at the tasks to the new definition, so none comes
	// to the stage in between.
	f.mu.Lock()
	dropped, err := f.swapStage(name, path, old, data)
	if err == nil {
		// A task past its stages (at the merge, the report) still names the
		// last one it ran: give it one that is there.
		to := next
		if i := slices.IndexFunc(from, func(s string) bool { return s != "" }); i >= 0 {
			to = from[i]
		} else if to == "end" {
			to = ""
		}
		// A finished one is not saved again, which would date it today; if it
		// is reopened, reseatGone takes it on (gone.go).
		for _, it := range f.items {
			if isTask(it) && it.Run.Stage == name && it.Run.Step != "done" && it.Run.Paused != "closed" {
				it.Run.Stage = to
				f.saveItem(it)
			}
		}
	}
	f.mu.Unlock()
	if err != nil {
		return err
	}
	for _, m := range dropped {
		m.shutdown()
	}
	f.changed()
	f.wakeEngine()
	return nil
}

// swapStage writes the definition without the stage and reads it in, unless
// a task stands there. Call with f.mu held.
func (f *Factory) swapStage(name, path string, old, data []byte) ([]*Member, error) {
	var at []string
	for _, it := range f.items {
		if standsAt(it, name) {
			at = append(at, it.ID)
		}
	}
	if len(at) > 0 {
		slices.SortFunc(at, func(a, b string) int { return idNum(a) - idNum(b) })
		them := "it"
		if len(at) > 1 {
			them = "them"
		}
		return nil, fmt.Errorf("The stage %s is in use by %s. Close %s or move %s to another stage, or wait until the work has moved on. Nothing was changed.", name, strings.Join(at, ", "), them, them)
	}
	if err := store.WriteFile(path, data); err != nil {
		return nil, err
	}
	dropped, err := f.reloadLocked(true)
	if err != nil {
		store.WriteFile(path, old)
	}
	return dropped, err
}

// standsAt says whether an unfinished task, a stopped one too, has its next
// step at the stage.
func standsAt(it *Item, name string) bool {
	if !isTask(it) || it.Run.Step == "done" || it.Run.Paused == "closed" || it.Run.Paused == LaneBacklog {
		return false // one in the Backlog starts again from the start
	}
	r := it.Run
	if c := r.Conflict; c != nil && c.atStage() && c.Resume == name {
		return true
	}
	switch r.Step {
	case "work", "gates", "route", "conflict":
		return r.Stage == name
	}
	return false
}

// bypass says where the stage went and which edges led to it: the names of
// stages, "" for the start.
func bypass(s *ofs.Scope, name string) (next string, from []string, err error) {
	i := slices.IndexFunc(s.Stages, func(st *ofs.Stage) bool { return st.Name == name })
	if i < 0 {
		return "", nil, fmt.Errorf("There is no stage %q.", name)
	}
	if len(s.Stages) == 1 {
		return "", nil, fmt.Errorf("%q is the team's only stage, and a team needs one. Nothing was changed.", name)
	}
	// A stage that can send work back, as a review does, is taken for its way
	// on: without it nothing is sent back.
	to := s.Stages[i].To
	if conditional(to) {
		to = slices.DeleteFunc(slices.Clone(to), func(e ofs.Edge) bool {
			return slices.ContainsFunc(s.Stages[:i], func(st *ofs.Stage) bool { return st.Name == e.Stage })
		})
	}
	if len(to) != 1 {
		return "", nil, fmt.Errorf("The stage %q chooses where to go next by condition, so rig-roll cannot work out what comes after it. Nothing was changed.", name)
	}
	next = to[0].Stage
	if validNext(s.Start, name) {
		if conditional(s.Start) {
			return "", nil, fmt.Errorf("The team chooses its first stage by condition, and %q is one of the choices, so rig-roll cannot work out what takes its place. Nothing was changed.", name)
		}
		if next == "end" {
			return "", nil, fmt.Errorf("The team starts at %q and ends after it, so there would be nothing to start with. Nothing was changed.", name)
		}
		from = append(from, "")
	}
	for _, st := range s.Stages {
		if st.Name == name || !validNext(st.To, name) {
			continue
		}
		if conditional(st.To) {
			return "", nil, fmt.Errorf("The stage %q chooses by condition and can lead to %q, so rig-roll cannot work out where it should go instead. Nothing was changed.", st.Name, name)
		}
		from = append(from, st.Name)
	}
	return next, from, nil
}

// withoutStage is factory.yaml without the stage, with the edges in from
// going to next.
func withoutStage(old []byte, name, next string, from []string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(old, &doc); err != nil || len(doc.Content) == 0 {
		return nil, errors.New("factory.yaml could not be read.")
	}
	blueprint := yamlChild(doc.Content[0], "blueprint")
	stages := yamlChild(blueprint, "stages")
	if stages == nil || stages.Kind != yaml.MappingNode {
		return nil, errors.New("The blueprint has no stages to remove from.")
	}
	for _, s := range from {
		n := yamlChild(blueprint, "start")
		if s != "" {
			n = yamlChild(stages, s)
		}
		to := yamlChild(n, "to")
		if to == nil {
			return nil, errors.New("factory.yaml could not be changed; edit it by hand. Nothing was changed.")
		}
		*to = yaml.Node{}
		to.SetString(next)
	}
	for i := 0; i+1 < len(stages.Content); i += 2 {
		if stages.Content[i].Value == name {
			stages.Content = slices.Delete(stages.Content, i, i+2)
			break
		}
	}
	return yaml.Marshal(&doc)
}

package factory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"rigroll/internal/ofs"
	"rigroll/internal/store"
)

// A near-copy is a worker that no stage of the blueprint names, which has
// the same workerRole as exactly one worker a stage does name: Builder2
// beside Builder, made by the old Add member. It is never given work. On
// the first start after roles with copies came in, the owner is asked once,
// on a card, whether to make it another copy of its original (spec section
// 14). Neither the Lead nor auto mode answers that card.

// nearCopies maps each near-copy to its original. Call with f.mu held.
func (f *Factory) nearCopies() map[string]string {
	named := map[string]bool{}
	if f.def.Blueprint != nil {
		for _, s := range f.def.Blueprint.Root.Stages {
			named[s.Worker] = true
		}
	}
	byKind := map[string][]string{}
	for n := range named {
		if w := f.def.Workers[n]; w != nil && n != f.def.Foreman {
			byKind[w.Role] = append(byKind[w.Role], n)
		}
	}
	out := map[string]string{}
	for n, w := range f.def.Workers {
		if named[n] || n == f.def.Foreman {
			continue
		}
		if same := byKind[w.Role]; len(same) == 1 {
			out[n] = same[0]
		}
	}
	return out
}

// offerFolds raises the card for each near-copy the owner was not asked
// about yet. Call with f.mu held, or before the factory runs.
func (f *Factory) offerFolds() {
	near := f.nearCopies()
	var names []string
	for n := range near {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if f.st.Folds[n] != "" {
			continue
		}
		into := near[n]
		nn, in := f.memberName(n), f.memberName(into)
		hi := 1
		if w := f.def.Workers[into]; w != nil {
			hi = w.Highest
		}
		id := f.nextID("C")
		it := &Item{ID: id, Kind: "team", Member: f.def.Foreman, Title: nn + " and " + in, State: "open", Created: now()}
		d := &Decision{Kind: "fold", From: n, Into: into,
			Question: fmt.Sprintf("%s is never given work. Make it a second copy of %s instead? %s's prompt is set aside, and its notes join %s's.", nn, in, nn, in),
			Evidence: []string{
				fmt.Sprintf("No stage of the blueprint names %s, and it does the same kind of work as %s (%s).", nn, in, f.def.Workers[n].Role),
				fmt.Sprintf("Yes: %s may run up to %d copies. %s's folder, notes and log move to .rig-roll/retired/%s/. Nothing is deleted.", in, hi+1, nn, n),
				fmt.Sprintf("No: %s stays as it is, and you are not asked again.", nn),
			}}
		f.items[id] = it
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: d.Question, At: now()})
		f.raiseCard(it, d)
		if f.st.Folds == nil {
			f.st.Folds = map[string]string{}
		}
		f.st.Folds[n] = "asked"
	}
}

// foldAnswer acts on the owner's answer to a fold card. It is called by
// answer with f.mu held, before the answer is recorded; an error refuses
// the answer. On No it records the choice. On Yes it only checks that the
// change can start and marks it under way (d.Used); answer then makes it
// with f.fold and calls foldDone. It returns the note to give once the
// answer is recorded.
func (f *Factory) foldAnswer(it *Item, d *Decision, answer string) (func(), error) {
	near, into := d.From, d.Into
	if f.st.Folds == nil {
		f.st.Folds = map[string]string{}
	}
	if d.Used {
		return nil, fmt.Errorf("%s is being made a copy of %s now.", f.memberName(near), f.memberName(into))
	}
	if answer != "yes" {
		f.st.Folds[near] = "no"
		d.Used = true
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("%s stays its own member. You are not asked again.", f.memberName(near)), At: now()})
		return nil, nil
	}
	r := f.role(near)
	if r == nil || f.role(into) == nil {
		return nil, fmt.Errorf("%s or %s is no longer in the team, so there is nothing to change.", f.memberName(near), f.memberName(into))
	}
	for _, m := range r.copies {
		if f.copyBusy(m) {
			return nil, fmt.Errorf("%s is working. Answer again when it is idle.", f.memberName(near))
		}
	}
	d.Used = true // under way: a second Yes waits for this one
	nearName, intoName := f.memberName(near), f.memberName(into)
	return func() {
		text := fmt.Sprintf("%s became a second copy of %s.", nearName, intoName)
		f.emit(Event{Kind: "note", Member: into, Text: text})
		f.changed()
	}, nil
}

// foldDone records how the change of a Yes on a fold card went: on success
// the choice is kept and a line added; on failure the card stays open, as
// it was, with a line saying why, and the error is returned for the page.
// Call with f.mu held.
func (f *Factory) foldDone(it *Item, d *Decision, err error) error {
	nearName, intoName := Title(d.From), Title(d.Into)
	if err != nil {
		d.Used = false
		f.st.Folds[d.From] = "asked"
		text := fmt.Sprintf("%s could not be made a copy of %s: %s.", nearName, intoName, strings.TrimRight(err.Error(), "."))
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text + " The card stays open; answer it again once that is put right.", At: now()})
		f.saveItem(it)
		f.saveState()
		return errors.New(text + " The card stays open.")
	}
	f.st.Folds[d.From] = "yes"
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("%s became a second copy of %s.", nearName, intoName), At: now()})
	return nil
}

// fold makes near another copy of into: its notes join into's, its folder,
// notes, logs and state record move to .rig-roll/retired/<near>/, into's
// highest goes up by one, and the definition is read again.
func (f *Factory) fold(near, into string) error {
	f.mu.Lock()
	var stop []*Member
	if r := f.role(near); r != nil {
		stop = append(stop, r.copies...)
	}
	hi, lo := 1, 1
	if w := f.def.Workers[into]; w != nil {
		hi, lo = w.Highest, w.Lowest
	}
	f.mu.Unlock()
	for _, m := range stop {
		m.shutdown()
	}
	retired := filepath.Join(f.dir, "retired", near)
	if _, err := os.Stat(retired); err == nil {
		return fmt.Errorf("%s is already there; move it away first", retired)
	}
	if err := os.MkdirAll(filepath.Join(retired, "agents"), 0o755); err != nil {
		return err
	}
	if err := f.joinNotes(near, into); err != nil {
		return err
	}
	move := func(from, to string) error {
		if _, err := os.Stat(from); err != nil {
			return nil
		}
		return os.Rename(from, to)
	}
	if err := move(f.notesPath(near), filepath.Join(retired, "notes.json")); err != nil {
		return err
	}
	agents := filepath.Join(f.dir, "agents")
	entries, _ := os.ReadDir(agents)
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(n, near+".") || strings.HasPrefix(n, near+"-") && isCopyFile(n, near) {
			if err := move(filepath.Join(agents, n), filepath.Join(retired, "agents", n)); err != nil {
				return err
			}
		}
	}
	f.mu.Lock()
	if ms := f.st.Members[near]; ms != nil {
		store.WriteJSON(filepath.Join(retired, "state.json"), ms)
	}
	f.mu.Unlock()
	if err := move(filepath.Join(DefDir(f.Project), "workers", near), filepath.Join(retired, "worker")); err != nil {
		return err
	}
	if err := ofs.SetScale(DefDir(f.Project), into, lo, hi+1); err != nil {
		os.Rename(filepath.Join(retired, "worker"), filepath.Join(DefDir(f.Project), "workers", near))
		return err
	}
	if err := f.Reload(); err != nil {
		return err
	}
	f.mu.Lock()
	delete(f.st.Members, near)
	f.st.Order = removeName(f.st.Order, near)
	f.saveState()
	f.mu.Unlock()
	return nil
}

// isCopyFile says whether an agents file belongs to a copy of role, as
// role-2.jsonl does.
func isCopyFile(file, role string) bool {
	base, _, _ := strings.Cut(file, ".")
	r, _, ok := splitCopy(base)
	return ok && r == role
}

func removeName(list []string, name string) []string {
	var out []string
	for _, x := range list {
		if x != name {
			out = append(out, x)
		}
	}
	return out
}

// joinNotes adds near's notes to into's, each marked with where it came
// from.
func (f *Factory) joinNotes(near, into string) error {
	f.notesMu.Lock()
	defer f.notesMu.Unlock()
	from := f.Notes(near)
	if len(from) == 0 {
		return nil
	}
	ns := f.Notes(into)
	n := 1
	for _, x := range ns {
		if k := idNum(x.ID); k >= n {
			n = k + 1
		}
	}
	mark := "(from " + Title(near) + ") "
	for _, x := range from {
		ns = append(ns, Note{ID: fmt.Sprintf("N-%d", n), Text: mark + x.Text, At: x.At})
		n++
	}
	if err := store.WriteJSON(f.notesPath(into), ns); err != nil {
		return errors.New("the notes could not be joined: " + err.Error())
	}
	return nil
}

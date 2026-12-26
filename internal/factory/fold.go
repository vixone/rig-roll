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
			Question: fmt.Sprintf("%s is never given work. Make it a second copy of %s instead?", nn, in),
			Evidence: []string{
				fmt.Sprintf("No stage of the blueprint names %s, and it does the same kind of work as %s (%s).", nn, in, f.def.Workers[n].Role),
				fmt.Sprintf("Yes: %s becomes a second copy of %s: its notes join %s's, its files move to .rig-roll/retired/%s/, and %s may run one more copy (up to %d). Nothing is deleted.", nn, in, in, n, in, hi+1),
				fmt.Sprintf("No: %s stays as it is, and you are not asked again. You can still remove it later with Remove this seat in Settings, Members.", nn),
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

// fold makes near another copy of into: its notes join into's, its files
// move to .rig-roll/retired/<near>/, and into's highest goes up by one.
func (f *Factory) fold(near, into string) error {
	_, err := f.retireSeat(near, into, true)
	return err
}

// retireSeat takes a seat out of the team, for the fold card and for
// Remove this seat alike: its copies stop; when into is set its notes join
// into's (and with raise into's highest goes up by one); its folder, notes,
// logs and state record move to .rig-roll/retired/<name>/ (<name>~2 when an
// earlier seat of that name is there), from where PutBackSeat brings them
// back; its pin, holds and counts leave the state; and the definition is
// read again, so the blueprint and the Lead's member list no longer have
// it. Nothing is deleted. The Scaling log keeps its old lines with the
// name. It returns the folder's name in retired/.
func (f *Factory) retireSeat(name, into string, raise bool) (folder string, err error) {
	seatMoves.Lock()
	defer seatMoves.Unlock()
	f.mu.Lock()
	r := f.role(name)
	if r == nil {
		f.mu.Unlock()
		return "", fmt.Errorf("%s is not in the team any more", Title(name))
	}
	stop := append([]*Member(nil), r.copies...)
	if r.parked != nil {
		stop = append(stop, r.parked)
	}
	hi, lo := 1, 1
	if w := f.def.Workers[into]; into != "" && w != nil {
		hi, lo = w.Highest, w.Lowest
	}
	f.mu.Unlock()
	for _, m := range stop {
		m.shutdown()
	}
	retired, err := f.retiredFolder(name)
	if err != nil {
		return "", err
	}
	// Before the folder is made: one left without its seat refuses the next try.
	if into != "" {
		if err := f.joinNotes(name, into); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(filepath.Join(retired, "agents"), 0o755); err != nil {
		return "", err
	}
	move := func(from, to string) error {
		if _, err := os.Stat(from); err != nil {
			return nil
		}
		return os.Rename(from, to)
	}
	if err := move(f.notesPath(name), filepath.Join(retired, "notes.json")); err != nil {
		return "", err
	}
	agents := agentLogs(f.dir)
	if err := f.log.retire(name, filepath.Join(retired, "agents"), func() error {
		entries, _ := os.ReadDir(agents)
		for _, e := range entries {
			n := e.Name()
			if isSeatLog(n, name) {
				if err := move(filepath.Join(agents, n), filepath.Join(retired, "agents", n)); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			f.log.restore(name) // the seat stays
		}
	}()
	f.mu.Lock()
	if ms := f.st.Members[name]; ms != nil {
		err = store.WriteJSON(filepath.Join(retired, "state.json"), ms)
	}
	f.mu.Unlock()
	if err != nil {
		return "", err
	}
	if err := writeRemoved(retired); err != nil {
		return "", err
	}
	if err := move(filepath.Join(DefDir(f.Project), "workers", name), filepath.Join(retired, "worker")); err != nil {
		return "", err
	}
	if into != "" && raise {
		if err := ofs.SetScale(DefDir(f.Project), into, lo, hi+1); err != nil {
			os.Rename(filepath.Join(retired, "worker"), filepath.Join(DefDir(f.Project), "workers", name))
			return "", err
		}
	}
	if err := f.Reload(); err != nil {
		return "", err
	}
	f.mu.Lock()
	delete(f.st.Members, name)
	delete(f.st.Pins, name)
	f.st.Order = removeName(f.st.Order, name)
	if f.st.Folds == nil {
		f.st.Folds = map[string]string{}
	}
	if f.st.Folds[name] != "yes" {
		// Put back by hand, it is not asked about again.
		f.st.Folds[name] = "removed"
	}
	delete(f.holds, name)
	delete(f.fails, name)
	delete(f.lastDemand, name)
	delete(f.msgWait, name)
	for k := range f.lineAt {
		if strings.HasPrefix(k, name+"/") {
			delete(f.lineAt, k)
		}
	}
	for _, m := range stop {
		delete(f.busy, m.Copy)
	}
	f.saveState()
	f.mu.Unlock()
	f.wakeScale()
	return filepath.Base(retired), nil
}

// isSeatLog says whether an agents' log belongs to role or to a copy of it,
// as role.events-2026-12.jsonl and role-2-2026-12.jsonl do.
func isSeatLog(file, role string) bool {
	seat := logSeat(file)
	r, _, ok := splitCopy(seat)
	return seat == role || ok && r == role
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
// from. A note that joined before, when the seat was removed, put back and
// is removed again, does not join twice.
func (f *Factory) joinNotes(near, into string) error {
	f.notesMu.Lock()
	defer f.notesMu.Unlock()
	from, err := f.ReadNotes(near)
	if err != nil || len(from) == 0 {
		return err
	}
	ns, err := f.ReadNotes(into)
	if err != nil {
		return err
	}
	n := 1
	type note struct{ text, at string }
	have := map[note]bool{}
	for _, x := range ns {
		have[note{x.Text, x.At}] = true
		if k := idNum(x.ID); k >= n {
			n = k + 1
		}
	}
	mark := "(from " + Title(near) + ") "
	for _, x := range from {
		if have[note{mark + x.Text, x.At}] {
			continue
		}
		ns = append(ns, Note{ID: fmt.Sprintf("N-%d", n), Text: mark + x.Text, At: x.At})
		n++
	}
	if err := store.WriteJSON(f.notesPath(into), ns); err != nil {
		return errors.New("the notes could not be joined: " + err.Error())
	}
	return nil
}

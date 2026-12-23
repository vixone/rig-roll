package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"rigroll/internal/store"
)

// Put back: a seat that Remove this seat or a fold took out of the team
// comes back from .rig-roll/retired/<folder>/ with what retireSeat moved
// there: its folder, notes, logs and state record. The blueprint does not
// change, so no stage names the seat.

// seatMoves keeps two moves of a seat's files, out of a team or back into
// it, from running at once.
var seatMoves sync.Mutex

// renameSeat moves one of a seat's files on its way back; a test makes it
// fail.
var renameSeat = os.Rename

// RemovedSeat is one removed seat, as Settings, Members lists it.
type RemovedSeat struct {
	Folder      string `json:"folder"` // under .rig-roll/retired/
	Name        string `json:"name"`   // the seat's name in the team
	DisplayName string `json:"displayName"`
	At          string `json:"at"` // when it was removed
}

// removedList is removed.json: what retireSeat moved, so that a file which
// has gone since can be named. Seats removed before it came in have none.
type removedList struct {
	At    string   `json:"at"`
	Files []string `json:"files"` // relative to the retired folder
}

// A second removal under the same name goes to <name>~2, and so on.
var retiredAgainRE = regexp.MustCompile(`~\d+$`)

// RetiredName is the seat's name for a folder in retired/.
func RetiredName(folder string) string { return retiredAgainRE.ReplaceAllString(folder, "") }

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// retiredFolder is where a seat's files go when it is removed. An earlier
// seat of that name stays where it is and can still be put back; a folder
// that holds no seat is not rig-roll's to fill.
func (f *Factory) retiredFolder(name string) (string, error) {
	base := filepath.Join(f.dir, "retired", name)
	dir := base
	for n := 2; exists(dir); n++ {
		if !isFile(filepath.Join(dir, "worker", "worker.md")) {
			return "", fmt.Errorf("%s is already there; move it away first", dir)
		}
		dir = fmt.Sprintf("%s~%d", base, n)
	}
	return dir, nil
}

// writeRemoved writes removed.json for the files now in a retired folder.
func writeRemoved(retired string) error {
	l := removedList{At: now(), Files: []string{}}
	if isFile(filepath.Join(retired, "notes.json")) {
		l.Files = append(l.Files, "notes.json")
	}
	entries, _ := os.ReadDir(filepath.Join(retired, "agents"))
	for _, e := range entries {
		l.Files = append(l.Files, "agents/"+e.Name())
	}
	return store.WriteJSON(filepath.Join(retired, "removed.json"), l)
}

// RemovedSeats lists the seats that were removed and are not back, the
// newest removal first.
func (f *Factory) RemovedSeats() []RemovedSeat {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.removedSeats()
}

// removedSeats is RemovedSeats with f.mu held.
func (f *Factory) removedSeats() []RemovedSeat {
	root := filepath.Join(f.dir, "retired")
	entries, _ := os.ReadDir(root)
	var out []RemovedSeat
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		worker, state := exists(filepath.Join(dir, "worker")), filepath.Join(dir, "state.json")
		if !e.IsDir() || !worker && !exists(state) {
			continue
		}
		name := RetiredName(e.Name())
		if !worker && f.def.Workers[name] != nil {
			continue // a removal that failed midway: the seat is in the team
		}
		s := RemovedSeat{Folder: e.Name(), Name: name, DisplayName: Title(name)}
		var ms MemberState
		if ok, err := store.ReadJSON(state, &ms); ok && err == nil && ms.DisplayName != "" {
			s.DisplayName = ms.DisplayName
		}
		var l removedList
		if ok, err := store.ReadJSON(filepath.Join(dir, "removed.json"), &l); ok && err == nil {
			s.At = l.At
		}
		if s.At == "" {
			st, err := os.Stat(state)
			if err != nil {
				st, err = os.Stat(dir)
			}
			if err == nil {
				s.At = st.ModTime().UTC().Format(time.RFC3339)
			}
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}

// seatFile is one file or folder of a seat on its way back.
type seatFile struct{ from, to string }

// checkRetired looks at everything a put back needs before anything moves:
// the seat's state record and the moves to make, or in plain words why not.
func (f *Factory) checkRetired(s RemovedSeat) (*MemberState, []seatFile, error) {
	no := func(why string, a ...any) (*MemberState, []seatFile, error) {
		return nil, nil, fmt.Errorf("%s cannot be put back: %s Nothing was moved.", s.DisplayName, fmt.Sprintf(why, a...))
	}
	workers := filepath.Join(DefDir(f.Project), "workers", s.Name)
	f.mu.Lock()
	taken := f.role(s.Name) != nil || f.def.Workers[s.Name] != nil
	f.mu.Unlock()
	if taken || exists(workers) {
		return no("the team has a seat called %s already. Remove that one first.", s.Name)
	}
	retired := filepath.Join(f.dir, "retired", s.Folder)
	where := ".rig-roll/retired/" + s.Folder + "/"
	if !isFile(filepath.Join(retired, "worker", "worker.md")) {
		return no("worker/worker.md is missing from %s.", where)
	}
	var ms *MemberState
	ok, err := store.ReadJSON(filepath.Join(retired, "state.json"), &ms)
	switch {
	case !ok && err == nil:
		return no("state.json is missing from %s.", where)
	case err != nil || ms == nil:
		return no("state.json in %s cannot be read.", where)
	}
	var l removedList
	if _, err := store.ReadJSON(filepath.Join(retired, "removed.json"), &l); err != nil {
		return no("removed.json in %s cannot be read.", where)
	}
	var missing []string
	for _, p := range l.Files {
		if !isFile(filepath.Join(retired, filepath.FromSlash(p))) {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		is := "is"
		if len(missing) > 1 {
			is = "are"
		}
		return no("%s %s missing from %s.", strings.Join(missing, ", "), is, where)
	}

	var files []seatFile
	if p := filepath.Join(retired, "notes.json"); exists(p) {
		files = append(files, seatFile{p, f.notesPath(s.Name)})
	}
	logs, err := os.ReadDir(filepath.Join(retired, "agents"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return no("%s", strings.TrimRight(err.Error(), ".")+".")
	}
	to, going := agentLogs(f.dir), map[string]bool{}
	for _, e := range logs {
		going[filepath.Join(to, e.Name())] = true
	}
	for _, e := range logs {
		if e.Name() == ".DS_Store" {
			continue
		}
		p := filepath.Join(to, e.Name())
		// A seat removed before logs were kept by month has them under
		// their old names; they get the month they were last written in.
		if _, _, old := oldLogName(e.Name()); old && !e.IsDir() && !hasMonth(e.Name()) {
			fi, err := e.Info()
			if err == nil {
				p, err = freeMonthName(to, e.Name(), fi.ModTime(), going)
			}
			if err != nil {
				return no("%s", strings.TrimRight(err.Error(), ".")+".")
			}
			going[p] = true
		}
		files = append(files, seatFile{filepath.Join(retired, "agents", e.Name()), p})
	}
	// The seat's folder goes last: with it the seat is in the team.
	files = append(files, seatFile{filepath.Join(retired, "worker"), workers})
	for _, m := range files {
		if exists(m.to) {
			rel, _ := filepath.Rel(f.Project, m.to)
			return no("%s is there already. Move it away first.", filepath.ToSlash(rel))
		}
	}
	return ms, files, nil
}

// moveSeat makes the moves, all or none, and returns how to undo them.
func moveSeat(files []seatFile) (undo func() error, err error) {
	var moved []seatFile
	undo = func() error {
		var errs []error
		for i := len(moved) - 1; i >= 0; i-- {
			errs = append(errs, renameSeat(moved[i].to, moved[i].from))
		}
		return errors.Join(errs...)
	}
	for _, m := range files {
		err := os.MkdirAll(filepath.Dir(m.to), 0o755)
		if err == nil {
			err = renameSeat(m.from, m.to)
		}
		if err != nil {
			return nil, errors.Join(err, undo())
		}
		moved = append(moved, m)
	}
	return undo, nil
}

// PutBackSeat puts a removed seat back in the team as it was, under its
// folder in .rig-roll/retired/. by is "owner" or "lead"; the Lead says why,
// and its line in the team's activity comes from the table of actions.
func (f *Factory) PutBackSeat(by, folder, why string) (string, error) {
	if by == "lead" && strings.TrimSpace(why) == "" {
		return "", errors.New("Say why, in a few plain words (reason); the owner reads it.")
	}
	seatMoves.Lock()
	defer seatMoves.Unlock()
	folder = strings.TrimSpace(folder)
	var s RemovedSeat
	var known []string
	for _, x := range f.RemovedSeats() {
		if x.Folder == folder {
			s = x
		}
		known = append(known, x.Folder)
	}
	if s.Folder == "" {
		if len(known) == 0 {
			return "", errors.New("This team has no removed seat to put back.")
		}
		return "", fmt.Errorf("There is no removed seat %q. The removed seats are: %s.", folder, strings.Join(known, ", "))
	}
	ms, files, err := f.checkRetired(s)
	if err != nil {
		return "", err
	}
	failed := func(err error) error {
		return fmt.Errorf("%s could not be put back, and its files stay in .rig-roll/retired/%s/: %s", s.DisplayName, s.Folder, err.Error())
	}
	undo, err := f.log.putBack(s.Name, func() (func() error, error) { return moveSeat(files) })
	if err != nil {
		return "", failed(err)
	}
	f.mu.Lock()
	f.st.Members[s.Name] = ms
	f.mu.Unlock()
	_, err = f.moveRules(s.Name)
	if err == nil {
		err = f.Reload()
	}
	if err != nil {
		f.mu.Lock()
		delete(f.st.Members, s.Name)
		f.saveState()
		f.mu.Unlock()
		return "", failed(errors.Join(err, undo()))
	}
	f.loadSeatEvents(s.Name)

	// What is left are rig-roll's own records of the removal. Anything else
	// in the folder is not rig-roll's, and stays.
	dir := filepath.Join(f.dir, "retired", s.Folder)
	for _, p := range []string{"state.json", "removed.json", "agents/.DS_Store", "agents", ".DS_Store", ""} {
		os.Remove(filepath.Join(dir, p))
	}

	text := "You put " + s.DisplayName + " back."
	if by == "lead" {
		text = fmt.Sprintf("The Lead put %s back: %s", s.DisplayName, strings.TrimSuffix(strings.TrimSpace(why), ".")+".")
	}
	f.mu.Lock()
	if f.st.Folds == nil {
		f.st.Folds = map[string]string{}
	}
	if f.st.Folds[s.Name] == "" {
		f.st.Folds[s.Name] = "removed" // the fold card does not ask about it again
	}
	f.scaleLogLine(s.Name, text)
	f.saveState()
	lead := f.def.Foreman
	f.mu.Unlock()
	if by != "lead" {
		f.emit(Event{Kind: "note", Member: lead, Text: text})
	}
	f.wakeScale()
	f.changed()
	return s.DisplayName + " is back in the team as it was. No stage of the blueprint names it, so it gets work only when someone writes to it.", nil
}

// loadSeatEvents gives the page a seat's earlier chat again when the hub
// was restarted since the removal; without a restart it has it still.
func (f *Factory) loadSeatEvents(name string) {
	var old []Event
	for _, line := range tailEvents(agentLogs(f.dir), name, 2000) {
		var e Event
		if json.Unmarshal(line, &e) == nil {
			old = append(old, e)
		}
	}
	f.log.addOld(name, old)
}

// addOld adds a member's events from its file, without writing them to the
// file again. The ones the log holds already are left out.
func (l *eventLog) addOld(member string, old []Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	type key struct{ kind, copy, id, text, at string }
	of := func(e Event) key { return key{e.Kind, e.Copy, e.ID, e.Text, e.At} }
	have := map[key]bool{}
	for _, e := range l.events {
		if e.Member == member {
			have[of(e)] = true
		}
	}
	for _, e := range old {
		if have[of(e)] {
			continue
		}
		l.seq++
		e.Seq = l.seq
		l.events = append(l.events, e)
	}
	if len(l.events) > keepEvents {
		l.events = append([]Event(nil), l.events[len(l.events)-keepEvents/2:]...)
	}
	for c := range l.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

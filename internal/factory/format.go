package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/store"
)

// The saved files' format (task-architecture design §3.2). Every item file
// and state.json carry a number; a file without one is format 1. A build that
// changes what a saved field means raises FileFormat by one and adds a step to
// upgradeSteps. A team with a lower number is backed up and upgraded once,
// when it opens; a team with a higher one does not open, and nothing is
// written.
//
// The files in items/archive/ keep the number they had when they were moved
// there: a later build that changes what a field means reads the old form
// there too (readArchived).

// FileFormat is the format this rig-roll writes, and the newest it reads.
const FileFormat = 6

// upgradeSteps take a team's files from one format to the next, by the
// format they start from. Every step can run again over its own half-done
// work: what is at the new format already is passed over.
var upgradeSteps = map[int]func(u *upgrade) error{
	1: (*upgrade).toFormat2,
	2: (*upgrade).toFormat3,
	3: (*upgrade).toFormat4, // laneupgrade.go
	4: (*upgrade).toFormat5,
	5: (*upgrade).toFormat6,
}

// formatOf reads only the format number of a saved file.
func formatOf(b []byte) (int, error) {
	var v struct {
		Format *int `json:"format"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return 0, err
	}
	if v.Format == nil {
		return 1, nil
	}
	return *v.Format, nil
}

// parseItem reads an item file, or says why it is damaged.
func parseItem(b []byte) (*Item, error) {
	var it Item
	if err := json.Unmarshal(b, &it); err != nil {
		return nil, err
	}
	if it.ID == "" {
		return nil, errors.New("it has no id")
	}
	return &it, nil
}

// itemFiles are the names of the item files in a team's items folder.
func itemFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "items"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// readFormat is the lowest format among a team's files; 0 for a team that
// has none yet. It fails, and writes nothing, on a file from a newer
// rig-roll, on a state.json that does not parse and on a file that cannot
// be read. An item file that does not parse is left for loadItems.
func readFormat(dir string) (int, error) {
	low := 0
	see := func(n int) error {
		if n > FileFormat {
			return fmt.Errorf("This team's files are from a newer rig-roll (format %d; this one reads up to %d). Update rig-roll.", n, FileFormat)
		}
		if low == 0 || n < low {
			low = max(n, 1)
		}
		return nil
	}
	state := filepath.Join(dir, "state.json")
	b, err := os.ReadFile(state)
	noState := errors.Is(err, fs.ErrNotExist)
	if err != nil && !noState {
		return 0, err
	}
	if !noState {
		n, err := formatOf(b)
		if err != nil {
			return 0, fmt.Errorf("%s is damaged: %w", state, err)
		}
		if err := see(n); err != nil {
			return 0, err
		}
	}
	names, err := itemFiles(dir)
	if err != nil {
		return 0, err
	}
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, "items", name))
		if err != nil {
			return 0, err
		}
		n, err := formatOf(b)
		if err != nil {
			continue
		}
		if _, bad := parseItem(b); bad != nil && n <= FileFormat {
			continue
		}
		if err := see(n); err != nil {
			return 0, err
		}
	}
	if noState {
		// Logs of format 1 with no state beside them are still upgraded.
		for _, old := range []string{"moves.log", "agents"} {
			if _, err := os.Stat(filepath.Join(dir, old)); err == nil {
				low = 1
			}
		}
	}
	return low, nil
}

// upgrade is one team's files on their way to FileFormat.
type upgrade struct {
	dir string
	// def is the team's definition, and git whether its project has git:
	// they say which lanes the team has.
	def *ofs.Factory
	git bool
	// at, set by a test, is called before every change to a file.
	at func(what string)
	// gone are the fields of state.json no step's format has any more;
	// they go with its last write.
	gone []string
}

func (u *upgrade) next(what string) {
	if u.at != nil {
		u.at(what)
	}
}

// upgradeMark names the backup of an upgrade under way, so that a run after
// a crash keeps the backup of the untouched files and makes no second one.
func upgradeMark(dir string) string { return filepath.Join(dir, "backups", "upgrading") }

// run brings the files to FileFormat: first the backup, then every step in
// order, state.json last. After a crash the next start runs it again.
func (u *upgrade) run() error {
	from, err := readFormat(u.dir)
	if err != nil {
		return err
	}
	if from == 0 || from >= FileFormat {
		// Nothing to do. A crash after the last write left the mark.
		os.Remove(upgradeMark(u.dir))
		return nil
	}
	start := time.Now()
	kept, err := u.backup(from)
	if err != nil {
		return fmt.Errorf("This team's files need an upgrade to format %d, and the backup before it could not be made, so nothing was changed: %w", FileFormat, err)
	}
	for n := from; n < FileFormat; n++ {
		if err := upgradeSteps[n](u); err != nil {
			return u.failed(kept, err)
		}
	}
	state := filepath.Join(u.dir, "state.json")
	if b, err := os.ReadFile(state); err == nil {
		u.next("state.json")
		if err := setFields(state, b, FileFormat, nil, u.gone); err != nil {
			return u.failed(kept, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return u.failed(kept, err)
	}
	u.next("mark")
	if err := os.Remove(upgradeMark(u.dir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return u.failed(kept, err)
	}
	log.Printf("%s: the files were upgraded from format %d to %d in %s; the backup is %s", u.dir, from, FileFormat, time.Since(start).Round(time.Millisecond), kept)
	return nil
}

func (u *upgrade) failed(kept string, err error) error {
	return fmt.Errorf("This team's files could not be upgraded to format %d: %w\nThe next start goes on with it. The files as they were are in %s.", FileFormat, err, kept)
}

// backup copies items/ (not the archive), state.json and the moves logs to
// backups/format-<from>-<UTC time>/, or finds the copy an upgrade that was
// cut short made. The copy has that name only once it is whole.
func (u *upgrade) backup(from int) (string, error) {
	base, mark := filepath.Join(u.dir, "backups"), upgradeMark(u.dir)
	prefix := fmt.Sprintf("format-%d-", from)
	if b, err := os.ReadFile(mark); err == nil {
		name := strings.TrimSpace(string(b))
		if name == filepath.Base(name) && strings.HasPrefix(name, prefix) {
			if fi, err := os.Stat(filepath.Join(base, name)); err == nil && fi.IsDir() {
				return filepath.Join(base, name), nil
			}
		}
	}
	old, _ := filepath.Glob(filepath.Join(base, "format-*.partial"))
	for _, p := range old {
		os.RemoveAll(p)
	}
	name := prefix + time.Now().UTC().Format("20060102T150405Z")
	for n := 2; ; n++ {
		if _, err := os.Stat(filepath.Join(base, name)); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return "", err
		}
		name = fmt.Sprintf("%s%s-%d", prefix, time.Now().UTC().Format("20060102T150405Z"), n)
	}
	final := filepath.Join(base, name)
	u.next("backup mark")
	if err := store.WriteFile(mark, []byte(name+"\n")); err != nil {
		return "", err
	}
	if err := u.copyTo(final + ".partial"); err != nil {
		os.RemoveAll(final + ".partial")
		os.Remove(mark)
		return "", err
	}
	u.next("backup done")
	if err := os.Rename(final+".partial", final); err != nil {
		os.RemoveAll(final + ".partial")
		os.Remove(mark)
		return "", err
	}
	return final, nil
}

func (u *upgrade) copyTo(to string) error {
	files := []string{"state.json", "moves.log"}
	moves, _ := filepath.Glob(filepath.Join(u.dir, "logs", "moves-*.jsonl"))
	for _, p := range moves {
		files = append(files, filepath.Join("logs", filepath.Base(p)))
	}
	err := filepath.WalkDir(filepath.Join(u.dir, "items"), func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(u.dir, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel == filepath.Join("items", "archive") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".tmp") { // a write a crash cut short
			files = append(files, rel)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	for _, rel := range files {
		b, err := os.ReadFile(filepath.Join(u.dir, rel))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		u.next("backup " + rel)
		if err := store.WriteFile(filepath.Join(to, rel), b); err != nil {
			return err
		}
	}
	return nil
}

// toFormat2 splits the moves log by month, puts the agents' logs under
// their month and gives every item its number.
func (u *upgrade) toFormat2() error {
	if err := u.splitMoves(); err != nil {
		return err
	}
	if err := u.moveAgentLogs(); err != nil {
		return err
	}
	return u.eachItem(2, func(*Item, []byte) (map[string]json.RawMessage, error) { return nil, nil })
}

// toFormat5 only gives the files the number: from here on done tasks move to
// items/archive/, which an older rig-roll does not look into.
func (u *upgrade) toFormat5() error {
	return u.eachItem(5, func(*Item, []byte) (map[string]json.RawMessage, error) { return nil, nil })
}

// toFormat6 only gives the files the number: from here on a task may be
// handed to another team (away.go), which an older rig-roll would start.
func (u *upgrade) toFormat6() error {
	return u.eachItem(6, func(*Item, []byte) (map[string]json.RawMessage, error) { return nil, nil })
}

// eachItem gives every item file below format n that number, and the fields
// set returns for it, given the task and its file.
func (u *upgrade) eachItem(n int, set func(it *Item, b []byte) (map[string]json.RawMessage, error)) error {
	names, err := itemFiles(u.dir)
	if err != nil {
		return err
	}
	for _, name := range names {
		p := filepath.Join(u.dir, "items", name)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		it, bad := parseItem(b)
		if bad != nil {
			continue // left as it is: loadItems puts it in items/damaged/
		}
		if has, err := formatOf(b); err != nil || has >= n {
			continue
		}
		u.next("items/" + name)
		fields, err := set(it, b)
		if err != nil {
			return err
		}
		if err := setFields(p, b, n, fields, nil); err != nil {
			return err
		}
	}
	return nil
}

// toFormat3 moves the order of the line from state.json into the tasks: a
// task's rank (Item.Rank) is its place among the tasks that ran and those in
// line, the running ones first, as the last start put them. The lists are
// only read here and leave state.json with its last write, so a second run
// gives the same ranks. A task whose lane is out of the line gets none, and
// one the lists missed gets its rank when the team opens (seatLanes).
func (u *upgrade) toFormat3() error {
	var st struct {
		Queue   []string `json:"queue"`
		Active  []string `json:"active"`
		Running string   `json:"running"`
	}
	b, err := os.ReadFile(filepath.Join(u.dir, "state.json"))
	if err == nil {
		err = json.Unmarshal(b, &st)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	ranks := map[string]int{}
	for _, id := range append(append([]string{st.Running}, st.Active...), st.Queue...) {
		if id != "" && ranks[id] == 0 {
			ranks[id] = len(ranks) + 1
		}
	}
	u.gone = append(u.gone, "queue", "active", "running")
	return u.eachItem(3, func(it *Item, _ []byte) (map[string]json.RawMessage, error) {
		if ranks[it.ID] == 0 || !isTask(it) || parked(it.Lane) {
			return nil, nil
		}
		return map[string]json.RawMessage{"rank": json.RawMessage(fmt.Sprint(ranks[it.ID]))}, nil
	})
}

// setFields writes a saved file back with another number, some fields set
// and some gone, and every other field as it was, also those this rig-roll
// does not know.
func setFields(path string, b []byte, n int, set map[string]json.RawMessage, gone []string) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	if m == nil {
		m = map[string]json.RawMessage{}
	}
	for k, v := range set {
		m[k] = v
	}
	for _, k := range gone {
		delete(m, k)
	}
	m["format"] = json.RawMessage(fmt.Sprint(n))
	return store.WriteJSON(path, m)
}

package factory

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Damaged item files (task-architecture design §3.2): a file in items/ that
// does not parse is moved to items/damaged/, never written over, and the
// owner gets one card that lists such files.

func damagedDir(dir string) string { return filepath.Join(dir, "items", "damaged") }

// setDamagedAside moves a damaged item file to items/damaged/.
func (f *Factory) setDamagedAside(name string) error {
	to := damagedDir(f.dir)
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	base := strings.TrimSuffix(name, ".json")
	p := filepath.Join(to, name)
	for n := 2; ; n++ {
		if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return err
		}
		p = filepath.Join(to, fmt.Sprintf("%s.%d.json", base, n))
	}
	return os.Rename(filepath.Join(f.dir, "items", name), p)
}

// offerDamaged puts the damaged files the owner was not told of on a card:
// on the open one, or on a new one. It looks at the folder, so files a
// crash moved before their card was made are told too. Call before the
// factory runs.
func (f *Factory) offerDamaged() {
	entries, _ := os.ReadDir(damagedDir(f.dir))
	told := map[string]bool{}
	for _, n := range f.st.Damaged {
		told[n] = true
	}
	var here, fresh []string // names, sorted by ReadDir
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		here = append(here, e.Name())
		if !told[e.Name()] {
			fresh = append(fresh, e.Name())
		}
	}
	f.st.Damaged = here // a file taken out is told again if it comes back
	if len(fresh) == 0 {
		return
	}
	it, d := f.damagedCard()
	if d == nil {
		id := f.nextID("C")
		f.nextIDSaved()
		it = &Item{ID: id, Kind: "team", Member: f.def.Foreman, Title: "Damaged task files", State: "open", Created: now()}
		d = &Decision{Kind: "damaged"}
	} else {
		var files []string
		for _, n := range here {
			if inList(d.Listed, n) || inList(fresh, n) {
				files = append(files, n)
			}
		}
		fresh = files
	}
	d.Listed = fresh
	d.Question = fmt.Sprintf("%d saved %s could not be read and %s moved to .rig-roll/items/damaged/. Close this card?", len(fresh), plural2(len(fresh), "file", "files"), plural2(len(fresh), "was", "were"))
	d.Evidence = nil
	for _, n := range fresh {
		why := ""
		if b, err := os.ReadFile(filepath.Join(damagedDir(f.dir), n)); err != nil {
			why = ": " + err.Error()
		} else if _, err := parseItem(b); err != nil {
			why = ": " + err.Error()
		}
		d.Evidence = append(d.Evidence, n+why)
	}
	d.Evidence = append(d.Evidence,
		"These tasks are not in the lists now. Every other task is open as before, and a task's branch and folder are kept.",
		"To bring one back: stop rig-roll, repair the file or take an older one from .rig-roll/backups/, put it in .rig-roll/items/ and start rig-roll.",
		"Any answer closes this card. The files stay where they are.")
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: d.Question, At: now()})
	if d.ID == "" {
		f.items[it.ID] = it
		f.raiseCard(it, d)
		return
	}
	it.Summary = d.Question
	f.saveItem(it)
}

// damagedCard is the open card that lists damaged files, if there is one.
func (f *Factory) damagedCard() (*Item, *Decision) {
	for _, it := range f.items {
		for _, d := range it.Decisions {
			if d.Kind == "damaged" && d.Answer == "" && !d.Withdrawn {
				return it, d
			}
		}
	}
	return nil, nil
}

// nextIDSaved saves the counters before an item with the new id is written,
// so a crash in between does not give the id out twice. The files are not
// marked as told until their card is saved.
func (f *Factory) nextIDSaved() {
	damaged := f.st.Damaged
	f.st.Damaged = nil
	f.saveState()
	f.st.Damaged = damaged
}

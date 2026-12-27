package factory

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The archive (task-architecture design, §3.5): a task done for more than
// archiveAge moves from items/ to items/archive/ with its work items, in the
// daily sweep (tidy.go), and is neither loaded at start nor in f.items. Its
// files are read when a list, a search, the figures or an id asks for them.
// Done is final, so an archived task is only read: nothing changes its file.
//
// The files of one task move one by one, the task's own last, so what a
// crash leaves is a task in items/ whose work items are partly in the
// archive. Every look-up finds those, and the next sweep moves the rest.

const archiveAge = 30 * 24 * time.Hour

// GroupArchive is the tidy-up's group of what moves to the archive rather
// than being removed.
const GroupArchive = "archive"

func archiveDir(dir string) string { return filepath.Join(dir, "items", "archive") }

// readArchived reads one archived item in full, or gives nil.
func (f *Factory) readArchived(id string) *Item {
	if !itemIDRE.MatchString(id) {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(archiveDir(f.dir), id+".json"))
	if err != nil {
		return nil
	}
	it, err := parseItem(b)
	if err != nil || it.ID != id {
		return nil
	}
	it.Archived = true
	return it
}

// slim is what stays in memory of an archived item: what the lists, the
// figures and the look-ups of its id need, not its messages.
func slim(it *Item) *Item {
	c := *it
	s := &c
	s.Blocks, s.Decisions, s.Edits, s.Archived = nil, nil, nil, true
	if it.Run != nil {
		s.Run = &Run{Step: it.Run.Step, Base: it.Run.Base, Log: it.Run.Log}
	}
	if it.Check != nil {
		s.Check = &CheckResult{OK: it.Check.OK, At: it.Check.At}
	}
	return s
}

// find is the item with this id, also when it is in the archive: then it is
// a slim copy, and what is done to it is not saved. Call with f.mu held.
func (f *Factory) find(id string) *Item {
	if it := f.items[id]; it != nil {
		return it
	}
	if it := f.arch[id]; it != nil {
		return it
	}
	it := f.readArchived(id)
	if it == nil {
		return nil
	}
	return f.keepSlim(it)
}

func (f *Factory) keepSlim(it *Item) *Item {
	if f.arch == nil {
		f.arch = map[string]*Item{}
	}
	f.arch[it.ID] = slim(it)
	return f.arch[it.ID]
}

// inArchive says whether an item is in the archive. Call with f.mu held.
func (f *Factory) inArchive(id string) bool { return f.items[id] == nil && f.find(id) != nil }

// archivedOnly says whether an item is in the archive and has no other file.
// Call with f.mu held.
func (f *Factory) archivedOnly(id string, a aside) bool { return !a.damaged[id] && f.inArchive(id) }

// noItem refuses to change an item that is not in the lists: one in the
// archive is done for good. kind is "task" or "item". Call with f.mu held.
func (f *Factory) noItem(kind, id string) error {
	if f.inArchive(id) {
		return errDone(id)
	}
	return fmt.Errorf("There is no %s %s.", kind, id)
}

// closedTo refuses a message or a question about an archived task: its
// record takes no more words. Call with f.mu held.
func (f *Factory) closedTo(about string) error {
	if about == "" || !f.inArchive(about) {
		return nil
	}
	return fmt.Errorf("%s was done long ago and is in the archive: it can be read, not written to. Leave out about, or name an open task.", about)
}

// taskName says whether an id is a task's or a conversation's. In a team
// from before tasks, a few old work items have one too (WorkOld).
func taskName(id string) bool { return strings.HasPrefix(id, "T-") || strings.HasPrefix(id, "C-") }

// archivedIDs are the tasks and conversations in the archive, by file name. Call
// with f.mu held.
func (f *Factory) archivedIDs() []string {
	entries, _ := f.readDir("items", "archive")
	var out []string
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if ok && itemIDRE.MatchString(id) && taskName(id) && !inList(f.st.WorkOld, id) {
			out = append(out, id)
		}
	}
	return out
}

// loadArchive reads the archived tasks that are not in memory yet, for
// archived. Called without f.mu held.
func (f *Factory) loadArchive() {
	var fresh []string
	f.mu.Lock()
	for _, id := range f.archivedIDs() {
		if f.items[id] == nil && f.arch[id] == nil {
			fresh = append(fresh, id)
		}
	}
	f.mu.Unlock()
	for _, id := range fresh {
		if it := f.readArchived(id); it != nil {
			f.mu.Lock()
			f.keepSlim(it)
			f.mu.Unlock()
		}
	}
}

// archived are the archived tasks and conversations read by loadArchive.
// Call with f.mu held.
func (f *Factory) archived() []*Item {
	var out []*Item
	for id, it := range f.arch {
		if it.Kind == "conversation" && f.items[id] == nil {
			out = append(out, it)
		}
	}
	return out
}

// withArchived are all items in the lists and the archived tasks, for the
// figures. Call with f.mu held, after loadArchive.
func (f *Factory) withArchived() []*Item {
	out := f.archived()
	for _, it := range f.items {
		out = append(out, it)
	}
	return out
}

// doneAt is when an archived task was done.
func doneAt(it *Item) string {
	if it.LaneAt != "" {
		return it.LaneAt
	}
	return it.Updated
}

// Archived lists the archived tasks that hold every one of the words in
// their id, title, summary or messages (all of them when there are none),
// the last one done first: at most limit of them, and how many there are.
func (f *Factory) Archived(words string, limit int) ([]*ItemSummary, int) {
	return f.archivedList(words, limit, func(*Item) bool { return true })
}

// archivedList is Archived for the tasks keep holds for.
func (f *Factory) archivedList(words string, limit int, keep func(*Item) bool) ([]*ItemSummary, int) {
	f.loadArchive()
	f.mu.Lock()
	all := f.archived()
	f.mu.Unlock()
	sort.Slice(all, func(i, j int) bool {
		if a, b := doneAt(all[i]), doneAt(all[j]); a != b {
			return a > b
		}
		return newerItem(all[i], all[j])
	})
	want := strings.Fields(strings.ToLower(words))
	out, n := []*ItemSummary{}, 0
	for _, it := range all {
		if !keep(it) || len(want) > 0 && !holds(f.readArchived(it.ID), want) {
			continue
		}
		if n++; n <= limit {
			s := it.summary()
			s.Archived, s.PartOf = true, it.PartOf
			f.mu.Lock()
			s.Goal = f.goalView(it)
			f.mu.Unlock()
			out = append(out, s)
		}
	}
	return out, n
}

// holds says whether a task's words hold every one of want (lower case).
func holds(it *Item, want []string) bool {
	if it == nil {
		return false
	}
	var b strings.Builder
	for _, s := range []string{it.ID, it.Title, it.Summary} {
		b.WriteString(s + "\n")
	}
	if it.Run != nil {
		b.WriteString(it.Run.Request + "\n")
	}
	for _, x := range it.Blocks {
		b.WriteString(x.Text + "\n")
	}
	text := strings.ToLower(b.String())
	for _, w := range want {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// archiveShown is how many archived tasks the Lead reads at once.
const archiveShown = 30

// ArchiveList is task_list with archived true: the archived tasks that hold
// the words.
func (f *Factory) ArchiveList(words string) string {
	list, n := f.Archived(words, archiveShown)
	words = strings.TrimSpace(words)
	if n == 0 {
		if words != "" {
			return fmt.Sprintf("No archived task holds %q.", words)
		}
		return "No task is in the archive. A task moves there 30 days after it was done."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d archived %s", n, plural2(n, "task", "tasks"))
	if words != "" {
		fmt.Fprintf(&b, " with %q", words)
	}
	b.WriteString(", the last one done first. Each can be read (its file is .rig-roll/items/archive/<id>.json, its hand-overs are in .rig-roll/conversations/<id>/), not started again:")
	for _, s := range list {
		fmt.Fprintf(&b, "\n- %s %q: %s", s.ID, s.Title, oneLine(s.Summary))
	}
	if n > len(list) {
		fmt.Fprintf(&b, "\n%d more: give words to find one.", n-len(list))
	}
	return b.String()
}

// --- the move ---

// workItems are the ids of a task's work items in f.items, in order. Call
// with f.mu held.
func (f *Factory) workItems(id string) []string {
	var out []string
	for _, it := range f.items {
		if it.Parent == id && it.Kind == "work" {
			out = append(out, it.ID)
		}
	}
	sort.Strings(out)
	return out
}

// young says whether a task in items/ is not due for the archive: it is not
// done, or not for long enough. Call with f.mu held.
func (f *Factory) young(id string, a aside) bool {
	s := f.stands(id, a)
	return f.items[id] == nil || s.open != "" || s.stopped || s.since.IsZero() || tidyClock().Sub(s.since) < archiveAge
}

// archiveHeld says why a task that is due stays in items/ all the same, or
// "". Call with f.mu held.
func (f *Factory) archiveHeld(id string, a aside) string {
	if f.young(id, a) {
		return id + " is not done, or not for 30 days"
	}
	for _, x := range append(f.workItems(id), id) {
		if d := f.items[x].pending(); d != nil {
			return "card " + d.ID + " on " + x + " waits for an answer"
		}
	}
	for _, it := range f.items {
		if it.Kind == "conversation" && it.Lane != LaneDone && inList(it.Needs, id) {
			return it.ID + " names it as a task it needs"
		}
	}
	for _, t := range f.st.LeadQueue {
		if t.Task == id {
			return f.named("the Lead has a turn about it")
		}
	}
	for _, m := range f.members {
		if f.busy[m.Copy] == id || f.ending[m.Copy] == id {
			return f.workerLabel(m) + " is still on it"
		}
	}
	return ""
}

// settled says whether a task has nothing left that a sweep would look at:
// its hand-overs and pictures stay with its record.
func (o *Owned) settled() bool {
	return o.Folder == "" && o.GitRecord == "" && len(o.Branches)+len(o.Sessions)+len(o.Entries)+len(o.Costs)+len(o.Turns) == 0
}

// planArchive is I1 to I3: a task that has been done for long enough goes
// to the archive, its work items first and its own file last. It says
// whether the task goes.
func (f *Factory) planArchive(p *tidyPlan, id, why string, a aside) bool {
	f.mu.Lock()
	young, held, ids := f.young(id, a), f.archiveHeld(id, a), append(f.workItems(id), id)
	f.mu.Unlock()
	if young {
		return false
	}
	if held != "" {
		p.stay(GroupArchive, "items/"+id+".json", id, held, 0)
		return false
	}
	for _, x := range ids {
		p.drop(GroupArchive, "items/"+x+".json", id, why, 0, func() string {
			if f.items[x] == nil {
				return "it is not there"
			}
			if x == id && len(f.workItems(id)) > 0 {
				return "its work items go first"
			}
			return f.archiveHeld(id, a)
		}, func() error { return f.archive(x) })
	}
	return true
}

// archive moves one item's file to the archive and the item out of memory.
// Call with f.mu held.
func (f *Factory) archive(id string) error {
	it := f.items[id]
	to := filepath.Join(archiveDir(f.dir), id+".json")
	if _, err := os.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			err = fmt.Errorf("there is a file for %s in the archive already, so neither was changed", id)
		}
		return err
	}
	// Saved before the move, and counted once while both hold it
	// (mergedCount): a crash in between leaves the counts as they are.
	list := &f.st.MergedOld
	if it.Kind != "conversation" {
		list = &f.st.WorkOld
	}
	if (it.Kind == "conversation" && it.Result != nil && it.Result.Merged || it.Kind != "conversation" && taskName(id)) && !inList(*list, id) {
		*list = append(*list, id)
		if err := f.writeState(); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(archiveDir(f.dir), 0o755); err != nil {
		return err
	}
	if err := os.Rename(f.itemPath(id), to); err != nil {
		return err
	}
	it.Archived = true // whoever still holds it cannot write the file again
	delete(f.items, id)
	f.keepSlim(it)
	if it.Kind == "conversation" && it.PartOf == "" {
		f.archN++
	}
	return nil
}

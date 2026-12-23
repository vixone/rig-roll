package factory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"rigroll/internal/store"
)

// What a member keeps has four homes, so that a prompt carries only what
// is still true (docs/superpowers/specs/2026-12-22-flow-retro-memory-design.md,
// section 5):
//
//   - where each task stands is rig-roll's to say: the Lead gets "The line
//     now" at the start of a turn whenever it changed, and no note is needed;
//   - a rule is a note the owner made a rule: it is in every prompt in full;
//   - a note with an end names a task ("until T-9"): rig-roll removes it
//     when that task is merged;
//   - every other note is a plain note. The newest go into the prompt in
//     full up to NotesInPrompt; the rest are named by their first line and
//     read with note_list or found with note_search.

// NotesInPrompt is the most text of plain notes a prompt carries in full.
// Rules and notes with an end are always in full, and count against it.
const NotesInPrompt = 8000

// stubLen is how much of a note that is not in full the prompt shows.
const stubLen = 90

// AddNoteWith keeps a member's own note: one with an end, a rule it
// proposes, or both left out a plain note. until is the task whose merge
// ends the note. The member has it in its session, so its Pi goes on as it is.
func (f *Factory) AddNoteWith(member, text, until string, propose bool) (Note, error) {
	until = strings.ToUpper(strings.TrimSpace(until))
	if until != "" {
		f.mu.Lock()
		it := f.items[until]
		var err error
		switch {
		case it == nil || it.Kind != "conversation":
			err = fmt.Errorf("There is no task %s. until names the task whose merge ends the note, e.g. T-9.", until)
		case it.Lane == LaneDone:
			err = fmt.Errorf("%s is finished already, so a note that ends with it would be gone at once. Keep it as a plain note, or not at all.", until)
		}
		f.mu.Unlock()
		if err != nil {
			return Note{}, err
		}
	}
	return f.addNote(member, Note{Text: text, Until: until, Proposed: propose}, false)
}

// AddRule keeps a rule for a member: the owner's own words, in every
// prompt in full.
func (f *Factory) AddRule(member, text string) (Note, error) {
	return f.addNote(member, Note{Text: text, Rule: true}, true)
}

// RuleNote makes one of a member's notes a rule, or a plain note again.
// Only the owner does: a rule is the owner's voice in every turn.
func (f *Factory) RuleNote(member, id string, on bool) error {
	f.notesMu.Lock()
	ns := f.Notes(member)
	found := false
	for i := range ns {
		if ns[i].ID == id {
			found = true
			ns[i].Rule, ns[i].Proposed = on, false
			if on {
				ns[i].Until = ""
			}
		}
	}
	if !found {
		f.notesMu.Unlock()
		return fmt.Errorf("There is no note %s.", id)
	}
	err := store.WriteJSON(f.notesPath(member), ns)
	f.notesMu.Unlock()
	if err != nil {
		return err
	}
	f.restartWhenIdle(member)
	f.changed()
	return nil
}

// SearchNotes gives a member's notes that hold every word, newest first.
func (f *Factory) SearchNotes(member, words string) []Note {
	want := strings.Fields(strings.ToLower(words))
	var out []Note
	for _, n := range f.Notes(member) {
		text := strings.ToLower(n.ID + " " + n.Text + " " + n.Until)
		ok := true
		for _, w := range want {
			if !strings.Contains(text, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, n)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// NoteLine is one note as note_list and note_search print it.
func NoteLine(n Note) string {
	return n.ID + noteMark(n) + ": " + n.Text
}

func noteMark(n Note) string {
	switch {
	case n.Rule:
		return " (the owner's rule)"
	case n.Until != "":
		return " (until " + n.Until + " is merged)"
	}
	return ""
}

// notesEnded ends the notes that waited for a task, in every member's
// notes: a merged task takes its notes with it; a task that ended any
// other way leaves them as plain notes, since what they worked around is
// still there. The Lead is told at the start of its next turn. No Pi starts
// again for it.
func (f *Factory) notesEnded(task string) {
	if f.isClosed() {
		return
	}
	f.mu.Lock()
	it := f.items[task]
	merged := it != nil && it.Ended == EndMerged
	lead := f.def.Foreman
	f.mu.Unlock()
	files, _ := filepath.Glob(filepath.Join(f.dir, "notes", "*.json"))
	for _, path := range files {
		member := strings.TrimSuffix(filepath.Base(path), ".json")
		f.notesMu.Lock()
		ns := f.Notes(member)
		kept := make([]Note, 0, len(ns))
		var told []string
		for _, n := range ns {
			if n.Until != task {
				kept = append(kept, n)
				continue
			}
			if merged {
				told = append(told, fmt.Sprintf("Your note %s ended, because %s is merged: %s", n.ID, task, clip(n.Text, 200)))
				continue
			}
			n.Until = ""
			kept = append(kept, n)
			told = append(told, fmt.Sprintf("%s ended without a merge, so your note %s stays as a plain note. Remove it if it is no longer true.", task, n.ID))
		}
		var err error
		if len(told) > 0 {
			err = store.WriteJSON(path, kept)
		}
		f.notesMu.Unlock()
		if len(told) == 0 || err != nil {
			continue
		}
		for _, line := range told {
			f.emit(Event{Kind: "note", Member: member, Text: line})
		}
		if member == lead {
			f.mu.Lock()
			f.st.NotesTold = append(f.st.NotesTold, told...)
			f.saveState()
			f.mu.Unlock()
		}
	}
	f.changed()
}

// leadNotesLine gives the Lead, once, what happened to its notes since its
// last turn. The caller holds f.mu and saves the state.
func (f *Factory) leadNotesLine() string {
	if len(f.st.NotesTold) == 0 {
		return ""
	}
	line := strings.Join(f.st.NotesTold, "\n")
	f.st.NotesTold = nil
	return line
}

// leadLineNow gives the Lead where every open task stands, from rig-roll's
// own records, whenever that changed since the Lead was last told in this
// session. With it no note needs to say where a task is. The caller holds
// f.mu.
func (f *Factory) leadLineNow(lead *Member) string {
	if lead == nil {
		return ""
	}
	text := f.queueList()
	key := lead.sess().ID + "\x00" + text
	if key == f.leadLineKey {
		return ""
	}
	f.leadLineKey = key
	return "The line now, from rig-roll's records (it is told again whenever it changes, so keep no note of where a task stands):\n" + text
}

// writeNotes puts a member's notes into its prompt: rules first, then the
// notes in full that fit, then the rest by their first line.
func writeNotes(b *strings.Builder, ns []Note) {
	if len(ns) == 0 {
		return
	}
	full := map[string]bool{}
	left := NotesInPrompt
	for _, n := range ns {
		if n.Rule || n.Until != "" {
			full[n.ID] = true
			left -= len(n.Text)
		}
	}
	// The newest plain notes while there is room.
	for i := len(ns) - 1; i >= 0; i-- {
		n := ns[i]
		if full[n.ID] {
			continue
		}
		if len(n.Text) > left {
			break
		}
		full[n.ID] = true
		left -= len(n.Text)
	}
	line := func(n Note) {
		id := n.ID
		if n.Until != "" {
			id += ", until " + n.Until + " is merged"
		}
		fmt.Fprintf(b, "- (%s) %s\n", id, strings.ReplaceAll(strings.TrimSpace(n.Text), "\n", "\n  "))
	}
	var rules, notes, rest []Note
	for _, n := range ns {
		switch {
		case n.Rule:
			rules = append(rules, n)
		case full[n.ID]:
			notes = append(notes, n)
		default:
			rest = append(rest, n)
		}
	}
	if len(rules) > 0 {
		b.WriteString("\n## The owner's rules\n\nThe owner made these rules. They hold in every task until the owner changes them.\n\n")
		for _, n := range rules {
			line(n)
		}
	}
	if len(notes)+len(rest) == 0 {
		return
	}
	b.WriteString("\n## Your notes\n\n")
	for _, n := range notes {
		line(n)
	}
	if len(rest) > 0 {
		sort.SliceStable(rest, func(i, j int) bool { return idNum(rest[i].ID) > idNum(rest[j].ID) })
		fmt.Fprintf(b, "\nOlder notes, by their first words only (%d). Read one in full with note_list, or find notes with note_search:\n", len(rest))
		for _, n := range rest {
			first := strings.TrimSpace(n.Text)
			if i := strings.IndexByte(first, '\n'); i >= 0 {
				first = first[:i]
			}
			fmt.Fprintf(b, "- %s: %s\n", n.ID, clip(first, stubLen))
		}
	}
}

// addNote writes a new note with the next id; restart has the member's Pi
// start again with it.
func (f *Factory) addNote(member string, note Note, restart bool) (Note, error) {
	note.Text = strings.TrimSpace(note.Text)
	if note.Text == "" {
		return Note{}, errors.New("The note is empty.")
	}
	if len(note.Text) > noteLen {
		return Note{}, errors.New("A note is at most 4,000 characters. Keep notes short; name files instead of pasting them.")
	}
	f.notesMu.Lock()
	defer f.notesMu.Unlock()
	ns := f.Notes(member)
	if !note.Rule && plainNotes(ns) >= notesMax {
		return Note{}, errors.New("This member already has 100 notes, not counting the owner's rules. Remove some (note_remove, or team_notes for another member), or delete some in Settings, Notes.")
	}
	n := 1
	for _, x := range ns {
		if k := idNum(x.ID); k >= n {
			n = k + 1
		}
	}
	note.ID, note.At = fmt.Sprintf("N-%d", n), now()
	ns = append(ns, note)
	if err := os.MkdirAll(filepath.Dir(f.notesPath(member)), 0o755); err != nil {
		return Note{}, err
	}
	if err := store.WriteJSON(f.notesPath(member), ns); err != nil {
		return Note{}, err
	}
	said := "Kept a note (" + note.ID + "): "
	switch {
	case note.Rule:
		said = "A rule from you (" + note.ID + "): "
	case note.Proposed:
		said = "Proposes a rule (" + note.ID + "); make it one in Settings, Notes: "
	case note.Until != "":
		said = "Kept a note until " + note.Until + " is merged (" + note.ID + "): "
	}
	f.emit(Event{Kind: "note", Member: member, Text: said + clip(note.Text, 300)})
	if restart {
		f.restartWhenIdle(member)
	}
	return note, nil
}

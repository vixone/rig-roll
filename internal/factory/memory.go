package factory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"rigroll/internal/store"
)

// What a member keeps has four homes, so that a prompt carries only what
// is still true (flow design §5):
//
//   - where each task stands is rig-roll's to say: the Lead gets "The line
//     now" at the start of a turn whenever it changed, and no note is needed;
//   - a rule is the owner's, in the Rules section of the member's prompt
//     (rules.go);
//   - a note with an end names a task ("until T-9"): rig-roll removes it
//     when that task is merged;
//   - every other note is a plain note, read with note_list or found with
//     note_search.
//
// No note is in a prompt. A member's Pi is started again many times
// in one conversation, and Pi sends the whole of rig-roll's prompt again
// whenever any of it changed: in the team's first 399 such resends, 310
// came with a change in the notes, at about 16,000 tokens each for the
// Lead. A note that is kept, changed or ended must not change the prompt.

// AddNoteWith keeps a member's own note. until, when given, is the task
// whose merge ends the note. The member has it in its session, so its Pi goes on as it is.
func (f *Factory) AddNoteWith(member, text, until string) (Note, error) {
	until = strings.ToUpper(strings.TrimSpace(until))
	if until != "" {
		f.mu.Lock()
		it := f.find(until)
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
	return f.addNote(member, Note{Text: text, Until: until}, false)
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
	if n.Until != "" {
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
				told = append(told, fmt.Sprintf("Your note %s ended, because %s is merged: %s", n.ID, task, ClipRunes(n.Text, 200)))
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
	f.st.NotesTold, f.st.NotesSince = nil, ""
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

// addNote writes a new note with the next id. others says someone else
// than the member keeps it: see noteFromOthers.
func (f *Factory) addNote(member string, note Note, others bool) (Note, error) {
	note.Text = strings.TrimSpace(note.Text)
	if note.Text == "" {
		return Note{}, errors.New("The note is empty.")
	}
	if utf8.RuneCountInString(note.Text) > noteLen {
		return Note{}, fmt.Errorf("A note is at most %s characters. Keep notes short; name files instead of pasting them.", thousands(noteLen))
	}
	// Before notesMu: Named takes f.mu.
	full := f.Named("This member already has 100 notes. Remove some (note_remove, or team_notes for another member).")
	f.notesMu.Lock()
	defer f.notesMu.Unlock()
	ns, err := f.ReadNotes(member)
	if err != nil {
		return Note{}, err
	}
	if len(ns) >= notesMax {
		return Note{}, errors.New(full)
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
	if note.Until != "" {
		said = "Kept a note until " + note.Until + " is merged (" + note.ID + "): "
	}
	f.emit(Event{Kind: "note", Member: member, Text: said + ClipRunes(note.Text, 300)})
	if others {
		f.noteFromOthers(member, "A note was kept for you ("+note.ID+"): "+ClipRunes(note.Text, 300))
	}
	return note, nil
}

// noteFromOthers follows a change someone else made to a member's notes. A
// note is not in the prompt, and a restart would only put the same prompt
// into the session once more: the Lead, whose session is long, is told in a
// line at the start of its next turn, and the other members read their notes
// when a task starts.
func (f *Factory) noteFromOthers(member, line string) {
	f.mu.Lock()
	if member == f.def.Foreman {
		f.st.NotesTold = append(f.st.NotesTold, line)
		f.saveState()
	}
	f.mu.Unlock()
}

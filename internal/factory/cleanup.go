package factory

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"rigroll/internal/store"
)

// The notes clean-up. The retro's turn lists every member's notes,
// and the Lead's answer names, per member, the notes to remove and new ones
// that sum up what is worth keeping. rig-roll copies all notes to
// backups/notes-<UTC time>-<retro>/ and then writes each member's new list
// once. What it will write is saved in state.json together with the end of
// the Lead's turn, so a restart halfway goes on with the same lists. No Pi
// starts again for it: a member has its new list from its next session.

const (
	// notesMax is how many notes a member may keep; noteLen is the most characters of one.
	notesMax = 100
	noteLen  = 4000
	// cleanListMax is the most characters the list of notes takes in the
	// retro's turn, cleanNoteMax the most of one note.
	cleanListMax = 80000
	cleanNoteMax = 600
)

// noteClean is a clean-up under way.
type noteClean struct {
	N     int         `json:"n"`
	Dir   string      `json:"dir"` // the copies, from the state folder
	Seats []cleanSeat `json:"seats"`
	Left  []string    `json:"left,omitempty"` // what was left out, for the Lead
	// Failed is why files could not be written, for the owner.
	Failed string `json:"failed,omitempty"`
	// Prompts is why prompt cuts were not made, for the entry (slim.go).
	Prompts string `json:"prompts,omitempty"`
	// Title and Why are the retro's entry, without the figures.
	Title string `json:"title"`
	Why   string `json:"why"`
}

type cleanSeat struct {
	Role  string `json:"role"`
	Was   int    `json:"was"`
	Write bool   `json:"write,omitempty"`
	Notes []Note `json:"notes"` // the whole new list
}

// cleanCut, set by a test before Open, ends a clean-up before a step, as a
// stop of the hub would.
var cleanCut func(step string) bool

// noteSum tells a note from a later one that got the same id.
func noteSum(n Note) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(n.At+"\x00"+n.Text)))
}

// notesList is every member's notes for the retro's turn, and the sum of
// each note listed, by member and id. Members take turns with one note each,
// the oldest first, until the list is full.
func (f *Factory) notesList() (string, map[string]map[string]string) {
	f.mu.Lock()
	var roles, heads []string
	for _, r := range f.roles {
		roles = append(roles, r.Name)
		heads = append(heads, fmt.Sprintf("### %s (%s)", r.Name, f.memberName(r.Name)))
	}
	f.mu.Unlock()
	notes := make([][]Note, len(roles))
	lines := make([][]string, len(roles))
	full := make([]bool, len(roles))
	listed := map[string]map[string]string{}
	left := cleanListMax
	for i, role := range roles {
		ns, err := f.ReadNotes(role)
		if err != nil {
			heads[i] += ": " + err.Error() + "\n\n"
		} else {
			heads[i] += fmt.Sprintf(": %d %s\n\n", len(ns), plural2(len(ns), "note", "notes"))
		}
		left -= utf8.RuneCountInString(heads[i]) + 100 // and the line of what is not listed
		notes[i], listed[role] = ns, map[string]string{}
	}
	for more := true; more; {
		more = false
		for i, role := range roles {
			if full[i] || len(lines[i]) == len(notes[i]) {
				continue
			}
			n := notes[i][len(lines[i])]
			day, _, _ := strings.Cut(n.At, "T")
			line := fmt.Sprintf("- %s, %s%s: %s\n", n.ID, day, noteMark(n), ClipRunes(oneLine(n.Text), cleanNoteMax))
			size := utf8.RuneCountInString(line)
			if size > left {
				full[i] = true
				continue
			}
			left -= size
			lines[i], listed[role][n.ID] = append(lines[i], line), noteSum(n)
			more = true
		}
	}
	var b strings.Builder
	for i := range roles {
		b.WriteString(heads[i] + strings.Join(lines[i], ""))
		if out := len(notes[i]) - len(lines[i]); out > 0 {
			fmt.Fprintf(&b, "The newest %d are not listed here, because the list is full. They stay.\n", out)
		}
		b.WriteString("\n")
	}
	return b.String(), listed
}

const cleanAsk = "\n## The notes to clean up\n\n" +
	"Below are every member's notes, your own included. Which are still needed? Aim at about 10 per member. Worth keeping: how to run and test things, standing wishes of the owner, traps no code shows, and what an open task needs. Not worth keeping: what a finished task changed; git and the decisions log hold that. " +
	"A long note is cut here and ends in …; team_notes lists it in full.\n\n"

// cleanWords is cleanAsk, for an agent alone in words about its own notes.
// The caller does not hold f.mu.
func (f *Factory) cleanWords() string {
	f.mu.Lock()
	alone := f.alone()
	f.mu.Unlock()
	if !alone {
		return cleanAsk
	}
	return strings.NewReplacer("every member's notes, your own included", "your notes", "about 10 per member", "about 10", "team_notes lists", "note_list lists").Replace(cleanAsk)
}

var cleanForm = "\n\nnotes is the clean-up, by the seat names above: the ids to remove, and new notes that sum up what is worth keeping from them (at most " + thousands(noteLen) + " characters each). rig-roll saves a copy of all notes, then removes and adds. A note you do not name stays, and a member you do not name keeps all of them. If nothing is to go, leave notes out."

// salvageRetro reads a block that does not parse: a broken notes or prompts
// part costs neither the other nor the proposals, and broken proposals cost
// neither part.
func salvageRetro(block string) (a retroAnswer) {
	block, _, _ = strings.Cut(block, "\n```")
	to := map[string]any{"proposals": &a.Proposals, "last": &a.Last, "junk": &a.Junk, "notes": &a.Notes, "prompts": &a.Prompts}
	got := map[string]error{} // the keys met, and why one could not be read
	dec := json.NewDecoder(strings.NewReader(block))
	dec.Token() // {
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		if err != nil || !ok {
			break
		}
		into := to[key]
		if into == nil {
			into = new(json.RawMessage)
		}
		if got[key] = dec.Decode(into); got[key] != nil {
			break
		}
	}
	// Those behind the break are found by their names.
	for key, into := range to {
		if _, ok := got[key]; ok {
			continue
		}
		if _, rest, ok := strings.Cut(block, `"`+key+`"`); ok {
			if rest, ok = strings.CutPrefix(strings.TrimSpace(rest), ":"); ok {
				got[key] = json.NewDecoder(strings.NewReader(rest)).Decode(into)
			}
		}
	}
	if got["proposals"] != nil {
		a.Proposals = nil
	}
	if e := got["notes"]; e != nil {
		a.Notes, a.notesErr = nil, e
	}
	if e := got["prompts"]; e != nil {
		a.Prompts, a.promptsErr = nil, e
	}
	return a
}

// planClean works out the clean-up an answer asks for; nil when it asks for
// none. Call with f.notesMu and f.mu held.
func (f *Factory) planClean(n int, t *leadTurn, ans retroAnswer) *noteClean {
	if ans.notesErr == nil && (len(ans.Notes) == 0 || string(ans.Notes) == "null") {
		return nil
	}
	at := time.Now().UTC()
	c := &noteClean{N: n, Dir: filepath.Join("backups", fmt.Sprintf("notes-%s-%d", at.Format("20060102T150405Z"), n))}
	by := map[string]json.RawMessage{}
	err := ans.notesErr
	if err == nil {
		err = json.Unmarshal(ans.Notes, &by)
	}
	if err != nil {
		by = nil
		c.leave("the whole notes part, because it could not be read: %v", err)
	}
	for _, r := range f.roles {
		var ns []Note
		_, rerr := store.ReadJSON(f.notesPath(r.Name), &ns)
		s := cleanSeat{Role: r.Name, Was: len(ns)}
		if raw, ok := by[r.Name]; ok {
			delete(by, r.Name)
			name := f.memberName(r.Name)
			out, stay, err := cleanNotes(ns, raw, t.NotesListed[r.Name], at.Format(time.RFC3339))
			if rerr != nil {
				err = fmt.Errorf("its notes could not be read: %w", rerr)
			}
			if err != nil {
				c.leave("all of %s's part, so none of its notes changed: %v", name, err)
			} else {
				if len(stay) > 0 {
					c.leave("%s: %s", name, strings.Join(stay, "; "))
				}
				if out != nil {
					s.Write, s.Notes = true, out
				}
			}
		}
		c.Seats = append(c.Seats, s)
	}
	for _, name := range slices.Sorted(maps.Keys(by)) {
		c.leave("%q, because the team has no such member", ClipRunes(name, 80))
	}
	return c
}

func (c *noteClean) leave(form string, args ...any) {
	c.Left = append(c.Left, ClipRunes(oneLine(fmt.Sprintf(form, args...)), 500))
}

// cleanNotes is a member's list after its part of the answer; nil when
// nothing changes. stay says which notes the answer named stay, and why. An
// error changes nothing.
func cleanNotes(ns []Note, part json.RawMessage, listed map[string]string, at string) (out []Note, stay []string, err error) {
	var in struct {
		Remove []string `json:"remove"`
		Add    []string `json:"add"`
	}
	// A misspelt add must not lose what sums up the removed notes.
	dec := json.NewDecoder(strings.NewReader(string(part)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return nil, nil, fmt.Errorf("it could not be read: %w", err)
	}
	drop := map[string]bool{}
	for _, id := range in.Remove {
		id = strings.ToUpper(strings.TrimSpace(id))
		if listed[id] == "" {
			return nil, nil, fmt.Errorf("the turn listed no note %q", ClipRunes(id, 40))
		}
		drop[id] = true
	}
	top := 0
	for id := range listed {
		top = max(top, idNum(id))
	}
	var other []string
	out = []Note{}
	for _, n := range ns {
		top = max(top, idNum(n.ID))
		switch {
		case !drop[n.ID]:
		case noteSum(n) != listed[n.ID]:
			other = append(other, n.ID)
		default:
			continue
		}
		out = append(out, n)
	}
	if len(other) > 0 {
		stay = append(stay, strings.Join(other, ", ")+" "+plural2(len(other), "stays", "stay")+", because a new note has that id now")
	}
	for _, text := range in.Add {
		text = strings.TrimSpace(text)
		if text == "" || utf8.RuneCountInString(text) > noteLen {
			return nil, nil, fmt.Errorf("a new note is empty or longer than %s characters", thousands(noteLen))
		}
		top++
		out = append(out, Note{ID: fmt.Sprintf("N-%d", top), Text: text, At: at})
	}
	if n := len(out); len(in.Add) > 0 && n > notesMax {
		return nil, nil, fmt.Errorf("it would have %d notes, and %d is the most", n, notesMax)
	}
	if len(in.Add) == 0 && len(out) == len(ns) {
		return nil, stay, nil
	}
	return out, stay, nil
}

// cleanUp carries out the clean-up that is saved, from wherever a restart
// left it, and writes the retro's entry with its figures. Call with
// f.notesMu held, f.mu not.
func (f *Factory) cleanUp() {
	// The prompts first: their failure goes into the entry written here.
	if _, ended := f.applySlim(); !ended {
		return
	}
	f.mu.Lock()
	var c *noteClean
	if f.st.Retro != nil {
		c = f.st.Retro.Clean
	}
	f.mu.Unlock()
	if c == nil {
		return
	}
	cut := func(step string) bool { return cleanCut != nil && cleanCut(step) }
	// undo leaves a member's notes as they are.
	undo := func(s *cleanSeat) { s.Write, s.Notes = false, nil }
	fail := func(text string, seats ...*cleanSeat) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, s := range seats {
			undo(s)
		}
		c.Failed = strings.TrimSpace(c.Failed + " " + text)
		c.leave("%s", text)
		f.saveState()
	}
	if c.changes() {
		var all []*cleanSeat
		var err error
		for i := range c.Seats {
			s := &c.Seats[i]
			all = append(all, s)
			if cut("copy " + s.Role) {
				return
			}
			if err == nil {
				err = f.copyNotes(s.Role, c.Dir)
			}
		}
		if err != nil {
			fail("No note was changed, because the copy of the notes could not be saved first: "+sentence(err.Error()), all...)
		}
	}
	for i := range c.Seats {
		s := &c.Seats[i]
		if !s.Write {
			continue
		}
		if cut("write " + s.Role) {
			return
		}
		if err := store.WriteJSON(f.notesPath(s.Role), s.Notes); err != nil {
			fail(f.MemberName(s.Role)+"'s notes stay as they were, because the new ones could not be written: "+sentence(err.Error()), s)
		}
	}
	if cut("log") {
		return
	}
	figures := f.cleanFigures(c)
	f.cleanLog(c, figures)
	if cut("say") {
		return
	}
	said := c.Failed
	if c.changes() {
		said = strings.TrimSpace(fmt.Sprintf("Retro %d cleaned up the notes. %s To put %s back, copy its file from there to .rig-roll/notes/. %s", c.N, figures, f.Named("a member's notes"), said))
	} else if said != "" {
		// The number tells this retro's message from the last one's, so that a
		// fault that stays is said each time.
		said = fmt.Sprintf("Retro %d: %s", c.N, said)
	}
	if said != "" && !f.saidOnce(said) {
		kind := "note"
		if c.Failed != "" {
			kind = "error"
		}
		f.emit(Event{Kind: kind, Member: f.Lead(), Text: said})
	}
	if cut("end") {
		return
	}
	f.mu.Lock()
	if len(c.Left) > 0 {
		f.st.NotesTold = append(f.st.NotesTold, fmt.Sprintf("Retro %d's notes clean-up left out:\n- %s", c.N, strings.Join(c.Left, "\n- ")))
	}
	f.st.Retro.Clean = nil
	f.saveState()
	f.mu.Unlock()
}

func (c *noteClean) changes() bool {
	return slices.ContainsFunc(c.Seats, func(s cleanSeat) bool { return s.Write })
}

// copyNotes keeps a member's notes file in dir. A copy that is there is from
// before a restart and stays; a member without a file gets an empty list, so
// that a file written since is never taken for the old one.
func (f *Factory) copyNotes(role, dir string) error {
	to := filepath.Join(f.dir, dir, role+".json")
	if _, err := os.Stat(to); err == nil {
		return nil
	}
	b, err := os.ReadFile(f.notesPath(role))
	if errors.Is(err, os.ErrNotExist) {
		b, err = []byte("[]\n"), nil
	}
	if err != nil {
		return err
	}
	return store.WriteFile(to, b)
}

// cleanFigures is how many notes each member had and has, and where the copy
// is; "" when nothing changed.
func (f *Factory) cleanFigures(c *noteClean) string {
	if !c.changes() {
		return ""
	}
	var parts []string
	for _, s := range c.Seats {
		now := fmt.Sprintf("now %d", len(s.Notes))
		if !s.Write {
			now = "unchanged"
		}
		parts = append(parts, fmt.Sprintf("%s: %d, %s", f.MemberName(s.Role), s.Was, now))
	}
	return "Notes per member: " + strings.Join(parts, "; ") + ". The copy from before is in .rig-roll/" + filepath.ToSlash(c.Dir) + "/."
}

// cleanLog writes the retro's entry with the clean-up's figures, unless it is
// there from before a restart.
func (f *Factory) cleanLog(c *noteClean, figures string) {
	tail := figures
	if len(c.Left) > 0 {
		tail = strings.TrimSpace(tail + "\nLeft out of the notes clean-up: " + ClipRunes(strings.Join(c.Left, "; "), 600))
	}
	if c.Prompts != "" {
		tail = strings.TrimSpace(tail + "\n" + c.Prompts)
	}
	why := c.Why
	if tail != "" {
		tail = ClipRunes(tail, logWhyMax/2)
		why = ClipRunes(why, logWhyMax-utf8.RuneCountInString(tail)-1) + "\n" + tail
	}
	if p, err := f.logSearch(LogQuery{Kind: "retro"}); err == nil {
		for _, e := range p.Entries {
			if e.Why == why && strings.HasPrefix(e.Title, fmt.Sprintf("Retro %d: ", c.N)) {
				return
			}
		}
	}
	f.retroLog(c.Title, why)
}

// saidOnce says whether the Lead's chat holds this text already.
func (f *Factory) saidOnce(text string) bool {
	for _, e := range f.Since(0) {
		if e.Member == f.Lead() && e.Text == text {
			return true
		}
	}
	return false
}

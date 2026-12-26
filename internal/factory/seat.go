package factory

import (
	"errors"
	"fmt"
	"strings"

	"rigroll/internal/ofs"
)

// Remove this seat: the owner's button on a seat's card in Settings, Team
// size, and the Lead's seat_remove tool both take a seat out of the team
// with RemoveSeat. It
// moves the seat as the fold card's Yes does (retireSeat), but leaves the
// other seat's highest as it is. A seat the team needs stays: the Lead, a
// seat a stage of the blueprint names, a seat with a copy at work.

// stageNaming is the first stage of the blueprint, nested ones included, that
// names a worker, or "". Call with f.mu held.
func (f *Factory) stageNaming(worker string) string {
	if f.def.Blueprint == nil {
		return ""
	}
	var walk func(s *ofs.Scope) string
	walk = func(s *ofs.Scope) string {
		if s == nil {
			return ""
		}
		for _, st := range s.Stages {
			if st.Worker == worker {
				return st.Name
			}
			if n := walk(st.Nested); n != "" {
				return n
			}
		}
		return ""
	}
	return walk(f.def.Blueprint.Root)
}

// removable says whether a seat may be removed now, and why not. Call with
// f.mu held.
func (f *Factory) removable(r *Role) error {
	label := f.memberName(r.Name)
	if r.Name == f.def.Foreman {
		return fmt.Errorf("%s leads the team and cannot be removed.", label)
	}
	if st := f.stageNaming(r.Name); st != "" {
		return fmt.Errorf("%s is the only seat for the %s stage. Give that stage to another seat first, or remove the stage.", label, st)
	}
	for _, m := range r.copies {
		if !f.copyBusy(m) {
			continue
		}
		if t := f.busy[m.Copy]; t != "" {
			return fmt.Errorf("%s is working on %s. Stop that task first, or wait.", m.copyLabel(), t)
		}
		return fmt.Errorf("%s is working. Wait until it is idle.", m.copyLabel())
	}
	for _, it := range f.items {
		for _, d := range it.Decisions {
			if d.Kind == "fold" && d.From == r.Name && d.Used && d.Answer == "" && !d.Withdrawn {
				return fmt.Errorf("%s is being made a copy of %s now. Wait until that is done.", label, f.memberName(d.Into))
			}
		}
	}
	if len(f.waitsFor(r.Name)) > 0 {
		return fmt.Errorf("%s has a message waiting. Let it finish first.", label)
	}
	return nil
}

// RemoveSeat takes a seat out of the team. by is "owner", "lead", or
// "parent" for the Lead of the team this crew was made for (its line in the
// activity is the caller's: crewDid). A Lead says why. When the seat is a near-copy of another (Builder2 beside
// Builder), its notes join that seat's; otherwise they are kept in the
// retired folder with its files. PutBackSeat brings it back.
func (f *Factory) RemoveSeat(by, role, why string) (string, error) {
	why = strings.TrimSpace(why)
	if by != "lead" && by != "parent" {
		by = "owner"
	}
	if by != "owner" && why == "" {
		return "", errors.New("Say why, in a few plain words (why); the owner reads it.")
	}
	f.mu.Lock()
	name := f.roleOf(role)
	r := f.role(name)
	if r == nil {
		f.mu.Unlock()
		return "", fmt.Errorf("There is no member %q.", role)
	}
	label := f.memberName(name)
	if err := f.removable(r); err != nil {
		f.mu.Unlock()
		return "", err
	}
	into := f.nearCopies()[name]
	intoLabel := ""
	if into != "" {
		intoLabel = f.memberName(into)
	}
	f.mu.Unlock()

	folder, err := f.retireSeat(name, into, false)
	if err != nil {
		return "", fmt.Errorf("%s could not be removed: %s", label, err.Error())
	}

	where := ".rig-roll/retired/" + folder + "/"
	text := "You removed " + label + "."
	if by != "owner" {
		who := "The Lead"
		if by == "parent" {
			who = "The parent team's Lead"
		}
		text = fmt.Sprintf("%s removed %s: %s", who, label, strings.TrimSuffix(why, ".")+".")
	}
	result := fmt.Sprintf("%s is removed. Its files are in %s; ", label, where)
	if intoLabel != "" {
		result += fmt.Sprintf("its notes were added to %s's notes.", intoLabel)
	} else {
		result += "its notes are kept there too."
	}
	f.mu.Lock()
	for _, it := range f.items {
		for _, d := range it.Decisions {
			if d.Kind != "fold" || d.From != name || d.Answer != "" || d.Withdrawn {
				continue
			}
			// The fold card about this seat has nothing left to ask.
			d.Withdrawn, d.Used = true, true
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: label + " was removed.", At: now()})
			it.Summary = label + " was removed."
			f.setState(it, "done")
			f.saveItem(it)
		}
	}
	// The log keeps the line under the seat's name; the page shows it on
	// the Lead, as the seat's own events file has gone to retired/.
	f.scaleLogLine(name, text)
	f.saveState()
	lead := f.def.Foreman
	f.mu.Unlock()
	if by != "parent" {
		f.emit(Event{Kind: "note", Member: lead, Text: text + " Its files are in " + where})
	}
	f.changed()
	return result, nil
}

// SeatRemoveTool is the Lead's seat_remove tool.
func (f *Factory) SeatRemoveTool(from, role, why string) (string, error) {
	if f.RoleOf(from) != f.Lead() {
		return "", errors.New("Only the Lead can remove a seat.")
	}
	return f.RemoveSeat("lead", role, why)
}

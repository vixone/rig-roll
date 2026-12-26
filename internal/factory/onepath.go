package factory

// One path each for what the owner and the Lead both do: stop a member,
// reopen a task, and carry out a card's answer.

import (
	"errors"
	"fmt"
	"strings"
)

// stopMember ends the current turn of a role's copies, or of one copy named
// by its own name, and leaves note in the activity of each it stops.
func (f *Factory) stopMember(name, note string) error {
	f.mu.Lock()
	var ms []*Member
	if r := f.role(name); r != nil {
		ms = append(ms, r.copies...)
	} else if m := f.copyNamed(name); m != nil {
		ms = append(ms, m)
	}
	f.mu.Unlock()
	if len(ms) == 0 {
		return fmt.Errorf("This factory has no member called %q.", name)
	}
	var first error
	for _, m := range ms {
		if !m.runsOrOpens() {
			continue
		}
		f.forgetPaused(m.Copy)
		f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: note})
		if err := m.stop(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// reopenTask puts a finished, stopped or stuck task back in line, with who
// ("you" or "the Lead") and the reason in its line. The caller holds f.mu and
// wakes the engine.
func (f *Factory) reopenTask(it *Item, who, reason string) error {
	if it.Lane == LaneDone {
		return errDone(it.ID)
	}
	if inBacklog(it) {
		return errBacklog(it.ID)
	}
	// Reopen always puts the task back in line: a task set open with nothing
	// to run it would be stuck (stuck.go).
	if it.State != "done" && !f.stuckOf(it) {
		return fmt.Errorf("%s is open already.", it.ID)
	}
	how := "Reopened by " + who
	if r := strings.TrimRight(strings.TrimSpace(reason), "."); r != "" {
		how += ": " + r
	}
	return f.backInLine(it, how+".")
}

// carryOut does a card's work outside the lock, before the caller records the
// answer, and takes no second answer meanwhile. It is entered and returns
// with f.mu held. With keepsOpen a failure is also said on the task, and that
// the card stays open.
func (f *Factory) carryOut(it *Item, d *Decision, keepsOpen bool, do func() (string, error)) error {
	if d.doing {
		return errors.New("Your answer to this card is being carried out now.")
	}
	d.doing = true
	f.mu.Unlock()
	out, err := do()
	f.mu.Lock()
	d.doing = false
	if err != nil {
		if !keepsOpen {
			return errors.New(sentence(err.Error()))
		}
		why := sentence(err.Error()) + " The card stays open."
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "This did not work: " + why, At: now()})
		f.saveItem(it)
		return errors.New(why)
	}
	d.Result = out
	return nil
}

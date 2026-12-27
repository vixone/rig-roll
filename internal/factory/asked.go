package factory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// A fresh start or a compaction may be asked for at any time, also while the
// member works. On an idle member it is done at once. In a turn, the
// member is asked, by a steer, to stop after the step under way
// (midstage.go); the request is carried out on the idle member and the work
// is sent again. Pi's compact aborts the turn under way, so it is never
// called in one. What was asked for is kept with the session until it
// happened, so it survives a restart.

// errCompacting refuses a fresh start while Pi summarises: the chat is being
// made small already, and the task may end between the two (tidy.go), which
// lost the fresh start.
var errCompacting = errors.New("It is compacting now, which makes room already. Start fresh when that is done, if you still want to.")

// Want is what was asked of a session and is still to come.
type Want struct {
	Kind         string `json:"kind"`                   // "fresh" or "compact"
	Why          string `json:"why,omitempty"`          // why a fresh start
	Instructions string `json:"instructions,omitempty"` // for compact
	Lead         bool   `json:"lead,omitempty"`         // the Lead asked: it is told of a failure
}

func (w Want) words() string {
	if w.Kind == "compact" {
		return "compacting"
	}
	return "fresh start"
}

// wanted is what is still to come for the session the copy is on, or nil.
func (m *Member) wanted() *Want {
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	if w := m.sess().Want; w != nil {
		c := *w
		return &c
	}
	return nil
}

// dropWant forgets what was asked for, if it is of the kind that was carried
// out or given up: a newer request of the other kind stays.
func (m *Member) dropWant(kind string) {
	f := m.f
	f.mu.Lock()
	s := m.sess()
	had := s.Want != nil && s.Want.Kind == kind
	if had {
		s.Want = nil
		f.saveState()
	}
	f.mu.Unlock()
	if had {
		f.emitMember(m)
		f.changed()
	}
}

// kept is the context size kept with the copy's session.
func (f *Factory) kept(m *Member) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return m.sess().Tokens
}

// Asked is what was asked of a member and is still to come: "fresh",
// "compact" or "".
func (f *Factory) Asked(name string) string {
	if m := f.ChatMember(name); m != nil {
		if w := m.wanted(); w != nil {
			return w.Kind
		}
	}
	return ""
}

// compact asks Pi to summarise the member's older messages: now, or after
// the step under way.
func (m *Member) compact(instructions string) error {
	return m.request(Want{Kind: "compact", Instructions: instructions})
}

// fresh has the member write a handover note, then starts it on a new
// session that begins with that note: now, or after the step under way.
func (m *Member) fresh(why string) error {
	return m.request(Want{Kind: "fresh", Why: why})
}

// request carries w out on an idle copy, and records it for a working one.
func (m *Member) request(w Want) error {
	if !m.askMu.TryLock() {
		m.mu.Lock()
		noting, compacting := m.noting || m.idleNote, m.compacting
		m.mu.Unlock()
		if w.Kind == "fresh" && compacting {
			return errCompacting
		}
		if w.Kind == "fresh" && noting {
			return nil // it starts fresh already: no second one
		}
		return m.record(w)
	}
	defer m.releaseAsk()
	if m.Busy() {
		return m.record(w)
	}
	if w.Kind == "compact" && m.running() == nil {
		if m.f.kept(m) == 0 {
			return errors.New(m.f.Named("This member's Pi is not running, so there is nothing to compact."))
		}
	}
	// A message that comes in meanwhile waits, never steered into the note.
	m.idleMu.Lock()
	defer m.idleMu.Unlock()
	return m.carry(w)
}

// record keeps w for after the step under way. A second press does nothing;
// a fresh start replaces a compaction, which it makes needless.
func (m *Member) record(w Want) error {
	f := m.f
	f.mu.Lock()
	s := m.sess()
	if old := s.Want; old != nil && (old.Kind == w.Kind || old.Kind == "fresh") {
		f.mu.Unlock()
		if old.Kind != w.Kind {
			return errors.New("A fresh start is asked for already, which makes compacting needless.")
		}
		return nil
	}
	s.Want = &w
	f.saveState()
	f.mu.Unlock()
	what := "A fresh start"
	if w.Kind == "compact" {
		what = "Compacting"
	}
	f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: what + " is asked for. It comes after the step under way; the work then goes on."})
	m.steerAtStep()
	f.emitMember(m)
	f.changed()
	return nil
}

// carry does what w asks on the idle copy. Call with askMu and idleMu held.
func (m *Member) carry(w Want) error {
	var err error
	if w.Kind == "fresh" {
		err = m.freshLocked(w.Why)
	} else if err = m.ensure(); err == nil {
		err = m.compactNow(w.Instructions)
	}
	if err != nil && !errors.Is(err, errClosed) && !m.f.Held() {
		m.dropWant(w.Kind)
	}
	return err
}

// failed says in the chat that what was asked for did not happen.
func (m *Member) failed(w Want, err error) {
	if errors.Is(err, errClosed) || m.f.isClosed() {
		return
	}
	m.f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: "The " + w.words() + " asked for did not happen: " + err.Error()})
	if w.Lead {
		m.f.TellLead(fmt.Sprintf("The %s you asked for on %s did not happen: %s", w.words(), m.DisplayName(), err))
	}
}

// runAsked carries out what is still to come, before a turn or in idle time.
// Call with askMu and idleMu held. It reports the error that keeps the turn
// from going on: a failed compaction does not.
func (m *Member) runAsked() error {
	w := m.wanted()
	if w == nil {
		return nil
	}
	err := m.carry(*w)
	if err != nil {
		m.failed(*w, err)
		if w.Kind != "compact" || errors.Is(err, errClosed) {
			return err
		}
	}
	// A fresh start asked for just as the compaction ended comes right after.
	if next := m.wanted(); w.Kind == "compact" && next != nil && next.Kind == "fresh" {
		return m.runAsked()
	}
	return nil
}

// askedFirst is runAsked before a turn. Call with askMu held.
func (m *Member) askedFirst() error {
	if m.wanted() == nil {
		return nil
	}
	m.idleMu.Lock()
	defer m.idleMu.Unlock()
	return m.runAsked()
}

// releaseAsk lets go of askMu; what was asked for too late for the turn that
// held it is carried out now.
func (m *Member) releaseAsk() {
	beforeAskRelease(m)
	m.askMu.Unlock()
	if m.wanted() != nil && !m.Busy() {
		go m.idleWant()
	}
}

// idleWant carries out what is still to come on an idle copy that no turn
// holds. A turn that holds it does it itself.
func (m *Member) idleWant() {
	f := m.f
	m.idleMu.Lock()
	defer m.idleMu.Unlock()
	if !m.askMu.TryLock() {
		return
	}
	defer m.askMu.Unlock()
	if m.Busy() || m.wanted() == nil {
		return
	}
	// As claimIdleNote: a rebuild waits for the note or stops it here.
	f.mu.Lock()
	ok := !f.shut && !f.noStarts() && !f.st.Held && !f.isClosed()
	if ok {
		m.mu.Lock()
		m.idleNote = true
		m.mu.Unlock()
	}
	f.mu.Unlock()
	if !ok {
		return
	}
	defer func() {
		m.mu.Lock()
		m.idleNote = false
		m.mu.Unlock()
		f.changed()
	}()
	m.runAsked()
}

// carryAskedAtStart does what was asked before a restart.
func (f *Factory) carryAskedAtStart() {
	f.mu.Lock()
	var due []*Member
	for _, m := range f.members {
		if m.sess().Want != nil {
			due = append(due, m)
		}
	}
	f.mu.Unlock()
	for _, m := range due {
		go m.idleWant()
	}
}

// compactNow has Pi summarise the older messages. Only for a copy that is in
// no turn: Pi aborts a turn it compacts in. It shows as working, so it can
// be stopped, and the context size is not known until the next call.
func (m *Member) compactNow(instructions string) error {
	f := m.f
	p := m.running()
	if p == nil {
		return errEnded
	}
	f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: "Compacting the context."})
	m.mu.Lock()
	m.compacting = true
	m.mu.Unlock()
	// Until what was asked for is dropped: no fresh start meanwhile.
	defer func() {
		m.mu.Lock()
		m.compacting = false
		m.mu.Unlock()
		f.emitMember(m)
		f.changed()
	}()
	m.setBusy(true)
	cmd := map[string]any{"type": "compact"}
	if strings.TrimSpace(instructions) != "" {
		cmd["customInstructions"] = instructions
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	_, err := p.Call(ctx, cmd)
	m.mu.Lock()
	if err == nil {
		m.ctx.Tokens, m.ctx.Percent = 0, 0
	}
	m.mu.Unlock()
	m.setBusy(false)
	if err != nil {
		return err
	}
	f.forgetBrief(m)
	m.dropWant("compact")
	go m.refreshStats()
	return nil
}

// forgetBrief has a stage's brief sent again where it may have been
// summarised away (asking.go).
func (f *Factory) forgetBrief(m *Member) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := m.sess().ID
	for _, it := range f.items {
		if it.Run != nil && it.Run.BriefIn == id {
			it.Run.BriefIn = ""
			f.saveItem(it)
		}
	}
}

// dueBeforeSay says whether the owner's message has something to wait for: an
// idle copy with a request still to come (one asked for as a turn ended), or,
// with its Pi not running (a restart), a session over the limit.
func (m *Member) dueBeforeSay() bool {
	return !m.Busy() && (m.wanted() != nil || m.running() == nil && m.overThreshold())
}

// doBeforeSay does it. Call with idleMu held; it is held on return too, but
// let go of while another holds askMu with a request still to come.
func (m *Member) doBeforeSay() {
	for m.dueBeforeSay() {
		if m.askMu.TryLock() {
			defer m.askMu.Unlock()
			if m.wanted() != nil {
				m.runAsked()
				return
			}
			w := Want{Kind: "fresh", Why: "its context passed its limit"}
			if err := m.carry(w); err != nil {
				m.failed(w, err)
			}
			return
		}
		if m.wanted() == nil || m.f.isClosed() {
			return
		}
		// A turn that is ending, or one about to start, holds askMu and may
		// want idleMu: blocking on askMu here would lock both up.
		askTaken(m)
		m.idleMu.Unlock()
		time.Sleep(10 * time.Millisecond)
		m.idleMu.Lock()
	}
}

// For tests: the moment a turn has ended and not yet let go of its member,
// and a message that finds it so.
var beforeAskRelease, askTaken = func(*Member) {}, func(*Member) {}

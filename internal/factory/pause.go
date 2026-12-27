package factory

// The pause (T-331, docs/design.md 8.12): the team starts nothing, and each
// member waits before its next command or model call, until Resume. It is
// saved, so a restart, a rebuild and midnight keep it. The wait is the one a
// restart uses (restarthold.go): f.hold is open while either wants it. The
// Lead still answers the owner.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// Pause is a team's pause.
type Pause struct {
	At    string `json:"at"`
	By    string `json:"by"`              // "you" or "the Lead"
	Until string `json:"until,omitempty"` // when it ends by itself, in UTC
	// From is the team whose pause this crew's came with: its Resume wakes
	// the crew, and only that team tells the owner.
	From string `json:"from,omitempty"`
	// Chats are the copies held in a turn outside any task: one a restart
	// cuts is told to carry on at Resume. Stages and the Lead's turns are
	// given again by themselves.
	Chats []string `json:"chats,omitempty"`
	Told  bool     `json:"told,omitempty"` // the phone has taken the notice
	// Why names the account limit that paused the team (limitpause.go).
	Why string `json:"why,omitempty"`
}

// pauseLineForLead names the pause among the Lead's tools (prompts.go).
const pauseLineForLead = "- team_pause: pause all work, or resume it (action, reason), only on the owner's word, never by your own choice. When the owner says to pause or hold all work for now, use it and stop no task by hand: nothing new starts, here or in a crew made for your team, each running turn waits before its next model call, and resume goes on where each one was. until \"5h\" ends it at the reset of the 5-hour limit, or give a time; without one it waits for the owner's word.\n"

// pauseWait starts the line of a task parked by a pause.
const pauseWait = "Work is paused:"

const (
	pauseSummary = pauseWait + " it goes on at Resume."
	pauseQueued  = "Queued: " + pauseWait + " no new task starts until Resume."
)

// pausedLead goes before a Lead turn that the pause set aside.
const pausedLead = "rig-roll paused the work while you were on this, so it comes again. Go on from where you stopped and answer it now.\n\n"

const carryOnAfterPause = "The pause is over. Go on from where you stopped."

// pauseNow is a variable so tests can move the clock.
var pauseNow = time.Now

// Paused is the team's pause, or nil.
func (f *Factory) Paused() *Pause {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.st.Pause == nil {
		return nil
	}
	p := *f.st.Pause
	p.Chats = slices.Clone(p.Chats)
	return &p
}

// PauseLine says that work is paused, since when, by whom and until when;
// "" when it is not.
func (f *Factory) PauseLine() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.st.Pause == nil {
		return ""
	}
	return f.pauseLine()
}

// pauseShown is the pause as the page is told it. Call with f.mu held.
func (f *Factory) pauseShown() *Pause {
	if f.st.Pause == nil {
		return nil
	}
	return &Pause{At: f.st.Pause.At, By: f.named(f.st.Pause.By), Until: f.st.Pause.Until, Why: f.st.Pause.Why}
}

// noStarts says whether nothing new is sent to a member: a rebuild drains
// the team, or it is paused. Call with f.mu held.
func (f *Factory) noStarts() bool { return f.drain || f.st.Pause != nil }

// openHold and closeHold keep f.hold open while a restart or a pause holds
// the members. Call with f.mu held.
func (f *Factory) openHold() {
	if f.hold == nil {
		f.hold = make(chan struct{})
	}
}

func (f *Factory) closeHold() {
	if f.hold != nil && !f.restarting && f.st.Pause == nil {
		close(f.hold)
		f.hold = nil
	}
}

// waitResume waits out a pause, for a step of rig-roll's own that changes a
// branch. False when the team closes first.
func (f *Factory) waitResume() bool {
	for {
		f.mu.Lock()
		paused, hold := f.st.Pause != nil, f.hold
		f.mu.Unlock()
		if !paused {
			return true
		}
		select {
		case <-hold:
		case <-f.closed:
			return false
		}
	}
}

// PauseEnd turns the end the owner names into a time in UTC: "" for none,
// "5h" for the reset of the fullest 5-hour limit the team runs on, or a time
// ("18:00", "2006-01-02 15:04") in the owner's zone.
func (f *Factory) PauseEnd(until string) (string, error) {
	until = strings.TrimSpace(until)
	if until == "" {
		return "", nil
	}
	f.mu.Lock()
	loc, plans := f.ownerLoc(), f.opt.Plan
	providers := map[string]bool{}
	for _, m := range f.members {
		if on := f.seatModelLocked(m); on != nil {
			providers[on.Provider] = true
		}
	}
	f.mu.Unlock()
	now := pauseNow()
	utc := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	if until == "5h" {
		var reset time.Time
		if plans != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			plans.Refresh(ctx)
			fullest := -1.0
			for _, p := range plans.View().Providers {
				for _, l := range p.Limits {
					at, err := time.Parse(time.RFC3339, l.ResetAt)
					if providers[p.ID] && l.Label == "5-hour" && l.Percent != nil && *l.Percent > fullest && err == nil && at.After(now) {
						fullest, reset = *l.Percent, at
					}
				}
			}
		}
		if reset.IsZero() {
			return "", errors.New("rig-roll does not know when the 5-hour limit resets. Name a time instead, such as 18:00.")
		}
		return utc(reset), nil
	}
	if t, err := time.ParseInLocation("15:04", until, loc); err == nil {
		day := now.In(loc)
		at := time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, loc)
		if !at.After(now) {
			at = at.AddDate(0, 0, 1)
		}
		return utc(at), nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", time.RFC3339} {
		t, err := time.ParseInLocation(layout, until, loc)
		if err != nil {
			continue
		}
		if !t.After(now) {
			return "", errors.New("That time has passed. Name one that is still to come.")
		}
		return utc(t), nil
	}
	return "", errors.New(`Give the end as a time (18:00, or 2006-01-02 15:04), "5h" for the reset of the 5-hour limit, or nothing.`)
}

// Pause pauses the team. until is a time from PauseEnd, or "". from is the
// team this crew is paused with, "" for a pause of its own. Pausing a paused
// team sets its end anew.
func (f *Factory) Pause(by, until, from string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shut {
		return errors.New("The team is closing.")
	}
	f.pauseLocked(by, until, from, "")
	return nil
}

// pauseLocked pauses the team, or sets who paused it, its end and why anew.
// Call with f.mu held.
func (f *Factory) pauseLocked(by, until, from, why string) {
	if p := f.st.Pause; p != nil {
		p.By, p.From, p.Until, p.Why = by, from, until, why
		f.saveState()
		f.changed()
		return
	}
	f.st.Pause = &Pause{At: pauseNow().UTC().Format(time.RFC3339), By: by, Until: until, From: from, Why: why}
	f.st.PauseOver = ""
	f.pauseMark = time.Now()
	f.openHold()
	f.emit(Event{Kind: "note", Member: f.def.Foreman, Text: f.pauseLine() + " Nothing new starts, and each member waits before its next step."})
	f.free.Broadcast() // a wait for a copy or an answer parks
	f.saveState()
	f.changed()
}

// pauseLine says that work is paused, since when, by whom and until when, in
// the owner's time. Call with f.mu held and the team paused.
func (f *Factory) pauseLine() string {
	p := f.st.Pause
	at := func(s string) string {
		t, _ := time.Parse(time.RFC3339, s)
		return t.In(f.ownerLoc()).Format("Jan 2 15:04")
	}
	s := "Work is paused since " + at(p.At) + " by " + f.named(p.By)
	if p.Until != "" {
		s += ", until " + at(p.Until)
	}
	s += "."
	if p.Why != "" {
		s += " " + p.Why
	}
	return s
}

// pausedAll is how long the team has been paused since it was opened. Call
// with f.mu held.
func (f *Factory) pausedAll() time.Duration {
	d := f.pausedSum
	if f.st.Pause != nil {
		d += time.Since(f.pauseMark)
	}
	return d
}

// Resume ends the pause: everything it held goes on where it was. It reports
// whether the team was paused.
func (f *Factory) Resume() bool { return f.endPause(false) }

// pauseDue ends a pause whose time has come.
func (f *Factory) pauseDue() {
	f.mu.Lock()
	var end time.Time
	if p := f.st.Pause; p != nil {
		end, _ = time.Parse(time.RFC3339, p.Until)
	}
	f.mu.Unlock()
	if !end.IsZero() && !pauseNow().Before(end) {
		f.endPause(true)
	}
}

func (f *Factory) endPause(timed bool) bool {
	f.mu.Lock()
	p := f.st.Pause
	if p == nil || f.shut {
		f.mu.Unlock()
		return false
	}
	f.pausedSum = f.pausedAll()
	f.st.Pause = nil
	// The wait for a merge counts no paused time, and the limits of the
	// Merging lane's watchdog (mergewatch.go) start again.
	since, _ := time.Parse(time.RFC3339, p.At)
	for _, it := range f.items {
		if it.Run != nil && it.Lane == LaneMerging {
			it.Run.HeldAt, it.MergeIdle, it.MergeRepaired = mergeNow().UTC().Format(time.RFC3339), "", ""
			f.saveItem(it)
		}
		if r := it.Run; r != nil && r.MergeFrom != "" {
			if from, err := time.Parse(time.RFC3339, r.MergeFrom); err == nil {
				start := from
				if since.After(start) {
					start = since
				}
				r.MergeFrom = from.Add(max(pauseNow().Sub(start), 0)).UTC().Format(time.RFC3339)
				f.saveItem(it)
			}
		}
	}
	f.closeHold()
	var freed []*Member
	if !f.holdMembers { // else a restart goes on holding them
		for _, m := range f.members {
			m.mu.Lock()
			if m.held {
				m.held = false
				freed = append(freed, m)
			}
			m.mu.Unlock()
		}
	}
	for _, it := range f.line() {
		if strings.HasPrefix(it.Summary, pauseWait) || strings.HasPrefix(it.Summary, "Queued: "+pauseWait) {
			f.goOnWords(it)
		}
	}
	line := "Work goes on: the pause is over."
	if timed {
		// The time tells two of them apart for the phone.
		end, _ := time.Parse(time.RFC3339, p.Until)
		line = "Work goes on: the pause ended at " + end.In(f.ownerLoc()).Format("Jan 2 15:04") + ", the time you named."
		if p.Why != "" {
			line = "Work goes on: the account limit reset at " + end.In(f.ownerLoc()).Format("Jan 2 15:04") + "."
		}
		if p.From == "" {
			f.st.PauseOver = line
		}
	}
	f.emit(Event{Kind: "note", Member: f.def.Foreman, Text: line})
	var cut []*Member
	for _, name := range p.Chats {
		if m := f.copyNamed(name); m != nil {
			cut = append(cut, m)
		}
	}
	f.free.Broadcast()
	f.saveState()
	f.mu.Unlock()
	for _, m := range freed {
		f.emitMember(m)
	}
	for _, m := range cut {
		if !m.Busy() { // else its turn was never cut, and goes on
			go func() {
				if err := m.say(carryOnAfterPause, ""); err != nil && !isSignIn(err) {
					f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: "It could not be told to go on: " + err.Error()})
				}
			}()
		}
	}
	f.wakeEngine()
	f.kickLead()
	f.wakeScale()
	f.carryAskedAtStart()
	f.changed()
	return true
}

// leadAnswers says whether the Lead's own session goes on through a pause: it
// is on the owner's message, or writes the handover note that message waits
// for. Call with f.mu held.
func (f *Factory) leadAnswers(m *Member) bool {
	if m.aside || m != f.member(f.def.Foreman) {
		return false
	}
	for _, t := range f.st.LeadQueue {
		if t.Kind == "owner" && t.Owner && (t.Running && !t.Aside || m.idleNoting()) {
			return true
		}
	}
	return false
}

// held takes note of a member the pause holds: a turn outside any task is
// kept for Resume, and a turn of the Lead that the owner's message waits
// behind is set aside, else the message would wait for Resume too. Call with
// f.mu held.
func (f *Factory) pauseHeld(m *Member) {
	if m.aside || m.idleNoting() {
		return
	}
	if m != f.member(f.def.Foreman) {
		if _, stage := f.busy[m.Copy]; !stage && !slices.Contains(f.st.Pause.Chats, m.Copy) {
			f.st.Pause.Chats = append(f.st.Pause.Chats, m.Copy)
			f.saveState()
		}
		return
	}
	var running *LeadTurn
	waits := false
	for _, t := range f.st.LeadQueue {
		if t.Running && !t.Aside {
			running = t
		} else if !t.Running && t.Owner && t.Kind == "owner" {
			waits = true
		}
	}
	if running != nil && waits && !running.SetAside {
		running.SetAside = true
		f.saveState()
		go m.stop()
	}
}

// keepPaused keeps a Lead turn that was set aside for the owner's message, to
// be given again after Resume. Call with f.mu held.
func (f *Factory) keepPaused(id string, res leadResult) bool {
	for _, t := range f.st.LeadQueue {
		if t.ID == id && t.SetAside && res.aborted {
			t.Running = false
			f.saveState()
			f.leadChanged(t.Task)
			return true
		}
	}
	return false
}

// forgetPaused drops a copy the owner stopped from those told to carry on.
func (f *Factory) forgetPaused(copyName string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p := f.st.Pause; p != nil {
		p.Chats = slices.DeleteFunc(p.Chats, func(c string) bool { return c == copyName })
		f.saveState()
	}
}

// pauseNews is what the phone is told of the pause: that it began, or that it
// ran out. A crew paused with its team tells nothing. Call with f.mu held.
func (f *Factory) pauseNews() []PhoneNews {
	if p := f.st.Pause; p != nil && p.From == "" && !p.Told {
		return []PhoneNews{{Item: "pause", Key: p.At, How: "paused", Phone: true, Report: f.pauseLine() + " New tasks wait."}}
	}
	if f.st.PauseOver != "" {
		return []PhoneNews{{Item: "pause", Key: "over:" + f.st.PauseOver, How: "resumed", Phone: true, Report: f.st.PauseOver}}
	}
	return nil
}

// pauseNewsSent forgets it. Call with f.mu held.
func (f *Factory) pauseNewsSent() {
	if p := f.st.Pause; p != nil {
		p.Told = true
	} else {
		f.st.PauseOver = ""
	}
	f.saveState()
}

// isHeld says whether the member waits before its next command or model
// call.
func (m *Member) isHeld() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.held
}

// heldPaused is what a copy the pause holds shows as its status.
const heldPaused = "Paused, goes on at Resume"

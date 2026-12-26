package factory

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"rigroll/internal/ofs"
)

// The runner of the scaling loop (scale.go): the only code that starts or
// stops a copy. It runs on every change (a stage waiting or finishing, a
// copy ending, a setting, a pin or the spend changing) and on a slow timer.
// After a restart the same loop puts the team right: the tasks that were
// running wait in line again, and the loop sees them as demand.

// scaleTick is the loop's slow timer, for the idle wait.
var scaleTick = 30 * time.Second

// Defaults of the three scaling fields: the team cap, the idle stop and the
// slow-down point.
const (
	DefaultTeamCap     = 6
	DefaultIdleSeconds = 600.0
	DefaultSlowAt      = 80
	keepScaleLog       = 200
)

// Pin is a role's count set by hand, kept until it is cleared.
type Pin struct {
	N   int    `json:"n"`
	By  string `json:"by"` // owner | lead
	Why string `json:"why,omitempty"`
	At  string `json:"at"`
}

// ScaleEntry is one line of the Scaling list.
type ScaleEntry struct {
	Seq  int    `json:"seq"`
	At   string `json:"at"`
	Role string `json:"role,omitempty"`
	Text string `json:"text"`
}

// startFail is a role's start failures in a row.
type startFail struct {
	n   int
	at  time.Time
	err string
}

func (c Config) teamCap() int {
	if c.TeamCap == nil {
		return DefaultTeamCap
	}
	return *c.TeamCap
}

func (c Config) idleWait() time.Duration {
	s := DefaultIdleSeconds
	if c.IdleSeconds != nil {
		s = *c.IdleSeconds
	}
	return time.Duration(s * float64(time.Second))
}

func (c Config) slowAt() int {
	if c.SlowAtPercent == nil {
		return DefaultSlowAt
	}
	return *c.SlowAtPercent
}

// wakeScale has the loop look again soon. It never blocks, so it may be
// called with f.mu held.
func (f *Factory) wakeScale() {
	select {
	case f.scaleWake <- struct{}{}:
	default:
	}
}

func (f *Factory) scaleLoop() {
	defer f.engine.Done()
	t := time.NewTicker(scaleTick)
	defer t.Stop()
	for {
		select {
		case <-f.closed:
			return
		case <-f.scaleWake:
		case <-t.C:
		}
		f.scaleOnce()
	}
}

// scalePass is the loop's decision; a test may put another in its place.
var scalePass = Scale

// scaleOnce is one pass of the loop, carried out.
func (f *Factory) scaleOnce() {
	f.lookAtLimits() // goallimits.go
	f.mu.Lock()
	if f.shut || f.isClosed() || f.scaleQuiet || f.st.Pause != nil {
		f.mu.Unlock()
		return
	}
	out := scalePass(f.scaleInput(time.Now()))
	changed := false
	for _, u := range out.Unpins {
		delete(f.st.Pins, u.Role)
		f.scaleNote(u.Role, u.Reason)
		changed = true
	}
	var gone []*Member
	for _, s := range out.Stops {
		m := f.copyNamed(s.Copy)
		if m == nil || m.Name == f.def.Foreman || f.stageOrTurn(m) || f.ownCardOpen(m) {
			continue // it took work, or asked a question, since the pass looked
		}
		f.dropCopy(m)
		gone = append(gone, m)
		f.scaleNote(s.Role, s.Reason)
		changed = true
	}
	var started []*Member
	for _, s := range out.Starts {
		r := f.role(s.Role)
		if r == nil {
			continue
		}
		m := f.addCopy(r)
		f.members = f.allCopies()
		started = append(started, m)
		f.scaleNote(s.Role, s.Reason)
		changed = true
	}
	holds := map[string]ScaleHold{}
	for _, h := range out.Holds {
		holds[h.Role] = h
	}
	for _, r := range f.roles {
		if _, ok := holds[r.Name]; !ok {
			if h, ok := f.highestHold(r); ok {
				holds[r.Name] = h
			}
		}
	}
	changed = f.logHolds(holds, scaleNow()) || changed
	f.holds = holds
	if changed {
		f.saveState()
	}
	f.free.Broadcast()
	f.mu.Unlock()
	for _, m := range gone {
		m.shutdown()
	}
	for _, m := range append(gone, started...) {
		f.emitMember(m)
	}
	if len(started) > 0 {
		f.wakeScale() // one start per role per pass: look again at once
	}
	if changed {
		f.changed()
	}
}

// holdSettle is how long a hold must stay away before the Scaling list
// says it ended. A copy is let go and taken again between two stages of
// the same task; without it the list would flap "Held" and "no longer
// held" in the same second.
var holdSettle = 15 * time.Second

// scaleNow is the loop's clock; a test may put another in its place.
var scaleNow = time.Now

// logHolds writes a line to the Scaling list only where a hold really
// changed: a new hold, or one whose reason changed, says so once; a hold
// that ended says so once it has stayed away for holdSettle, and one that
// comes back before that writes nothing. It reports whether it wrote. Call
// with f.mu held.
func (f *Factory) logHolds(holds map[string]ScaleHold, now time.Time) bool {
	if f.holdShown == nil {
		f.holdShown = map[string]ScaleHold{}
	}
	wrote := false
	for _, r := range f.roles {
		h, ok := holds[r.Name]
		if !ok {
			continue
		}
		delete(f.holdGone, r.Name)
		if old, ok := f.holdShown[r.Name]; ok && old.Kind == h.Kind && old.Log == h.Log {
			continue
		}
		f.holdShown[r.Name] = h
		f.scaleNote(r.Name, h.Log)
		wrote = true
	}
	for role := range f.holdShown {
		if _, ok := holds[role]; ok {
			continue
		}
		gone, ok := f.holdGone[role]
		if !ok {
			f.holdGone[role] = now
			time.AfterFunc(holdSettle+10*time.Millisecond, f.wakeScale)
			continue
		}
		if now.Sub(gone) < holdSettle {
			continue
		}
		delete(f.holdShown, role)
		delete(f.holdGone, role)
		f.scaleNote(role, fmt.Sprintf("%s is no longer held.", f.memberName(role)))
		wrote = true
	}
	return wrote
}

// highestHold is a role held while work waits for it: at its highest with
// a stage in its line and every copy busy, or, for a role that sets how
// many tasks run at once, with a new task in line that may not start. That
// is so when the limit seats are full (the role is at its highest then) or
// when a later seat has more than twice its highest waiting (T-111), idle
// copies or not. The pure loop has nothing to start there; this only says
// why. A pin or scaling switched off is said elsewhere. Call with f.mu held.
func (f *Factory) highestHold(r *Role) (ScaleHold, bool) {
	if r.Name == f.def.Foreman || f.st.Pins[r.Name] != nil || f.st.Config.NoScale {
		return ScaleHold{}, false
	}
	label := f.memberName(r.Name)
	atHighest := len(r.copies) >= r.Highest
	next := min(len(r.copies), r.Highest) + 1 // the copy that is held
	h := ScaleHold{Role: r.Name, Kind: "highest", Short: "at its highest",
		Log: fmt.Sprintf("Held %s-%d: %d is %s's highest.", label, next, r.Highest, label)}
	if line := f.roleLine(r.Name); atHighest && len(line) > 0 {
		all := true
		for _, m := range r.copies {
			all = all && f.busy[m.Copy] != ""
		}
		if all {
			h.Wait = f.waitText(line[0], r)
			return h, true
		}
	}
	if !f.git || f.sharedActive() {
		return ScaleHold{}, false
	}
	setsSlots := false
	for _, x := range f.slotsRoles() {
		setsSlots = setsSlots || x == r
	}
	if !setsSlots || f.newTasksWaiting() == 0 {
		return ScaleHold{}, false
	}
	later, n, held := f.newTaskHold(0)
	switch {
	case !held:
		return ScaleHold{}, false
	case later != nil:
		why := f.laterWhy(later, n)
		h.Short = "new tasks wait for the " + f.memberName(later.Name)
		h.Log = fmt.Sprintf("New tasks wait in line: %s.", why)
		if atHighest {
			h.Log = fmt.Sprintf("Held %s-%d: %d %s at the %s, so new tasks wait in line.", label, next, n, plural2(n, "task is", "tasks are"), f.memberName(later.Name))
		}
	case !atHighest, f.st.Config.TasksAtOnce != nil:
		// The owner's own limit holds them, not this role's highest; the
		// tasks in line say so.
		return ScaleHold{}, false
	default:
		h.Log = fmt.Sprintf("Held %s-%d: %s, so new tasks wait in line.", label, next, f.slotsWhy())
	}
	h.Wait = f.openLimitText()
	return h, true
}

// newTasksWaiting counts the tasks in line that have not started. Call
// with f.mu held.
func (f *Factory) newTasksWaiting() int {
	return len(f.newLine())
}

// openLimitText says why new tasks wait in line, in plain words: how many
// new tasks wait and for which seat, and, only when work waits for
// another seat than the one named, a second sentence about that seat.
// Empty when nothing holds new tasks back. Call with f.mu held.
func (f *Factory) openLimitText() string {
	later, n, held := f.newTaskHold(0)
	if !held {
		return ""
	}
	waiting := f.newTasksWaiting()
	news := fmt.Sprintf("%d new %s", waiting, plural2(waiting, "task waits", "tasks wait"))
	var text string
	sr := f.slotsRoles()
	named := sr
	switch {
	case later != nil:
		text = fmt.Sprintf("%s in line: %s.", news, f.laterWhy(later, n))
		named = []*Role{later}
	case len(sr) == 1 && allBusy(f, sr[0]):
		label := f.memberName(sr[0].Name)
		busy := fmt.Sprintf("all %d are busy", len(sr[0].copies))
		if len(sr[0].copies) == 1 {
			busy = "the one " + label + " is busy"
		}
		text = fmt.Sprintf("%s for a free %s: %s, and %s.", news, label, busy, f.slotsWhy())
	default:
		var labels []string
		for _, r := range sr {
			labels = append(labels, f.memberName(r.Name))
		}
		seat := joinAnd(labels)
		if len(labels) == 1 {
			seat = "the " + seat
		}
		text = fmt.Sprintf("%s in line: %d %s not got past %s yet, and %s.", news, n, plural2(n, "task has", "tasks have"), seat, f.slotsWhy())
	}
	if np := f.narrowPoint(named); np != "" {
		text += " " + np
	}
	return text
}

// allBusy says whether every copy of a role is at work. Call with f.mu
// held.
func allBusy(f *Factory, r *Role) bool {
	if len(r.copies) == 0 {
		return false
	}
	for _, m := range r.copies {
		if f.busy[m.Copy] == "" {
			return false
		}
	}
	return true
}

// narrowPoint names, in a sentence of its own, the seat the started tasks
// wait for most when it is not one of the seats that set the limit (those
// are said already): the role with the longest line, or else the Lead.
// Empty when nothing else waits. Call with f.mu held.
func (f *Factory) narrowPoint(limit []*Role) string {
	var best *Role
	k := 0
	for _, r := range f.roles {
		if r.Name == f.def.Foreman {
			continue
		}
		if n := len(f.roleLine(r.Name)); n > k {
			best, k = r, n
		}
	}
	if best == nil {
		k = f.tasksAtLead()
		if k == 0 {
			return ""
		}
		return f.named(fmt.Sprintf("%d %s for the Lead, who runs as one.", k, plural2(k, "task waits", "tasks wait")))
	}
	for _, r := range limit {
		if r == best {
			return ""
		}
	}
	text := fmt.Sprintf("%d %s for the %s", k, plural2(k, "task waits", "tasks wait"), f.memberName(best.Name))
	if why := f.limitWhy(best); why != "" {
		text += ": " + why
	}
	return text + "."
}

// tasksAtLead counts the tasks with a turn waiting for the Lead (not the
// one it is in, and not one held for its step). Call with f.mu held.
func (f *Factory) tasksAtLead() int {
	seen := map[string]bool{}
	for _, t := range f.leadOrder() {
		if t.Running || t.Task == "" || (driven(t.Kind) && f.leadWait[t.ID] == nil) {
			continue
		}
		seen[t.Task] = true
	}
	return len(seen)
}

// scaleInput is the factory as the loop sees it. Call with f.mu held.
func (f *Factory) scaleInput(t time.Time) ScaleInput {
	c := f.st.Config
	in := ScaleInput{Now: t, TeamCap: c.teamCap(), IdleWait: c.idleWait(), Spend: f.st.Spend[today()], Limit: f.limitToday(), SlowAt: c.slowAt(), Off: c.NoScale}
	for _, r := range f.roles {
		sr := ScaleRole{Name: r.Name, Label: f.memberName(r.Name), Lead: r.Name == f.def.Foreman, Lowest: r.Lowest, Highest: r.Highest}
		if p := f.st.Pins[r.Name]; p != nil && !sr.Lead {
			at, _ := time.Parse(time.RFC3339, p.At)
			sr.Pin = &ScalePin{N: p.N, By: p.By, At: at}
		}
		line := f.roleLine(r.Name)
		sr.Waiting = len(line) + f.msgWait[r.Name]
		for _, id := range line {
			if at := f.lineAt[lineKey(r.Name, id)]; !at.IsZero() && (sr.OldestWait.IsZero() || at.Before(sr.OldestWait)) {
				sr.OldestWait = at
			}
		}
		if sr.Waiting > 0 {
			if sr.OldestWait.IsZero() {
				sr.OldestWait = t
			}
			f.lastDemand[r.Name] = t
		}
		sr.LastDemand = f.lastDemand[r.Name]
		for _, m := range r.copies {
			working := f.stageOrTurn(m)
			if working {
				sr.Running++
			}
			m.mu.Lock()
			ended := m.status == "ended" && m.proc == nil
			idle := m.turnEnd
			m.mu.Unlock()
			if m.usedAt.After(idle) {
				idle = m.usedAt
			}
			sr.Copies = append(sr.Copies, ScaleCopy{Name: m.Copy, Label: m.copyLabel(), N: m.N, Busy: working || f.ownCardOpen(m), Ended: ended, IdleSince: idle})
		}
		if fl := f.fails[r.Name]; fl != nil {
			sr.Fails, sr.FailAt, sr.FailErr = fl.n, fl.at, fl.err
		}
		in.Roles = append(in.Roles, sr)
	}
	return in
}

// stageOrTurn says whether a copy is in a stage or in a turn of its Pi.
// Call with f.mu held.
func (f *Factory) stageOrTurn(m *Member) bool { return f.copyBusy(m) }

// ownCardOpen says whether a copy asked a question that is still open, in
// a task that is running: it is not stopped then. Call with f.mu held.
func (f *Factory) ownCardOpen(m *Member) bool {
	m.mu.Lock()
	task := m.current
	m.mu.Unlock()
	it := f.items[task]
	if it == nil || !f.isActive(task) {
		return false
	}
	for _, d := range it.Decisions {
		if d.Kind == "ask" && d.From == m.Name && d.Answer == "" && !d.Withdrawn {
			return true
		}
	}
	return false
}

// allCopies is every copy of every role, in the roles' order. Call with
// f.mu held.
func (f *Factory) allCopies() []*Member {
	var out []*Member
	for _, r := range f.roles {
		out = append(out, r.copies...)
	}
	return append(out, f.seatAside()...)
}

// dropCopy takes a copy out of the team; the caller stops its Pi outside
// the lock. Nothing of the role or of a task is lost. Call with f.mu held.
func (f *Factory) dropCopy(m *Member) {
	r := m.role
	var kept []*Member
	for _, c := range r.copies {
		if c != m {
			kept = append(kept, c)
		}
	}
	r.copies = kept
	f.members = f.allCopies()
	m.mu.Lock()
	m.gone = true
	m.mu.Unlock()
}

// scaleNote writes a line to the Scaling list and the role's log. Call
// with f.mu held.
func (f *Factory) scaleNote(role, text string) {
	f.scaleLogLine(role, text)
	f.emit(Event{Kind: "note", Member: role, Text: text})
}

// scaleLogLine writes a line to the Scaling list only. Call with f.mu
// held.
func (f *Factory) scaleLogLine(role, text string) {
	f.st.ScaleSeq++
	f.st.ScaleLog = append(f.st.ScaleLog, ScaleEntry{Seq: f.st.ScaleSeq, At: now(), Role: role, Text: text})
	if n := len(f.st.ScaleLog); n > keepScaleLog {
		f.st.ScaleLog = append([]ScaleEntry(nil), f.st.ScaleLog[n-keepScaleLog:]...)
	}
}

// noteStart counts a copy's Pi that would not start, or clears the count
// once one did.
func (f *Factory) noteStart(m *Member, err error) {
	if errors.Is(err, errClosed) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.fails, m.Name)
		return
	}
	fl := f.fails[m.Name]
	if fl == nil {
		fl = &startFail{}
		f.fails[m.Name] = fl
	}
	fl.n++
	fl.at = time.Now()
	fl.err = ClipRunes(firstLine(strings.TrimSpace(err.Error())), 200)
	f.wakeScale()
}

// PastHighest is the owner's pin past a role's highest, sent without
// anyway: the page asks Ask and sends it again.
type PastHighest struct{ Ask string }

func (e *PastHighest) Error() string {
	return e.Ask + " Send it again with anyway, or raise the highest."
}

// SetPin fixes a role at n copies, or gives it back to the loop when n is
// nil ("rig-roll decides"). by is "owner" or "lead". The owner may go past
// the role's highest only with anyway, and never past the team cap. The
// Lead fixes a number within the role's lowest and highest, says why, and
// never changes a number the owner fixed.
func (f *Factory) SetPin(role string, n *int, by, why string, anyway bool) (string, error) {
	why = strings.TrimSpace(why)
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.role(role)
	if r == nil {
		return "", fmt.Errorf("There is no member %q.", role)
	}
	if by != "lead" {
		by = "owner"
	}
	if err := f.checkPin(r, n, r.Lowest, r.Highest, by, why, anyway); err != nil {
		return "", err
	}
	return f.pinLocked(r, n, by, why), nil
}

// checkPin says whether by may fix role r at n (nil: rig-roll decides)
// with the role's range lowest..highest, which may be a range the same
// call is about to write. Call with f.mu held.
func (f *Factory) checkPin(r *Role, n *int, lowest, highest int, by, why string, anyway bool) error {
	label := f.memberName(r.Name)
	if r.Name == f.def.Foreman {
		return fmt.Errorf("%s leads the team and always runs as exactly one, so it cannot be scaled.", label)
	}
	old := f.st.Pins[r.Name]
	if by == "lead" {
		if why == "" {
			return errors.New("Say why, in a few plain words (why); it is kept in the Scaling log.")
		}
		if n != nil && *n == 0 {
			if st := f.stageFor(r.Name); st != "" {
				return fmt.Errorf("%s works the %s stage of the blueprint, so the Lead cannot fix it at 0 copies: that stage would never run. The owner can, on the page.", label, st)
			}
		}
		if old != nil && old.By == "owner" && !anyway {
			return fmt.Errorf("%s is fixed by the owner. Only the owner can change that, unless you use team_seat (action scale) with anyway true; the owner is told.", label)
		}
		if n != nil && (*n < lowest || *n > highest) && !anyway {
			return fmt.Errorf("%s can be fixed between %d and %d copies, its lowest and highest. To go past them, use team_seat (action scale) with anyway true, or change them with action bounds; the owner is told.", label, lowest, highest)
		}
		if n != nil {
			if *n < 0 {
				return errors.New("A fixed number is 0 or more.")
			}
			if c := f.st.Config.teamCap(); c > 0 && *n+1 > c {
				return fmt.Errorf("The team cap is %d copies, the Lead included, so %s cannot be fixed at %d. Raise the cap first (team_settings, action set, teamCap).", c, label, *n)
			}
		}
		return nil
	}
	if n == nil {
		return nil
	}
	if *n < 0 {
		return errors.New("A fixed number is 0 or more.")
	}
	if c := f.st.Config.teamCap(); c > 0 && *n+1 > c {
		return fmt.Errorf("The team cap is %d copies, the Lead included, so %s cannot be fixed at %d. Raise the team cap in Settings, Scaling first.", c, label, *n)
	}
	if *n > highest && !anyway {
		return &PastHighest{Ask: fmt.Sprintf("%s's highest is %d. Fix it at %d anyway?", label, highest, *n)}
	}
	return nil
}

// pinLocked writes a checked fixed number (or takes it away) and says so
// in the Scaling list. Call with f.mu held.
func (f *Factory) pinLocked(r *Role, n *int, by, why string) string {
	label := f.memberName(r.Name)
	old := f.st.Pins[r.Name]
	who := "by you"
	if by == "lead" {
		who = "by the Lead: " + strings.TrimSuffix(why, ".")
	} else if why != "" {
		who = "by you: " + strings.TrimSuffix(why, ".")
	}
	var text, result string
	if n == nil {
		if old == nil {
			return fmt.Sprintf("%s is already on %s.", label, wordDecides)
		}
		delete(f.st.Pins, r.Name)
		text = fmt.Sprintf("%s is back to %s, %s.", label, wordDecides, who)
		if !f.st.Config.NoScale {
			text += pastWords(len(r.copies)-r.Highest, fmt.Sprintf("%s's highest of %d", label, r.Highest))
		}
		result = fmt.Sprintf("%s is back to %s: rig-roll starts and stops its copies by the work waiting.", label, wordDecides)
	} else {
		if f.st.Pins == nil {
			f.st.Pins = map[string]*Pin{}
		}
		f.st.Pins[r.Name] = &Pin{N: *n, By: by, Why: why, At: time.Now().UTC().Format(time.RFC3339Nano)}
		text = fmt.Sprintf("Fixed %s at %d, %s.", label, *n, who)
		result = fmt.Sprintf("%s is fixed at %d %s. Idle copies over that stop at once; a copy that is working finishes its stage first, then stops.", label, *n, plural2(*n, "copy", "copies"))
	}
	f.scaleNote(r.Name, text)
	f.saveState()
	f.wakeScale()
	f.changed()
	return result
}

// sizePinFails lets a test make the fixed-number step of SetSize fail
// after the range was written.
var sizePinFails func() error

// SetSize is the owner's whole scale control in one call: the range
// (lowest and highest) and the choice, a fixed number n or nil for
// rig-roll decides. Everything is checked first, against the new range,
// so a refusal changes nothing; a fixed number past the new highest needs
// anyway. If the second step still fails, the old range is put back. Only
// what changed goes into the Scaling list.
func (f *Factory) SetSize(role string, lowest, highest int, n *int, anyway bool) (string, error) {
	f.mu.Lock()
	r := f.role(role)
	if r == nil {
		f.mu.Unlock()
		return "", fmt.Errorf("There is no member %q.", role)
	}
	label := f.memberName(r.Name)
	if r.Name == f.def.Foreman {
		f.mu.Unlock()
		return "", fmt.Errorf("%s leads the team and always runs as exactly one, so it cannot be scaled.", label)
	}
	if err := boundsErr(label, lowest, highest); err != nil {
		f.mu.Unlock()
		return "", err
	}
	if err := f.checkPin(r, n, lowest, highest, "owner", "", anyway); err != nil {
		f.mu.Unlock()
		return "", err
	}
	oldLo, oldHi := r.Lowest, r.Highest
	old := f.st.Pins[r.Name]
	// The same number is no change, whoever fixed it.
	samePin := (n == nil && old == nil) || (n != nil && old != nil && old.N == *n)
	f.mu.Unlock()
	var said []string
	moved := lowest != oldLo || highest != oldHi
	if moved {
		if err := f.setBounds(role, lowest, highest, "you"); err != nil {
			return "", err
		}
		said = append(said, fmt.Sprintf("%s runs between %d and %d copies.", label, lowest, highest))
	}
	if !samePin {
		err := error(nil)
		if sizePinFails != nil {
			err = sizePinFails()
		}
		var out string
		if err == nil {
			f.mu.Lock()
			if r = f.role(role); r == nil {
				err = fmt.Errorf("There is no member %q.", role)
			} else if err = f.checkPin(r, n, r.Lowest, r.Highest, "owner", "", true); err == nil {
				out = f.pinLocked(r, n, "owner", "")
			}
			f.mu.Unlock()
		}
		if err != nil {
			if moved {
				f.setBounds(role, oldLo, oldHi, "")
			}
			return "", err
		}
		said = append(said, out)
	}
	if len(said) == 0 {
		return "Nothing changed.", nil
	}
	return strings.Join(said, " "), nil
}

// ScaleRole is the Lead's scale_role tool: pin a role within its bounds,
// or give it back to the loop with count "auto".
func (f *Factory) ScaleRole(from, role string, n *int, why string) (string, error) {
	if f.RoleOf(from) != f.Lead() {
		return "", errors.New("Only the Lead can change how many copies a member runs.")
	}
	if f.RoleOf(role) != "" {
		role = f.RoleOf(role)
	}
	return f.SetPin(role, n, "lead", why, false)
}

// SetBounds writes a role's lowest and highest number of copies into its
// worker.md and reads the definition again. On a problem the old bounds are
// put back.
func (f *Factory) SetBounds(role string, lowest, highest int) error {
	return f.setBounds(role, lowest, highest, "you")
}

// boundsErr checks a range in plain words.
func boundsErr(label string, lowest, highest int) error {
	switch {
	case lowest < 0:
		return fmt.Errorf("%s: lowest must be 0 or more.", label)
	case highest < 1:
		return fmt.Errorf("%s: highest must be at least 1.", label)
	case highest < lowest:
		return fmt.Errorf("%s: highest must be at least lowest.", label)
	}
	return nil
}

// setBounds writes the range; who ("you", or the Lead with its reason) is
// said in the Scaling list. An empty who writes no line: a range put
// back after a failed SetSize is not news.
func (f *Factory) setBounds(role string, lowest, highest int, who string) error {
	f.mu.Lock()
	r := f.role(role)
	if r == nil {
		f.mu.Unlock()
		return fmt.Errorf("There is no member %q.", role)
	}
	label, lead := f.memberName(r.Name), r.Name == f.def.Foreman
	oldLo, oldHi := r.Lowest, r.Highest
	running := len(r.copies) // before the reload wakes the loop
	f.mu.Unlock()
	if lead {
		return fmt.Errorf("%s leads the team and always runs as exactly one, so it has no lowest or highest.", label)
	}
	if err := boundsErr(label, lowest, highest); err != nil {
		return err
	}
	if err := ofs.SetScale(DefDir(f.Project), r.Name, lowest, highest); err != nil {
		return err
	}
	if err := f.Reload(); err != nil {
		ofs.SetScale(DefDir(f.Project), r.Name, oldLo, oldHi)
		f.Reload()
		return err
	}
	f.mu.Lock()
	if who != "" {
		text := fmt.Sprintf("%s's lowest is now %d and its highest %d, by %s.", label, lowest, highest, strings.TrimSuffix(who, "."))
		if f.st.Pins[r.Name] == nil && !f.st.Config.NoScale {
			text += pastWords(running-highest, "it")
		}
		f.scaleNote(r.Name, text)
	}
	f.saveState()
	f.mu.Unlock()
	f.wakeScale()
	f.changed()
	return nil
}

// ScaleView is the Scaling list and what it stands on, for the API.
type ScaleView struct {
	Summary       string          `json:"summary"`
	TeamCap       int             `json:"teamCap"`
	IdleMinutes   float64         `json:"idleMinutes"`
	SlowAtPercent int             `json:"slowAtPercent"`
	Roles         []ScaleRoleView `json:"roles"`
	Holds         []ScaleHold     `json:"holds"`
	Entries       []ScaleEntry    `json:"entries"` // newest first
	Pins          map[string]*Pin `json:"pins"`
	// Notes are standing reasons why copies would not help now: a folder
	// without git, or work waiting for the Lead, who runs as one.
	Notes []string `json:"notes"`
	// Tasks are the open tasks and where each stands, in the same words
	// as task_list and the page's list (place.go).
	Tasks []TaskPlace `json:"tasks"`
}

// ScaleRoleView is one role's size.
type ScaleRoleView struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"displayName"`
	Lead        bool     `json:"lead,omitempty"`
	Copies      []string `json:"copies"`
	Lowest      int      `json:"lowest"`
	Highest     int      `json:"highest"`
	Pin         *Pin     `json:"pin,omitempty"`
	Waiting     int      `json:"waiting"`
}

// Scale returns the Scaling list with the roles, pins and holds.
func (f *Factory) Scale() ScaleView {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.st.Config
	v := ScaleView{Summary: f.teamLine(0), TeamCap: c.teamCap(), IdleMinutes: c.idleWait().Minutes(), SlowAtPercent: c.slowAt(),
		Roles: []ScaleRoleView{}, Holds: []ScaleHold{}, Entries: []ScaleEntry{}, Pins: map[string]*Pin{}, Notes: []string{}}
	if !f.git {
		v.Notes = append(v.Notes, f.oneByOneNote())
	}
	if _, line := f.leadQueueInfo(); line != "" {
		v.Notes = append(v.Notes, "The Lead always runs as one, so more copies do not help with this: "+line+".")
	}
	for _, r := range f.roles {
		rv := ScaleRoleView{Name: r.Name, DisplayName: f.memberName(r.Name), Lead: r.Name == f.def.Foreman, Copies: []string{},
			Lowest: r.Lowest, Highest: r.Highest, Waiting: len(f.roleLine(r.Name)) + f.msgWait[r.Name]}
		for _, m := range r.copies {
			rv.Copies = append(rv.Copies, m.Copy)
		}
		if p := f.st.Pins[r.Name]; p != nil {
			cp := *p
			rv.Pin = &cp
			v.Pins[r.Name] = &cp
		}
		v.Roles = append(v.Roles, rv)
		if h, ok := f.holds[r.Name]; ok {
			v.Holds = append(v.Holds, h)
		}
	}
	for i := len(f.st.ScaleLog) - 1; i >= 0; i-- {
		v.Entries = append(v.Entries, f.st.ScaleLog[i])
	}
	v.Tasks = append([]TaskPlace{}, f.places()...)
	if f.drain {
		v.Notes = append(v.Notes, fmt.Sprintf("A rebuild of rig-roll waits for %s: no new stage starts.", stagesWord(f.drainStages())))
	}
	return v
}

// teamLine is the one-line team summary (spec section 8): each role with
// its count, what changed since the entry after seq, and the holds. Call
// with f.mu held.
func (f *Factory) teamLine(since int) string {
	var parts []string
	for _, r := range f.roles {
		if r.Name == f.def.Foreman {
			continue
		}
		label := f.memberName(r.Name)
		p := fmt.Sprintf("%s ×%d", label, len(r.copies))
		if pin := f.st.Pins[r.Name]; pin != nil {
			p += " fixed"
		}
		bounds := fmt.Sprintf("%d to %d", r.Lowest, r.Highest)
		var last string
		for _, e := range f.st.ScaleLog {
			if e.Seq > since && e.Role == r.Name {
				last = e.Text
			}
		}
		if last != "" {
			last = strings.TrimSuffix(strings.TrimSuffix(last, "."), " for "+label)
			if !strings.HasPrefix(last, label) {
				// "Started Builder-2: ..." reads on as "started Builder-2";
				// a line that starts with the role's name keeps it as written.
				last = strings.ToLower(last[:1]) + last[1:]
			}
			bounds += "; " + last
		}
		p += " (" + bounds + ")"
		parts = append(parts, p)
	}
	line := "Team: " + strings.Join(parts, ", ") + "."
	if f.st.Config.NoScale {
		line += " Scaling is off."
	} else {
		line += " Scaling is on."
	}
	var held []string
	for _, r := range f.roles {
		if h, ok := f.holds[r.Name]; ok {
			held = append(held, fmt.Sprintf("%s (%s)", f.memberName(r.Name), h.Short))
		}
	}
	if len(held) > 0 {
		line += " Held: " + strings.Join(held, ", ") + "."
	}
	return line
}

// leadTeamLine is the team line the Lead's next prompt starts with, when
// the team's size changed since its last turn; it marks it told. A change
// of size never makes a Lead turn of its own. Call with f.mu held.
func (f *Factory) leadTeamLine() string {
	if f.st.ScaleSeq <= f.st.ScaleTold {
		return ""
	}
	line := f.teamLine(f.st.ScaleTold)
	f.st.ScaleTold = f.st.ScaleSeq
	return line
}

// ScalingSign is the top bar's sign of whether scaling is on, worked out
// from the real state (autoscaling design, section 16).
type ScalingSign struct {
	Enabled bool   `json:"enabled"` // the switch in Settings, Scaling
	State   string `json:"state"`   // off | noroom | fixed | held | on
	Text    string `json:"text"`    // the sign
	Hint    string `json:"hint"`    // what to change, or what it means
	Copies  int    `json:"copies"`  // copies running, the Lead included
	TeamCap int    `json:"teamCap"` // 0 is no cap
	Waiting int    `json:"waiting"` // tasks that wait because Scaling is off
}

// signRole is a role other than the Lead as the sign sees it.
type signRole struct {
	Label           string
	Lowest, Highest int
	Pin             *Pin
}

// The words of the two choices on a role's scale control.
const (
	wordDecides = "rig-roll decides"
	wordFixed   = "Fixed number"
)

// scalingState says whether scaling is on. The first state that fits wins:
// switched off, no room (no role's highest is above its lowest), fixed
// (every role with room is fixed by hand), held (the loop holds work back
// for the cap, the slow-down point or the daily limit), or on. The sign
// says "off" only when the switch is off: with the switch on, no room and
// fixed are on with nothing to grow, and the text says why.
func scalingState(enabled bool, roles []signRole, holds []ScaleHold, copies, teamCap int) ScalingSign {
	s := ScalingSign{Enabled: enabled, Copies: copies, TeamCap: teamCap}
	count := fmt.Sprintf("%d %s", copies, plural2(copies, "copy", "copies"))
	if teamCap > 0 {
		count = fmt.Sprintf("%d of %d copies", copies, teamCap)
	}
	fixed := func(r signRole) string {
		by := "you"
		if r.Pin.By == "lead" {
			by = "the Lead"
		}
		return fmt.Sprintf("fixed at %d by %s", r.Pin.N, by)
	}
	var room, free, pinned []signRole
	for _, r := range roles {
		if r.Pin != nil {
			pinned = append(pinned, r)
		}
		if r.Highest > r.Lowest {
			room = append(room, r)
			if r.Pin == nil {
				free = append(free, r)
			}
		}
	}
	labels := func(rs []signRole, f func(signRole) string) string {
		var out []string
		for _, r := range rs {
			out = append(out, f(r))
		}
		return joinAnd(out)
	}
	switch {
	case !enabled:
		s.State = "off"
		s.Text = "Scaling: off · " + count
		s.Hint = "Every role stays at its lowest; a copy that ends is still replaced. Switch Scaling on in Settings, Scaling to let rig-roll add copies when work waits."
	case len(room) == 0:
		s.State = "noroom"
		s.Text = "Scaling: on · no role has room to grow: each has the same lowest and highest"
		s.Hint = "Raise Highest for a role in Settings, Members."
		if len(pinned) > 0 {
			s.Hint = "Raise Highest for a role in Settings, Members, and choose “" + wordDecides + "” for " +
				labels(pinned, func(r signRole) string { return r.Label + " (" + fixed(r) + ")" }) + "."
		}
	case len(free) == 0:
		s.State = "fixed"
		var parts []string
		for _, r := range room {
			parts = append(parts, r.Label+" is "+fixed(r))
		}
		s.Text = "Scaling: on · " + strings.Join(parts, ", ") + " · no other role has room to grow"
		s.Hint = "Open Settings, Members and choose “" + wordDecides + "” instead of “" + wordFixed + "” for " + labels(room, func(r signRole) string { return r.Label }) + "."
	default:
		for _, h := range holds {
			if h.Kind == "failing" || h.Kind == "highest" {
				continue
			}
			by := h.Short
			if h.Kind == "slow" {
				by = "the slow-down point"
			}
			s.State = "held"
			s.Text = "Scaling: on, held by " + by + " · " + count
			s.Hint = h.Wait
			return s
		}
		s.State = "on"
		s.Text = "Scaling: on · " + count
		if len(pinned) > 0 {
			s.Text += " · " + labels(pinned, func(r signRole) string { return r.Label + " is " + fixed(r) })
		}
		s.Hint = "rig-roll starts and stops copies of " + labels(free, func(r signRole) string { return r.Label }) +
			" by the work waiting, within each role's lowest and highest."
	}
	return s
}

// joinAnd joins words as "a", "a and b", "a, b and c".
func joinAnd(ws []string) string {
	switch len(ws) {
	case 0:
		return ""
	case 1:
		return ws[0]
	}
	return strings.Join(ws[:len(ws)-1], ", ") + " and " + ws[len(ws)-1]
}

// scalingSign is the sign for the factory now. Call with f.mu held.
func (f *Factory) scalingSign() ScalingSign {
	var roles []signRole
	var holds []ScaleHold
	copies := 0
	for _, r := range f.roles {
		copies += len(r.copies)
		if r.Name == f.def.Foreman {
			continue
		}
		roles = append(roles, signRole{Label: f.memberName(r.Name), Lowest: r.Lowest, Highest: r.Highest, Pin: f.st.Pins[r.Name]})
		if h, ok := f.holds[r.Name]; ok {
			holds = append(holds, h)
		}
	}
	s := scalingState(!f.st.Config.NoScale, roles, holds, copies, f.st.Config.teamCap())
	if n := f.offWaiting(); n > 0 { // switch.go
		s.Waiting = n
		wait := fmt.Sprintf("%d %s", n, plural2(n, "task waits", "tasks wait"))
		s.Text = "Scaling: off · " + wait
		s.Hint = wait + " because Scaling is off. Switch it on in Settings, Scaling, and rig-roll adds copies while work waits."
	}
	return s
}

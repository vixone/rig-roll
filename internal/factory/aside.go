package factory

import (
	"fmt"
	"slices"
	"time"
)

// The Lead's second session (design 4.7). A new task waits for the Lead to
// size it, so while the Lead is on something long a second, short-lived
// session of it takes the size and brief turns, and nothing else. It is a
// Member of its own, lead-2, with the Lead's prompt and notes; it is no
// copy of the role, so the Lead stays one member on the page and in Scaling.

var (
	// asideAfter is how long such a turn waits for the Lead's own session first.
	asideAfter = time.Minute
	// asideKeep is how long the unused session is taken up again (the model's
	// cache holds it about that long); later it starts empty.
	asideKeep = 5 * time.Minute
	asideTick = time.Second
)

// asideMayCall are the hub calls the second session's Pi may make.
var asideMayCall = []string{"guard", "hold", "limit_seen", "note_add", "note_list", "note_search", "log_search", "log_add"}

// AsideMay says whether the second session may make a hub call.
func AsideMay(tool string) bool { return slices.Contains(asideMayCall, tool) }

// IsAside says whether a member's name is the Lead's second session.
func (f *Factory) IsAside(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.aside != nil && f.aside.Copy == name || f.looker != nil && f.looker.Copy == name
}

// seatAside makes the second session's member, once the roles are built.
// Its Pi starts only when it has a turn. Call with f.mu held.
func (f *Factory) seatAside() []*Member {
	r := f.role(f.def.Foreman)
	if r == nil {
		return nil
	}
	if f.aside == nil || f.aside.Name != r.Name {
		f.aside = &Member{f: f, Name: r.Name, Copy: r.Name + "-2", N: 1, aside: true, session: "-", status: "idle", idle: closedChan()}
	}
	f.aside.role, f.aside.Kind, f.aside.Index = r, r.Kind, r.Index
	return []*Member{f.aside, f.seatLook(r)}
}

// asideTools is all the second session gets: it reads, and it keeps notes
// and log entries. Within the worker's own allowlist.
func (f *Factory) asideTools(allow []string) []string {
	var out []string
	for _, t := range ReadOnlyTools {
		if allow == nil || slices.Contains(allow, t) {
			out = append(out, t)
		}
	}
	if f.opt.TeamTools {
		out = append(out, "note_add", "note_list", "note_search", "log_search", "log_add")
	}
	return out
}

// leadBusy says whether the Lead's own session is on something. Call with
// f.mu held.
func (f *Factory) leadBusy() bool {
	for _, t := range f.st.LeadQueue {
		if t.Running && !t.Aside {
			return true
		}
	}
	lead := f.member(f.def.Foreman)
	return lead != nil && (lead.Busy() || lead.idleNoting())
}

// asideNext is the turn the second session takes now, or nil. last is the
// task it sized last: a second try for it does not wait. Call with f.mu held.
func (f *Factory) asideNext(last string) *LeadTurn {
	if f.noStarts() || f.st.Held || f.aside == nil || !f.leadBusy() {
		return nil
	}
	for _, t := range f.leadOrder() {
		if t.Kind != "size" && t.Kind != "brief" || t.Running || t.Main || f.leadWait[t.ID] == nil {
			continue
		}
		if at, _ := time.Parse(time.RFC3339, t.At); !t.Follow && t.Task != last && time.Since(at) < asideAfter {
			continue
		}
		return t
	}
	return nil
}

// asideLoop takes the second session's turns, one at a time.
func (f *Factory) asideLoop() {
	defer f.engine.Done()
	tick := time.NewTicker(asideTick)
	defer tick.Stop()
	for {
		select {
		case <-f.closed:
			return
		case <-tick.C:
		}
		var m *Member
		for next := f.asideTurn(); next != nil; next = f.asideTurn() {
			m = next
		}
		if m != nil {
			m.shutdown() // nothing waits: no Pi is kept for it
		}
	}
}

// asideTurn gives the second session one turn and hands its answer to the
// run that waits. It returns the member, or nil when there was no turn.
func (f *Factory) asideTurn() *Member {
	f.mu.Lock()
	m, last := f.aside, ""
	if m != nil {
		m.mu.Lock()
		last = m.current
		m.mu.Unlock()
	}
	t := f.asideNext(last)
	if t == nil {
		f.mu.Unlock()
		return nil
	}
	t.Running, t.Aside = true, true
	t.Began = time.Now().UTC().Format(time.RFC3339Nano)
	f.saveState()
	f.leadChanged(t.Task)
	turn, images := *t, f.leadImgs[t.ID]
	stale := time.Since(m.usedAt) > asideKeep // also after a restart
	f.mu.Unlock()
	f.changed()
	if stale || m.overThreshold() {
		f.asideFresh(m)
	}
	// The turn's own words only: news told once is for the Lead's session.
	var res leadResult
	res.reply, res.aborted, res.err = m.askTurn(turnHeader(&turn)+turn.Prompt, images, turn.ReplyTo, turn.Task, "", activityOf(&turn))
	if res.err == errClosed || f.isClosed() {
		return nil // the turn stays in the queue and is asked after the restart
	}
	m.refreshStats() // before its Pi may stop, or the cost is lost
	f.mu.Lock()
	m.usedAt = time.Now()
	ch := f.leadWait[turn.ID]
	passed := passLine.MatchString(res.reply) // a task of several parts (split.go)
	again := ch != nil && (res.err != nil || res.aborted || passed)
	if again {
		// The Lead's own session takes it instead.
		for _, x := range f.st.LeadQueue {
			if x.ID == turn.ID {
				x.Running, x.Aside, x.Main = false, false, true
			}
		}
	} else {
		f.removeTurn(turn.ID)
		delete(f.leadWait, turn.ID)
		if ch == nil {
			f.lateAnswer(&turn)
		}
	}
	f.saveState()
	f.leadChanged(turn.Task)
	f.mu.Unlock()
	f.changed()
	f.kickLead()
	switch {
	case again && passed:
		f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: "The second session found several parts in " + turn.Task + " and cannot file tasks, so the Lead takes that turn itself."})
	case again:
		f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: "The second session gave no answer for " + turn.Task + ", so " + f.Named("the Lead") + " takes that turn itself."})
	case ch != nil:
		ch <- res
	}
	return m
}

// asideFresh puts the second session on an empty one: it has no work to hand
// over, so no note is written.
func (f *Factory) asideFresh(m *Member) {
	f.mu.Lock()
	key, s := m.sessKey(), m.sess()
	s.Fresh++
	s.ID = fmt.Sprintf("%s.%d", key, s.Fresh)
	m.freshPinLocked(key)
	f.saveState()
	f.mu.Unlock()
	m.mu.Lock()
	m.needRestart = true
	m.ctx = ContextUsage{}
	m.mu.Unlock()
}

// lateAnswer logs an answer no run waits for. Call with f.mu held.
func (f *Factory) lateAnswer(turn *LeadTurn) {
	if it := f.items[turn.Task]; it != nil && driven(turn.Kind) {
		// The task moved while the Lead was on it.
		f.logMove(MoveLine{Task: it.ID, From: it.Lane, To: it.Lane, Who: "rig-roll", Gen: it.Gen,
			Why: f.named("Dropped a late Lead answer (") + turnWords(turn.Kind) + ", " + turn.ID + "): the task moved while the Lead was on it."})
	}
}

// asideInfo puts what the second session is on into the Lead's info, and into
// its status while the Lead's own session is idle. Call with f.mu held.
func (f *Factory) asideInfo(info *MemberInfo) {
	if !info.Lead {
		return
	}
	// The sizing session first; else the retro's look (retrolook.go).
	for _, m := range []*Member{f.aside, f.looker} {
		if m == nil {
			continue
		}
		m.mu.Lock()
		working, activity := m.status == "working", m.activity
		m.mu.Unlock()
		if !working || activity == "" {
			continue
		}
		info.Also = activity
		if info.Status != "working" {
			info.Status, info.StatusText = "working", activity
		}
		return
	}
}

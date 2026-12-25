package factory

// A session that lives across tasks (the Lead's, a member's own chat and a
// copy's) starts fresh in idle time: right after the turn that took its
// context past the team's limit, while the model's prompt cache is still
// warm, so the next turn starts at once on a small context. A copy's session
// for one task keeps starting fresh before its next request (askWith), since
// most of those never get another turn.

// idleFreshWords is the chat's note when a fresh start happens in idle time.
const idleFreshWords = "Starting a fresh session while idle because its context passed the team's limit. Asking for a handover note first."

// idleFailWords follows a handover note that failed or was stopped.
const idleFailWords = "The handover note failed, so the session was kept. It is tried again before the next turn"

// beforeIdleNote is a test seam: called just before the handover prompt of
// an idle fresh start is sent.
var beforeIdleNote = func(m *Member) {}

// afterIdleStats is a test seam: called after an idle fresh start read the
// context size, before it takes a lock and decides on a note.
var afterIdleStats = func(m *Member) {}

// idleFresh reads the context size after a turn and, when the copy is on a
// chat (ownChat) and at or past the limit, starts it fresh now. It does
// nothing while the team is held by the daily limit, once a rebuild or close
// has begun, or while another turn holds the copy; the fresh start then
// happens before the next turn, as before. A failed note is not tried again
// here.
func (m *Member) idleFresh() {
	f := m.f
	if !m.idleScope() {
		m.refreshStats()
		return
	}
	// Reading the context size is no work: it holds no lock, so a Fresh
	// start or a message never waits for it or is told the copy is busy.
	m.refreshStats()
	afterIdleStats(m)
	if m.Busy() || !m.overThreshold() {
		f.changed()
		return
	}
	m.idleMu.Lock()
	defer m.idleMu.Unlock()
	if !m.askMu.TryLock() {
		// Another turn holds it: that turn does its own check.
		return
	}
	defer m.askMu.Unlock()
	// Again, now that no turn can begin: one may have run meanwhile.
	if m.Busy() || !m.overThreshold() {
		f.changed()
		return
	}
	// Only a note that will be written counts as working (Busy,
	// drainStages): a rebuild must not wait for less. The claim and the
	// look at the drain happen
	// under f.mu, so a drain either counts the note or stops it here.
	if !m.claimIdleNote() {
		f.changed()
		return
	}
	defer func() {
		m.mu.Lock()
		m.idleNote = false
		m.mu.Unlock()
		f.changed()
	}()
	beforeIdleNote(m)
	if err := m.freshSaying(idleFreshWords); err != nil {
		f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: idleFailWords + ". " + err.Error()})
	}
}

// idleScope says whether an idle fresh start may happen for the copy now.
func (m *Member) idleScope() bool {
	f := m.f
	if f.isClosed() {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return m.idleScopeLocked()
}

// idleScopeLocked is idleScope's rule. Call with f.mu held.
func (m *Member) idleScopeLocked() bool {
	f := m.f
	return !f.shut && !f.drain && !f.overLimit() && f.st.Config.handoverAt() > 0 &&
		m.ownChat(m.sessKey())
}

// claimIdleNote marks the copy as writing its idle handover note, when
// an idle fresh start may still happen (idleScope), in one step under
// f.mu with drainStages and Busy. It reports whether it did.
func (m *Member) claimIdleNote() bool {
	f := m.f
	if f.isClosed() {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !m.idleScopeLocked() {
		return false
	}
	m.mu.Lock()
	m.idleNote = true
	m.mu.Unlock()
	f.changed()
	return true
}

// idleNoting says whether the copy writes a handover note in idle time.
func (m *Member) idleNoting() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.idleNote
}

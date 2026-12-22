package factory

// A session that lives across tasks (the Lead's, and a member's own chat)
// starts fresh in idle time: right after the turn that took its context
// past the team's limit, while the model's prompt cache is still warm, so
// the next turn starts at once on a small context. A copy's session for
// one task keeps starting fresh before its next request (askWith), since
// most of those never get another turn.

// idleFreshWords is the chat's note when a fresh start happens in idle time.
const idleFreshWords = "Starting a fresh session while idle because its context passed the team's limit. Asking for a handover note first."

// idleFailWords follows a handover note that failed or was stopped.
const idleFailWords = "The handover note failed, so the session was kept. It is tried again before the next turn"

// beforeIdleNote is a test seam: called just before the handover prompt of
// an idle fresh start is sent.
var beforeIdleNote = func(m *Member) {}

// idleFresh reads the context size after a turn and, when the copy is on
// its role's own chat session and at or past the limit, starts it fresh
// now. It does nothing while the team is held by the daily limit, once a
// rebuild or close has begun, or while another turn holds the copy; the
// fresh start then happens before the next turn, as before. A failed note
// is not tried again here.
func (m *Member) idleFresh() {
	f := m.f
	if !m.idleScope() {
		m.refreshStats()
		return
	}
	m.idleMu.Lock()
	defer m.idleMu.Unlock()
	if !m.askMu.TryLock() {
		// Another turn holds it: that turn does its own check.
		m.refreshStats()
		return
	}
	defer m.askMu.Unlock()
	m.refreshStats()
	if !m.idleScope() || m.Busy() || !m.overThreshold() {
		f.changed()
		return
	}
	// The copy counts as working from here, so a rebuild never cuts the
	// note (Busy, drainStages). Not earlier: a copy under the limit writes
	// no note, and must not count as working while its size is read.
	m.mu.Lock()
	m.idleNote = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.idleNote = false
		m.mu.Unlock()
		f.changed()
	}()
	// Looked at again: the drain or a close may have begun meanwhile, and
	// it has either seen the mark above or is seen here.
	if !m.idleScope() {
		return
	}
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
	return !f.shut && !f.drain && !f.overLimit() && f.st.Config.handoverAt() > 0 &&
		m.sessKey() == f.chatSession(m.Name)
}

// idleNoting says whether the copy writes a handover note in idle time.
func (m *Member) idleNoting() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.idleNote
}

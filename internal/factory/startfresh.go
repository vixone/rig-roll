package factory

import "time"

// A stage that begins in an almost full chat passes the team's limit after
// a few calls and is moved in the middle (midstage.go). So it starts in a
// fresh session from the beginning. A chat whose Pi is not running has a
// size too: it is kept with the session.

// stageFreshShare is the share of the team's limit, in percent, at which a
// member's stage starts in a fresh session.
const stageFreshShare = 85

// freshForStage starts the copy fresh before a stage's turn when its
// session is at the line. The handover note costs a load of the whole chat:
// it is asked for only while the model's cache holds it (asideKeep), since
// the stage's request brings the brief and the folder holds the work.
func (m *Member) freshForStage() error {
	f := m.f
	// A turn still under way (a message to the copy) ends first.
	if p := m.running(); p != nil {
		select {
		case <-m.idleChan():
		case <-p.Done():
		case <-f.closed:
			return errClosed
		}
	}
	f.mu.Lock()
	at, key, s := f.st.Config.handoverAt(), m.sessKey(), m.sess()
	tokens, called := s.Tokens, s.Called
	f.mu.Unlock()
	if at <= 0 || tokens < at*stageFreshShare/100 {
		return nil
	}
	if time.Since(called) < asideKeep {
		// The note is asked for only of a running Pi (freshSaying).
		if err := m.ensure(); err != nil {
			return err
		}
		return m.freshLocked("its context is close to the team's limit")
	}
	f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: "Starting a fresh session before the stage because its context is close to the team's limit. No handover note: the model's cache has run out, so writing one would load the whole chat again. The stage's request brings what it needs."})
	return m.startFreshOn(key, "")
}

// onPiSession changes what is kept about the session the running Pi is on,
// unless that line has moved on to a fresh one.
func (m *Member) onPiSession(change func(s *SessionState)) {
	m.mu.Lock()
	s, id := m.piSess, m.piID
	m.mu.Unlock()
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	if s != nil && s.ID == id {
		change(s)
		m.f.saveState()
	}
}

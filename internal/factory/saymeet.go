package factory

import "sync"

// A message and a turn that start together. Only whoever marked the member
// busy sends it a prompt: anyone else steers, and only once that prompt is
// with Pi.

// sayWaits is a test's hook: a message is about to wait for that prompt.
var sayWaits = func(m *Member) {}

// sendingLocked marks the words of whoever just marked m busy as on their
// way to Pi, until the returned func is called. Call with m.mu held.
func (m *Member) sendingLocked() (sent func()) {
	ch := make(chan struct{})
	m.sending = ch
	return sync.OnceFunc(func() {
		m.mu.Lock()
		if m.sending == ch { // not a later one's: its Pi may have ended
			m.sending = nil
		}
		m.mu.Unlock()
		close(ch)
	})
}

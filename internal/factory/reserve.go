package factory

// A copy picked for a message is marked busy only once its Pi has the words,
// which can take as long as its Pi takes to start. Until then it is reserved:
// no other message and no other task's stage moves it off the session.

// reserve holds m for a message until the returned func is called. Call with
// f.mu held; call the func without it.
func (f *Factory) reserve(m *Member) (given func()) {
	m.coming++
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		m.coming--
		f.free.Broadcast()
		f.wakeScale()
	}
}

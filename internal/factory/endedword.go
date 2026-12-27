package factory

// endedWord is what the chat says when a copy's Pi ends by itself. Of a role
// that may run several copies, an extra one is dropped and not started again,
// so the line promises only that the role is reached (T-427).
func (f *Factory) endedWord(m *Member) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m.Name != f.def.Foreman {
		most := m.role.Highest
		if p := f.st.Pins[m.Name]; p != nil {
			most = p.N // a fixed number stands in for the range
		}
		if most > 1 || len(m.role.copies) > 1 {
			return "This member's Pi ended unexpectedly. Write to " + m.Name + ": your message reaches a copy, this one or another. "
		}
	}
	return f.named("This member's Pi ended unexpectedly. The next message starts it again with the same session. ")
}

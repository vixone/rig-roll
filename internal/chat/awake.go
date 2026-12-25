package chat

// The switch that keeps this computer awake for the phone, so that the bot
// answers while every team is idle. The hub does the holding (hub/awake.go).

// SetAwake saves the switch. It stays over a new token and an unpair.
func (b *Bridge) SetAwake(on bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	was := b.st.Awake
	b.st.Awake = on
	if err := b.save(); err != nil {
		b.st.Awake = was
		return err
	}
	b.opt.Teams.Changed()
	return nil
}

// KeepsAwake says whether the phone wants the computer awake now.
func (b *Bridge) KeepsAwake() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.opt.CanAwake && b.st.Awake && b.st.Phone != nil
}

package chat

// A paused team on the phone (docs/design.md 8.12): /status and the notice
// that a pause began carry Resume.

// resumeData starts the data of a Resume button.
const resumeData = "resume:"

// buttons puts them under the last piece that waits to be sent. Call with
// b.mu held.
func (b *Bridge) buttons(buttons []Button) {
	if n := len(b.st.Out); n > 0 && len(buttons) > 0 {
		b.st.Out[n-1].Buttons = buttons
	}
}

// resumeButtons is a Resume button for each paused team.
func (b *Bridge) resumeButtons() (out []Button) {
	teams := b.opt.Teams.ChatTeams()
	for _, t := range teams {
		if s, ok := b.opt.Teams.Standing(t.ID); ok && s.Paused != "" {
			out = append(out, Button{"Resume " + label(teams, t), resumeData + t.ID})
		}
	}
	return out
}

// answerResume does what a press of Resume asks, and says what went on.
func (b *Bridge) answerResume(p *press, token string) {
	said, err := b.opt.Teams.ResumeTeam(p.Team)
	if err != nil {
		said = err.Error()
	}
	b.mu.Lock()
	if b.st.Press != p {
		b.mu.Unlock()
		return // unpaired meanwhile
	}
	b.st.Press = nil
	b.put(teamKey{Team: p.Team}, said)
	if err := b.save(); err != nil {
		b.opt.Log("chat.json could not be saved: " + err.Error())
	}
	b.mu.Unlock()
	kick(b.wakeTx)
	if err := b.opt.Service.Ack(b.ctx, token, p.Ack, ""); err != nil {
		b.opt.Log("a press could not be answered: " + err.Error())
	}
}

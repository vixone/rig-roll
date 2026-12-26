package hub

// The hub's side of the phone's pictures (internal/chat/pictures.go).

// SayPictures gives a team's Lead the owner's words and pictures.
func (h *Hub) SayPictures(team, text, quote, ref string, pictures [][]byte) (bool, bool, error) {
	f := h.Factory(team)
	if f == nil {
		return false, false, errNoTeam
	}
	return f.SayQuoted(text, quote, ref, pictures)
}

// AddPictureTask puts a task with pictures from the phone in a team's line.
func (h *Hub) AddPictureTask(team, text, ref string, pictures [][]byte) (string, bool, error) {
	f := h.Factory(team)
	if f == nil {
		return "", false, errNoTeam
	}
	return f.NewOutsidePictureTask(text, ref, pictures)
}

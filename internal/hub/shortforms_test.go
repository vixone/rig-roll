package hub

// Short forms of AddLinkWhen that only the tests call.

// AddLink makes a link for finished work, into the waiting lane.
func (h *Hub) AddLink(from, to, prompt string, ask bool) (Link, error) {
	return h.AddLinkWhen(from, to, prompt, ask, "", "")
}

// AddLinkInto is AddLink with the lane the work lands in.
func (h *Hub) AddLinkInto(from, to, prompt string, ask bool, into string) (Link, error) {
	return h.AddLinkWhen(from, to, prompt, ask, into, "")
}

package factory

import (
	"errors"
	"slices"
	"strings"
)

// A message from outside the page (the owner's phone, internal/chat) reaches
// the Lead as his words on the page do: a turn of the Lead's queue, ahead of
// the tasks' mail, and no task. Its ref names it there. The team remembers
// the refs it took, so a message handed in twice is taken once, and keeps the
// Lead's answer until it has gone back. Both are saved with the queue.

// outsideKept is how many refs are remembered. A second delivery comes right
// after a restart or a lost connection, never hundreds of messages later.
const outsideKept = 200

// OutsideReply is the Lead's answer to a message from outside. With Stopped
// or Failed there is none.
type OutsideReply struct {
	Ref     string `json:"ref"`
	Text    string `json:"text,omitempty"`
	Stopped bool   `json:"stopped,omitempty"`
	Failed  bool   `json:"failed,omitempty"`
}

// SayOutside gives the Lead the owner's words from outside the page. waits
// says that the Lead has other words of his, or a task's turn, to finish
// first. An error means the message was not taken.
func (f *Factory) SayOutside(text, ref string) (waits bool, err error) {
	waits, _, err = f.SayOutsidePictures(text, ref, nil)
	return waits, err
}

// SayOutsidePictures is SayOutside with pictures (phonepictures.go), with
// words or without. blind says the Lead's model takes no images, so it got
// their paths only.
func (f *Factory) SayOutsidePictures(text, ref string, pictures [][]byte) (waits, blind bool, err error) {
	return f.SayQuoted(text, "", ref, pictures)
}

// SayQuoted is SayOutsidePictures for words that answer a message on the
// phone: quote is that message (phonequote.go), "" for none.
func (f *Factory) SayQuoted(text, quote, ref string, pictures [][]byte) (waits, blind bool, err error) {
	text = strings.TrimSpace(text)
	if text == "" && len(pictures) == 0 {
		return false, false, errors.New("There is nothing to send.")
	}
	// lead is who the message is for, nil when the ref was taken. Call with
	// f.mu held.
	lead := func() (*Member, error) {
		m := f.member(f.def.Foreman)
		switch {
		case m == nil:
			return nil, errors.New("This factory has no Lead.")
		case f.shut || f.isClosed():
			return nil, errClosed
		case f.st.Held: // it would not be answered
			return nil, f.errHeld()
		case slices.Contains(f.st.OutsideTaken, ref):
			return nil, nil
		}
		return m, nil
	}
	f.mu.Lock()
	m, err := lead()
	f.mu.Unlock()
	if m == nil {
		return false, false, err
	}
	var images []Image
	if len(pictures) > 0 {
		// Without f.mu: it starts the Lead's Pi.
		if text, _, images, err = f.phonePictures(m, text, ref, pictures); err != nil {
			return false, false, err
		}
		blind = len(images) == 0
	}
	f.mu.Lock()
	if m, err = lead(); m == nil {
		f.mu.Unlock()
		return false, false, err
	}
	for _, t := range f.st.LeadQueue {
		waits = waits || t.Running && !t.Aside || t.Owner
	}
	queue, taken := f.st.LeadQueue, f.st.OutsideTaken
	turn := &LeadTurn{ID: f.nextID("L"), Kind: "owner", Prompt: asReply(quote, text), Owner: true, Ref: ref, At: now()}
	f.st.LeadQueue = append(queue, turn)
	f.st.OutsideTaken = append(taken, ref)
	if n := len(f.st.OutsideTaken); n > outsideKept {
		f.st.OutsideTaken = f.st.OutsideTaken[n-outsideKept:]
	}
	f.keepImages(turn, images)
	if err := f.writeState(); err != nil {
		f.st.LeadQueue, f.st.OutsideTaken = queue, taken
		f.forgetImages(turn.ID)
		f.mu.Unlock()
		return false, false, err
	}
	f.emit(Event{Kind: "you", Member: m.Name, Text: text, Quote: quote, Via: "phone"})
	f.leadChanged()
	f.mu.Unlock()
	f.changed()
	f.kickLead()
	return waits, blind, nil
}

// keepOutside keeps the answer of an ended turn that came from outside. Call
// with f.mu held; the caller saves.
func (f *Factory) keepOutside(t *LeadTurn, res leadResult) {
	if t.Ref == "" {
		return
	}
	r := OutsideReply{Ref: t.Ref}
	switch {
	case res.aborted:
		r.Stopped = true
	case res.err != nil || strings.TrimSpace(res.reply) == "":
		r.Failed = true
	default:
		r.Text = res.reply
	}
	f.st.OutsideReplies = append(f.st.OutsideReplies, r)
}

// OutsideReplies are the answers that have not gone back yet, oldest first.
func (f *Factory) OutsideReplies() []OutsideReply {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.st.OutsideReplies)
}

// OutsideSent forgets an answer that has been taken over for sending.
func (f *Factory) OutsideSent(ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.OutsideReplies = slices.DeleteFunc(f.st.OutsideReplies, func(r OutsideReply) bool { return r.Ref == ref })
	return f.writeState()
}

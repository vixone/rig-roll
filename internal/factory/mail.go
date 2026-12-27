package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"rigroll/internal/store"
)

// Messages to a member that is not the Lead (the Lead's are turns of its own,
// leadq.go). Each is saved in mail.json before its sender is answered, and
// one member's messages reach it in the order they were sent.

// mail is one message on its way.
type mail struct {
	ID      string `json:"id"`              // W-n, in the order sent
	From    string `json:"from,omitempty"`  // the sender's copy, "" for the owner and rig-roll
	To      string `json:"to"`              // the role
	Named   string `json:"named,omitempty"` // the copy the sender chose
	Skip    string `json:"skip,omitempty"`  // the sender's own copy, never given it
	Task    string `json:"task,omitempty"`
	Session string `json:"session,omitempty"` // the session line of a named copy's message
	Text    string `json:"text"`
	ReplyTo string `json:"replyTo,omitempty"`
	Images  bool   `json:"images,omitempty"` // pictures are in mail/<id>.json

	images  []image
	sending bool // on its way to a copy now
}

// mailbox is what mail.json holds, oldest first. Guarded by f.mu.
type mailbox struct {
	Seq  int     `json:"seq"`
	Mail []*mail `json:"mail"`
	runs bool    // the loop that gives what waits
}

func (f *Factory) mailImages(id string) string { return filepath.Join(f.dir, "mail", id+".json") }

// saveMail writes the line. Call with f.mu held.
func (f *Factory) saveMail() error {
	if f.shut {
		return errClosed // the folder is no longer ours
	}
	return store.WriteJSON(filepath.Join(f.dir, "mail.json"), &f.box)
}

// loadMail reads the line as the hub left it. A team without the file has none.
func (f *Factory) loadMail() error {
	path := filepath.Join(f.dir, "mail.json")
	if _, err := store.ReadJSON(path, &f.box); err != nil {
		return fmt.Errorf("%s is damaged: %w", path, err)
	}
	for _, e := range f.box.Mail {
		if e.Images {
			store.ReadJSON(f.mailImages(e.ID), &e.images) // without them the words still go
		}
	}
	f.countMail()
	return nil
}

// keepMail saves a new message. Its sender is answered only after that.
func (f *Factory) keepMail(e *mail, images []image) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.st.Held {
		return f.errHeld()
	}
	f.box.Seq++
	e.ID = fmt.Sprintf("W-%d", f.box.Seq)
	e.images, e.Images = images, len(images) > 0
	f.box.Mail = append(f.box.Mail, e)
	var err error
	if e.Images {
		err = store.WriteJSON(f.mailImages(e.ID), images)
	}
	if err == nil {
		err = f.saveMail()
	}
	if err != nil {
		f.removeMail(e)
		return fmt.Errorf("The message was not sent, because it could not be saved: %w", err)
	}
	return nil
}

// removeMail takes a message out of the line. Call with f.mu held.
func (f *Factory) removeMail(e *mail) {
	i := slices.Index(f.box.Mail, e)
	if i < 0 {
		return
	}
	f.box.Mail = slices.Delete(f.box.Mail, i, i+1)
	if e.Images {
		os.Remove(f.mailImages(e.ID))
	}
	f.countMail()
	f.saveMail()
}

// countMail counts the messages that wait for a free copy of each role, which
// is work waiting for it. Call with f.mu held.
func (f *Factory) countMail() {
	clear(f.msgWait)
	for _, e := range f.box.Mail {
		if !e.sending && e.Named == "" {
			f.msgWait[e.To]++
		}
	}
}

// sameMember says whether two messages are for one member, so the newer may
// not pass the older.
func sameMember(a, b *mail) bool {
	if a.Named != "" && a.Named == b.Named {
		return true
	}
	return a.To == b.To && a.Task == b.Task && (a.Named == "" || b.Named == "")
}

// older is the message e must wait behind, or nil. Call with f.mu held.
func (f *Factory) older(e *mail) *mail {
	for _, o := range f.box.Mail {
		if o == e {
			break
		}
		if sameMember(o, e) {
			return o
		}
	}
	return nil
}

// pickMail is the copy that takes a message now, or nil while none is free.
// Call with f.mu held.
func (f *Factory) pickMail(e *mail) (*Member, func()) {
	var m *Member
	if e.Named != "" {
		if x := f.copyNamed(e.Named); x != nil && x.Name == e.To {
			m = x
			if e.Session != "" && m.sessKey() != e.Session && f.busy[m.Copy] == "" && !f.copyBusy(m) {
				work := ""
				if it := f.items[e.Task]; it != nil && f.git {
					work = it.Work
				}
				f.putOnSession(m, e.Session, work)
			}
		}
	}
	if m == nil { // any copy of the role, also for a named one that has stopped
		r := f.role(e.To)
		if r == nil {
			return nil, nil
		}
		m = f.routeCopySkip(r, e.Task, e.Skip)
	}
	if m == nil {
		return nil, nil
	}
	return m, f.reserve(m)
}

// onItsWay marks a message as going to m. Call with f.mu held.
func (f *Factory) onItsWay(e *mail, m *Member) {
	e.sending = true
	if e.Task != "" {
		m.mu.Lock()
		m.current = e.Task
		m.mu.Unlock()
	}
	f.countMail()
}

// dispatch gives a saved message to m, or to the copy pickMail picks when m is
// nil; given, m's reservation, may be nil. wait names a message that now waits
// for a free copy.
func (f *Factory) dispatch(e *mail, m *Member, given func()) (wait string, err error) {
	if given == nil {
		given = func() {}
	}
	f.mu.Lock()
	o := f.older(e)
	if o == nil && m == nil {
		var picked func()
		if m, picked = f.pickMail(e); m != nil {
			given = picked
		}
	}
	if o != nil || m == nil {
		// It waits: behind an older one, or for a free copy.
		if e.Named == "" && (o == nil || !o.sending) {
			wait = e.ID
			f.wakeScale()
		}
		f.countMail()
		f.startMail()
		f.mu.Unlock()
		given()
		return wait, nil
	}
	f.onItsWay(e, m)
	f.mu.Unlock()
	return "", f.giveMail(e, m, given)
}

// giveMail gives a message that is on its way to its copy.
func (f *Factory) giveMail(e *mail, m *Member, given func()) error {
	return m.sayThen(e.Text, e.ReplyTo, e.images, func() {
		given()
		f.mailGiven(e)
	})
}

// mailGiven takes out a message that is with Pi, or will not get there. One
// the hub's stop cut off stays for the next start.
func (f *Factory) mailGiven(e *mail) {
	if f.isClosed() {
		return
	}
	f.mu.Lock()
	f.removeMail(e)
	f.mu.Unlock()
	f.changed()
}

// toCopy sends a message to the copy its sender named.
func (f *Factory) toCopy(m *Member, task, text, replyTo string, images []image) error {
	f.mu.Lock()
	e := &mail{To: m.Name, Named: m.Copy, Session: m.sessKey(), Task: task, Text: text, ReplyTo: replyTo}
	f.mu.Unlock()
	if err := f.keepMail(e, images); err != nil {
		return err
	}
	_, err := f.dispatch(e, m, nil)
	return err
}

// startMail starts the loop that gives what waits. Call with f.mu held.
func (f *Factory) startMail() {
	if f.box.runs || f.isClosed() || f.st.Held || len(f.box.Mail) == 0 {
		return
	}
	f.box.runs = true
	f.engine.Add(1)
	go f.mailLoop()
}

// deliverPoll is how often a message that waits is looked at again.
var deliverPoll = 250 * time.Millisecond

func (f *Factory) mailLoop() {
	defer f.engine.Done()
	for {
		select {
		case <-f.closed:
			return
		case <-time.After(deliverPoll):
		}
		f.mailStep()
	}
}

// mailStep gives each message that waits and now may go, oldest first.
func (f *Factory) mailStep() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.isClosed() {
		return
	}
	for _, e := range slices.Clone(f.box.Mail) {
		if e.sending || f.older(e) != nil {
			continue
		}
		if f.role(e.To) == nil {
			f.removeMail(e)
			continue
		}
		m, given := f.pickMail(e)
		if m == nil {
			continue
		}
		f.onItsWay(e, m)
		go func() {
			if err := f.giveMail(e, m, given); err != nil && !isSignIn(err) {
				f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: "A message that was waiting could not be given: " + err.Error()})
			}
		}()
	}
}

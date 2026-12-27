package factory

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"rigroll/internal/pirun"
	"rigroll/internal/store"
)

// Messages to a member that is not the Lead (the Lead's are turns of its own,
// leadq.go). Each is saved in mail.json before its sender is answered, and
// one member's messages reach it in the order they were sent. A message ends
// with a mark, and has arrived once a user line in a session file holds it:
// it stays in the file until that and its turn's end. One that arrived but
// whose turn was cut becomes one "go on".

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
	Mark    string `json:"mark"`             // m-xxxxxxxx, at the end of the text
	Phase   string `json:"state"`            // waiting, handed, arrived or held
	// Copy and SessionID are the copy and Pi session it was last handed to.
	Copy      string `json:"copy,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	Tries     int    `json:"tries,omitempty"`
	// Resend is set on one the hub's stop or a Pi's end left over: it waits
	// for a stage that is about to be asked again.
	Resend bool `json:"resend,omitempty"`
	// GoOn: rig-roll's own words to go on with a turn that was cut (cutMail).
	GoOn bool `json:"goOn,omitempty"`

	images    []image
	sending   bool        // on its way to a copy now
	taken     bool        // Pi took it
	p         *pirun.Proc // the Pi it was handed to
	notBefore time.Time   // no next try before then
	failed    error       // why it could not be given, on its last try
}

const (
	mailWaiting = "waiting" // in line
	mailHanded  = "handed"  // on its way into a Pi's session
	mailArrived = "arrived" // in the session, its turn not over
	mailHeld    = "held"    // failed mailTries times: out of the line
	mailTries   = 3
)

// mailPause is the wait before a failed message is tried again, times the
// tries it has had. One that only a sign-in mends waits mailSignInPause,
// doubled each time up to mailSignInMost.
var (
	mailPause       = 5 * time.Second
	mailSignInPause = time.Minute
	mailSignInMost  = 15 * time.Minute
)

// mailbox is what mail.json holds, oldest first. Guarded by f.mu.
type mailbox struct {
	Seq  int     `json:"seq"`
	Mail []*mail `json:"mail"`
	runs bool    // the loop that gives what waits
}

// dead says whether the Pi it was handed to has ended.
func (e *mail) dead() bool {
	if e.p == nil {
		return false
	}
	select {
	case <-e.p.Done():
		return true
	default:
		return false
	}
}

func (e *mail) free() bool { return e.Phase == mailWaiting && !e.sending }

func newMark() string { return fmt.Sprintf("m-%08x", rand.Uint32()) }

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

// settleMail looks, as the hub starts, at what the hub before left: no Pi
// runs, so what is in a session has arrived and the rest goes again.
func (f *Factory) settleMail() {
	f.judgeMail(func(e *mail) bool { return e.Phase == mailHanded || e.Phase == mailArrived },
		func(e *mail, found, done bool) []func() {
			switch {
			case !found:
				f.backInMail(e)
			case done:
				f.removeMail(e)
			default:
				f.cutMail(e)
			}
			return nil
		})
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.box.Mail {
		e.Resend = e.Phase == mailWaiting
	}
	if len(f.box.Mail) > 0 {
		f.saveMail()
	}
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
	e.Mark, e.Phase = newMark(), mailWaiting
	// A new message tries the older ones for that member again at once.
	for _, o := range f.box.Mail {
		if sameMember(o, e) {
			o.notBefore = time.Time{}
		}
	}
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
// is work waiting for it: more of it wakes the scaling, as when a pause
// after a failed try has passed. Call with f.mu held.
func (f *Factory) countMail() {
	was := maps.Clone(f.msgWait)
	clear(f.msgWait)
	for _, e := range f.box.Mail {
		if e.free() && e.Named == "" && !time.Now().Before(e.notBefore) {
			if f.msgWait[e.To]++; f.msgWait[e.To] > was[e.To] {
				f.wakeScale()
			}
		}
	}
}

// mailWaits says whether a message for the role, or for one of its copies,
// still waits. Call with f.mu held.
func (f *Factory) mailWaits(role string) bool {
	return slices.ContainsFunc(f.box.Mail, func(e *mail) bool { return e.To == role && e.free() })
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
		if sameMember(o, e) && (o.Phase == mailWaiting || o.sending || o.Phase == mailHanded && o.dead()) {
			return o
		}
	}
	return nil
}

// pickMail is the copy that takes a message now, or nil while none is free.
// Call with f.mu held.
func (f *Factory) pickMail(e *mail) (*Member, func()) {
	var m *Member
	task := e.Task
	if it := f.items[task]; (e.Resend || e.Tries > 0) && (it == nil || it.Lane == LaneDone) {
		task = "" // its task has ended: to the member's chat
	}
	if e.Named == "" && e.SessionID != "" {
		if x := f.copyNamed(e.Copy); x != nil && x.Name == e.To && x.sessKey() == e.Session {
			return x, f.reserve(x)
		}
	}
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
		m = f.routeCopySkip(r, task, e.Skip)
	}
	if m == nil {
		return nil, nil
	}
	if e.GoOn && m.sessKey() != e.Session && f.busy[m.Copy] == "" && !f.copyBusy(m) {
		f.putOnSession(m, e.Session, "")
	}
	return m, f.reserve(m)
}

// onItsWay marks a message as going to m. Call with f.mu held.
func (f *Factory) onItsWay(e *mail, m *Member) {
	e.sending, e.failed = true, nil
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
		if e.Named == "" && (o == nil || o.free()) {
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

// giveMail gives a message that is on its way to its copy. What becomes of it
// is told by the calls sayThen and sayLocked make here, by its mark.
func (f *Factory) giveMail(e *mail, m *Member, given func()) error {
	// Never twice: one that was handed out before may be in that session by
	// now. The file is read outside f.mu.
	f.mu.Lock()
	session, mark := e.SessionID, e.Mark
	f.mu.Unlock()
	found, done := f.inSession(session, mark)
	f.mu.Lock()
	gone := !slices.Contains(f.box.Mail, e) // a Stop dropped it meanwhile
	if found && !gone {
		f.alreadyThere(e, done)
	}
	f.mu.Unlock()
	if found || gone {
		given()
		return nil
	}
	return m.sayThen(e.Text+"\n\n["+e.Mark+"]", e.ReplyTo, e.images, given)
}

// alreadyThere is for a message about to be given whose session holds it.
// Call with f.mu held.
func (f *Factory) alreadyThere(e *mail, done bool) {
	switch m := f.copyNamed(e.Copy); {
	case done:
		f.removeMail(e)
		return
	case m != nil && m.sessKey() == e.Session && m.Busy():
		e.Phase, e.taken, e.p, e.sending = mailArrived, true, m.running(), false // its turn runs
	default:
		f.cutMail(e)
	}
	f.countMail()
	f.saveMail()
}

// markedMail is the message whose words these are, or nil. Call with f.mu
// held.
func (f *Factory) markedMail(text string) *mail {
	for _, e := range f.box.Mail {
		if strings.HasSuffix(text, "["+e.Mark+"]") {
			return e
		}
	}
	return nil
}

// mailHanded saves, before the words go to the Pi p, where they go.
func (f *Factory) mailHanded(m *Member, p *pirun.Proc, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.markedMail(text)
	if e == nil {
		return
	}
	m.mu.Lock()
	e.SessionID = m.piID
	m.mu.Unlock()
	e.Phase, e.Copy, e.Session, e.p, e.taken = mailHanded, m.Copy, m.sessKey(), p, false
	f.saveMail()
}

// mailDropped takes out a message a Stop dropped, or one an extension dealt
// with in place of a turn.
func (f *Factory) mailDropped(text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if e := f.markedMail(text); e != nil {
		f.removeMail(e)
	}
}

// mailSaid is told how giving a message ended, and reports whether the words
// were one: its failure is then dealt with here.
func (f *Factory) mailSaid(m *Member, text string, err error) bool {
	f.mu.Lock()
	e := f.markedMail(text)
	if e == nil || f.isClosed() || errors.Is(err, errClosed) {
		f.mu.Unlock()
		return e != nil
	}
	e.sending, e.failed = false, err
	if err != nil {
		after := f.mailFailed(e, m, err)
		f.mu.Unlock()
		runAll(after)
		return true
	}
	e.taken = true
	dead, busy := e.dead(), m.Busy()
	f.mu.Unlock()
	mine := func(o *mail) bool { return o == e }
	// Its Pi or its turn may have ended already.
	if dead {
		f.mailAfterPi(mine, true, "")
	} else if !busy {
		f.mailAfterTurn(m, mine, false, false)
	}
	return false
}

// mailFailed puts a message that could not be given back in line, or holds it
// after mailTries. A Pi that may not start is not a try. Call with f.mu held;
// the caller runs what it returns once outside.
func (f *Factory) mailFailed(e *mail, m *Member, err error) []func() {
	f.backInMail(e)
	var after []func()
	switch {
	case isSignIn(err) || f.st.Held:
		pause := mailSignInPause
		if !e.notBefore.IsZero() {
			pause = min(2*time.Until(e.notBefore)+mailSignInPause, mailSignInMost)
		}
		e.notBefore = time.Now().Add(pause)
	case e.Tries+1 >= mailTries:
		e.Tries++
		after = f.holdMail(e)
	default:
		e.Tries++
		e.notBefore = time.Now().Add(mailPause * time.Duration(e.Tries))
		if e.Tries == 1 {
			why := err.Error()
			after = []func(){func() {
				f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: "A message could not be given yet: " + why + " It is saved and tried again."})
			}}
		}
	}
	f.countMail()
	f.startMail()
	f.saveMail()
	return after
}

// backInMail puts a message that did not arrive back in line. Call with f.mu held.
func (f *Factory) backInMail(e *mail) {
	e.Phase, e.taken, e.p, e.sending = mailWaiting, false, nil, false
}

// holdMail takes a message out of the line, and tells its sender and the
// owner. Call with f.mu held; the caller runs what it returns once outside.
func (f *Factory) holdMail(e *mail) []func() {
	e.Phase = mailHeld
	said := fmt.Sprintf("A message to %s could not be given in %d tries, so it is set aside; later messages go on. It began: %q", f.memberName(e.To), mailTries, ClipRunes(e.Text, 160))
	after := []func(){func() { f.emit(Event{Kind: "error", Member: e.To, Text: said}) }}
	from := f.member(e.From)
	switch {
	case e.From == "" || from == nil:
	case from.Name == f.def.Foreman:
		after = append(after, func() { f.queueLeadNote(e.Task, "note", said, "", false, nil) })
	default:
		// From "" now: a failure of this one is told to no member.
		after = append(after, func() {
			if err := f.toCopy(from, "", said, "", nil); err != nil {
				f.emit(Event{Kind: "error", Member: from.Name, Copy: from.Copy, Text: err.Error()})
			}
		})
	}
	return after
}

func runAll(after []func()) {
	for _, a := range after {
		a()
	}
}

// endedLead says, on a Lead turn sent again, why it comes again.
const endedLead = "Your Pi ended before you had answered this, so it comes again. Answer it once.\n\n"

// keepEnded keeps a turn of the Lead whose Pi ended in the queue, to be sent
// again, at most mailTries times. One a run waits for is that run's to ask
// again, and one the owner stopped is dropped. Call with f.mu held.
func (f *Factory) keepEnded(id string, res *leadResult, stopped bool) bool {
	if res.err == nil || stopped || f.leadWait[id] != nil || !piEnded(res.err) {
		return false
	}
	for _, t := range f.st.LeadQueue {
		if t.ID != id {
			continue
		}
		if t.Ended >= mailTries {
			res.err = fmt.Errorf("its Pi ended each of the %d times it had it, so it is dropped. It began: %q", t.Ended+1, ClipRunes(t.Prompt, 160))
			return false
		}
		t.Ended++
		t.Running = false
		f.saveState()
		f.leadChanged(t.Task)
		return true
	}
	return false
}

// piEnded says whether a turn failed because the Pi ended: in it, or as it
// was given the words (pirun's own words).
func piEnded(err error) bool {
	return errors.Is(err, errEnded) || strings.HasPrefix(err.Error(), "Pi ended") || strings.HasPrefix(err.Error(), "Pi has ended")
}

// inSession reads a Pi session's file: found, a user line holds the mark;
// done, the model ended a reply after it.
func (f *Factory) inSession(id, mark string) (found, done bool) {
	if id == "" {
		return false, false
	}
	files, _ := filepath.Glob(filepath.Join(f.dir, "sessions", "*_"+id+".jsonl"))
	for _, name := range files {
		file, err := os.Open(name)
		if err != nil {
			continue
		}
		r := bufio.NewReader(file)
		for {
			b, err := r.ReadBytes('\n')
			marked := !found && bytes.Contains(b, []byte(mark))
			if marked || found && bytes.Contains(b, []byte(`"assistant"`)) {
				var l struct {
					Message struct {
						Role       string `json:"role"`
						StopReason string `json:"stopReason"`
					} `json:"message"`
				}
				if json.Unmarshal(b, &l) == nil {
					switch s := l.Message; {
					case marked && s.Role == "user":
						found = true
					case found && s.Role == "assistant" && (s.StopReason == "stop" || s.StopReason == "length" || s.StopReason == "error"):
						done = true
					}
				}
			}
			if err != nil {
				if err != io.EOF {
					f.emit(Event{Kind: "error", Text: "A session file could not be read: " + err.Error()})
				}
				break
			}
		}
		file.Close()
	}
	return found, done
}

// judgeMail looks up in their sessions the messages pick picks, and gives
// each to apply, which is called with f.mu held. The files are read outside
// it.
func (f *Factory) judgeMail(pick func(*mail) bool, apply func(e *mail, found, done bool) []func()) {
	type look struct {
		e               *mail
		session, mark   string
		state           string
		found, finished bool
	}
	f.mu.Lock()
	var looks []look
	for _, e := range f.box.Mail {
		if pick(e) {
			looks = append(looks, look{e: e, session: e.SessionID, mark: e.Mark, state: e.Phase})
		}
	}
	f.mu.Unlock()
	if len(looks) == 0 {
		return
	}
	for i, l := range looks {
		looks[i].found, looks[i].finished = f.inSession(l.session, l.mark)
	}
	var after []func()
	f.mu.Lock()
	for _, l := range looks {
		// Unless it was dropped or judged meanwhile.
		if slices.Contains(f.box.Mail, l.e) && l.e.Mark == l.mark && l.e.Phase == l.state && !f.isClosed() {
			after = append(after, apply(l.e, l.found, l.finished)...)
		}
	}
	f.countMail()
	f.startMail()
	f.saveMail()
	f.mu.Unlock()
	runAll(after)
}

// inPi says whether a message is with a Pi, as far as the hub knows.
func (e *mail) inPi() bool {
	return (e.Phase == mailHanded || e.Phase == mailArrived) && e.taken && !e.sending
}

// mailTurnEnded looks at what m was handed once its turn is over. midNote is
// a turn rig-roll stopped to go on with it itself.
func (f *Factory) mailTurnEnded(m *Member, aborted, midNote bool) {
	f.mailAfterTurn(m, func(*mail) bool { return true }, aborted, midNote)
}

func (f *Factory) mailAfterTurn(m *Member, which func(*mail) bool, aborted, midNote bool) {
	f.judgeMail(func(e *mail) bool { return e.Copy == m.Copy && e.inPi() && which(e) },
		func(e *mail, found, done bool) []func() {
			switch {
			case found && aborted && midNote:
				e.Phase = mailArrived // the turn goes on
			case found:
				f.removeMail(e)
			case !aborted: // else it is still in Pi's queue
				return f.mailFailed(e, m, errors.New("it is not in the member's session."))
			}
			return nil
		})
}

// mailPiEnded looks at what a Pi that ended had been handed. alone is a Pi
// rig-roll did not stop, driven the session a stage drove it on.
func (f *Factory) mailPiEnded(p *pirun.Proc, alone bool, driven string) {
	if f.isClosed() {
		return // the next start looks
	}
	f.mailAfterPi(func(e *mail) bool { return e.p == p && !e.sending }, alone, driven)
}

func (f *Factory) mailAfterPi(which func(*mail) bool, alone bool, driven string) {
	f.judgeMail(func(e *mail) bool { return (e.Phase == mailHanded || e.Phase == mailArrived) && which(e) },
		func(e *mail, found, done bool) []func() {
			if found {
				if done || e.Session == driven {
					f.removeMail(e)
				} else {
					f.cutMail(e)
				}
				return nil
			}
			f.backInMail(e)
			e.Resend = true
			if !alone {
				return nil
			}
			if e.Tries++; e.Tries >= mailTries {
				return f.holdMail(e)
			}
			return nil
		})
}

// cutMail is for a message that arrived but whose turn was cut: it becomes
// one "go on" in its place in the line. None where rig-roll asks that session
// again itself, or one waits for it already. Call with f.mu held.
func (f *Factory) cutMail(e *mail) {
	if e.GoOn || f.asksAgain(e) || slices.ContainsFunc(f.box.Mail, func(o *mail) bool { return o.GoOn && o.Session == e.Session }) {
		f.removeMail(e)
		return
	}
	text := "Go on where you were: your turn was cut before you had answered."
	if s := f.st.Sessions[e.Session]; s != nil && s.ID != e.SessionID {
		text += " Your session is a new one, so here is the message again:\n\n" + e.Text
	} else if e.Images {
		os.Remove(f.mailImages(e.ID)) // the session has them
		e.images, e.Images = nil, false
	}
	e.GoOn, e.Text, e.From, e.Skip = true, text, "", ""
	e.Named, e.SessionID, e.Tries, e.Mark = e.Copy, "", 0, newMark()
	f.backInMail(e)
	e.Resend = true
}

// asksAgain says whether rig-roll itself goes on with the session e was cut
// in: a stage on its task, or Resume after a pause. Call with f.mu held.
func (f *Factory) asksAgain(e *mail) bool {
	if p := f.st.Pause; p != nil && slices.Contains(p.Chats, e.Copy) {
		return true
	}
	task, ok := strings.CutPrefix(e.Session, f.conversationSession(e.To, ""))
	return ok && f.stageResumes(&mail{To: e.To, Task: task})
}

// mailStopped drops, for good, what a Stop of the copy drops: what its Pi was
// handed, and a go on. One that waits is in no Pi's queue and stays.
func (f *Factory) mailStopped(copy string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range slices.Clone(f.box.Mail) {
		if e.Copy == copy && e.Phase != mailHeld && (e.Phase != mailWaiting || e.GoOn) {
			f.removeMail(e)
		}
	}
}

// mailBriefed lets go of what waited for the stage's prompt: it is with a Pi
// of the role now.
func (f *Factory) mailBriefed(role, task string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.box.Mail {
		if e.To == role && e.Task == task {
			e.Resend = false
		}
	}
}

// stageResumes says whether a stage is about to ask the message's role again
// on the task's session. Call with f.mu held.
func (f *Factory) stageResumes(e *mail) bool {
	it := f.items[e.Task]
	if it == nil || it.Run == nil || !it.Run.Fresh && !it.Run.Asking || it.Run.Paused != "" || it.Lane == LaneStopped || it.Lane == LaneDone {
		return false
	}
	s := f.stageOf(it.Run.Stage)
	return s != nil && s.Worker == e.To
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
		if !e.free() || time.Now().Before(e.notBefore) || f.older(e) != nil || e.Resend && f.stageResumes(e) {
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
			f.changed() // it no longer offers "Send to ... now"
		}()
	}
	f.countMail() // a pause may have passed with no copy free
}

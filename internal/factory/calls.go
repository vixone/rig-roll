package factory

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// Calls back to the Lead. A turn lasts until its last command has ended, and
// everything else waits behind it, so for a long command the Lead starts it
// in the background, asks with wake_me to be called and ends its turn. The
// call is saved with the queue. A turn whose answer rig-roll reads is parked
// with it: it stays in the queue, unanswered, and is given again with the
// call. Any other turn ends as always, and the call is a turn of its own, of
// kind wake.

// leadCall is a call the Lead asked for.
type leadCall struct {
	File    string    `json:"file,omitempty"` // it comes when this file is there
	Due     time.Time `json:"due"`            // or then, whichever is first
	Minutes int       `json:"minutes"`
	Command string    `json:"command"`
	About   string    `json:"about"`
	Task    string    `json:"task,omitempty"`
	// Over is a call asked about a task already stopped or closed: that does
	// not drop it.
	Over bool `json:"over,omitempty"`
	// Came is "file" or "time" once the call is due.
	Came string `json:"came,omitempty"`
}

// onCall says whether the turn waits for its call.
func (t *leadTurn) onCall() bool { return t.Call != nil && t.Call.Came == "" }

// readsAnswer says, for every kind of turn, whether rig-roll reads its
// answer, so that the turn is parked while a call is open.
var readsAnswer = map[string]bool{
	"size": true, "split": true, "brief": true, "gate": true, "parts": true, "route": true, "report": true, "stage": true,
	"card": true, "retro": true, "backlog": true, "look": true, "long": true, "still": true, "trouble": true,
	"owner": false, "member": false, "note": false, "stuck": false, "team": false, "wake": false,
}

// waitRule is in the Lead's system text, recordedCheck in its report turn.
const (
	waitRule = "- Commands: anything you expect to take over a minute (tests, a build, a wait for something) goes to the background, so that the owner does not wait behind it. Never wait for it in your turn: no sleep, no polling, no nohup. Run it as `d=$(mktemp -d); echo $d; (COMMAND; echo $? > $d/done) > $d/log 2>&1 &`, call wake_me with the file done in the folder it printed, and end your turn.\n"

	recordedCheck = "A check that rig-roll recorded is enough: do not run the whole check again."
)

const badMinutes = "Call wake_me again with minutes from 1 to 60: the time after which you are called even if the file has not appeared."

// WakeMe is the Lead's tool wake_me: a call on the turn it is on.
func (f *Factory) WakeMe(member, file string, minutes float64, command, about string) (string, error) {
	if member != f.def.Foreman {
		return "", errors.New("Only the Lead can ask to be called back.")
	}
	if !(minutes >= 1 && minutes <= 60) {
		return "", errors.New(badMinutes)
	}
	command, about = strings.TrimSpace(command), strings.TrimSpace(about)
	if command == "" || about == "" {
		return "", errors.New("Call wake_me again with command (what runs) and about (what you need it for).")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.st.LeadQueue, func(t *leadTurn) bool { return t.Running && !t.Aside })
	if i < 0 {
		return "", errors.New("rig-roll has no turn of yours to call you back from, so wait for the command here.")
	}
	t := f.st.LeadQueue[i]
	t.Call = &leadCall{File: strings.TrimSpace(file), Due: time.Now().Add(time.Duration(minutes * float64(time.Minute))).UTC(),
		Minutes: int(minutes), Command: command, About: about, Task: t.Task, Over: t.Task != "" && f.taskOver(t.Task)}
	f.saveState()
	when := fmt.Sprintf("after %d minutes", t.Call.Minutes)
	if t.Call.File != "" {
		when = fmt.Sprintf("when %s is there, or %s", t.Call.File, when)
	}
	then := "What you write now is your answer to this turn, so say what you wait for."
	if f.reads(t) {
		then = "This turn is parked: nothing you write now is taken for its answer, and the call asks you for it again."
	}
	return "You are called back " + when + ". " + then + " End your turn now.", nil
}

// reads says whether rig-roll waits to read this turn's answer. Call with
// f.mu held.
func (f *Factory) reads(t *leadTurn) bool {
	return readsAnswer[t.Kind] && (t.Card == "" || f.cardHeld(t.Card))
}

// taskOver says whether a task is stopped, closed or gone. Call with f.mu held.
func (f *Factory) taskOver(id string) bool {
	it := f.items[id]
	return it == nil || closed(it) || it.Lane == LaneStopped
}

// wakeTurn moves the call of t to a turn of its own.
func (f *Factory) wakeTurn(t *leadTurn) {
	w := &leadTurn{ID: f.nextID("L"), Task: t.Task, Kind: "wake", ReplyTo: t.ReplyTo, At: now(), Call: t.Call}
	if w.Call.Over {
		w.Task = ""
	}
	// A call asked in a turn from the phone answers there too (outside.go).
	// The phone takes one answer per ref, so this one gets its own.
	if t.Ref != "" {
		w.Ref = t.Ref + "+"
	}
	t.Call = nil
	f.st.LeadQueue = append(f.st.LeadQueue, w)
}

// callEnded settles the open call of a turn that has just ended, and says
// whether the turn is parked. Call with f.mu held.
func (f *Factory) callEnded(id string, res leadResult) bool {
	i := slices.IndexFunc(f.st.LeadQueue, func(t *leadTurn) bool { return t.ID == id })
	if i < 0 || !f.st.LeadQueue[i].onCall() {
		return false
	}
	t := f.st.LeadQueue[i]
	// A turn a hand move took from its run is not parked: no one waits for it.
	if res.err != nil || res.aborted || driven(t.Kind) && f.leadWait[id] == nil {
		t.Call = nil
		return false
	}
	if !f.reads(t) {
		f.wakeTurn(t) // saved by the caller, with this turn gone
		return false
	}
	t.Running, t.Cut, t.Limited, t.SetAside, t.Ended = false, false, false, false, 0
	f.saveState()
	f.leadChanged(t.Task)
	return true
}

// callText starts the prompt of a turn whose call has come.
func callText(t *leadTurn) string {
	c := t.Call
	if c == nil || c.Came == "" {
		return ""
	}
	why := fmt.Sprintf("the %d minutes are over", c.Minutes)
	switch {
	case c.Came == "file":
		why = "the file " + c.File + " is there"
	case c.File != "":
		why += " and the file " + c.File + " is not there, so the command still runs or has died"
	}
	orNone := func(s string) string {
		if s == "" {
			return "none"
		}
		return s
	}
	text := fmt.Sprintf("This is the call you asked for with wake_me: %s.\nCommand: %s\nFile: %s\nTask: %s\nAbout: %s\n\n", why, c.Command, orNone(c.File), orNone(c.Task), c.About)
	if t.Kind == "wake" {
		return text + "Read what the command wrote and go on. If the owner waits for what came of it, say it."
	}
	return text + "Read what the command wrote. Then answer what follows: it still waits for your answer, and nothing you wrote before was taken for it. If the command still runs, you may ask for one more call.\n\n"
}

// callLoop marks the calls that are due.
func (f *Factory) callLoop() {
	defer f.engine.Done()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-f.closed:
			return
		case <-tick.C:
		}
		f.callStep()
	}
}

// callStep looks at every call that waits: one whose task is over is dropped,
// one whose file is there or whose time is up is due.
func (f *Factory) callStep() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.isClosed() {
		return
	}
	var tasks []string
	for _, t := range slices.Clone(f.st.LeadQueue) {
		c := t.Call
		if c == nil || t.Running {
			continue
		}
		it := f.items[t.Task]
		switch {
		case t.Task != "" && !c.Over && f.taskOver(t.Task), driven(t.Kind) && it != nil && (it.State == "done" || it.Run == nil || it.Run.Paused != ""):
			if ch := f.leadWait[t.ID]; ch != nil {
				ch <- leadResult{err: errLeadDropped}
				delete(f.leadWait, t.ID)
			}
			f.removeTurn(t.ID)
		case c.Came != "":
			continue
		default:
			if t.Card != "" && !f.cardHeld(t.Card) {
				t.Kind, t.Card, t.Prompt = "wake", "", "" // answered: only the call is left
			}
			if _, err := os.Stat(c.File); c.File != "" && err == nil {
				c.Came = "file"
			} else if !time.Now().Before(c.Due) {
				c.Came = "time"
			} else {
				continue
			}
		}
		tasks = append(tasks, t.Task)
	}
	if len(tasks) == 0 {
		return
	}
	f.saveState()
	f.leadChanged(tasks...)
	f.kickLead()
}

// leadPiEnded drops the calls of the parked steps when the Lead's Pi ended:
// each is asked again from its start.
func (f *Factory) leadPiEnded() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.st.LeadQueue {
		if t.Call != nil && !t.Running && driven(t.Kind) {
			t.Call = nil
			t.Ended++ // it says why it comes again
			f.saveState()
			f.leadChanged(t.Task)
		}
	}
	f.kickLead()
}

// waitsOnCommand is a task's line while a call about it is open, or "". parked
// says whether a step of its run waits for it. Call with f.mu held.
func (f *Factory) waitsOnCommand(task string) (line string, parked bool) {
	for _, t := range f.st.LeadQueue {
		if t.Task == task && t.onCall() && !t.Running && t.Kind != "long" {
			line = "Waiting on a command: " + strings.TrimSuffix(ClipRunes(firstLine(t.Call.About), 100), ".") + "."
			if driven(t.Kind) {
				return line, true
			}
		}
	}
	return line, false
}

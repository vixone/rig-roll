package factory

import (
	"bytes"
	"context"
	"strings"
	"time"

	"rigroll/internal/pirun"
)

// A stage is one turn, and a turn may be hundreds of model calls. The
// fresh-start limit used to be looked at between turns only (askWith, idle.go),
// so a long stage ran far past it: one build went from the limit of 175,000
// tokens to 526,000 in 69 more calls, each paying for the whole context
// again. Now the size is read from every answer of the model, and a turn
// that passes the limit is asked for its handover note right there, whoever
// works it, the Lead too: a Lead that works a stage itself (Solo) has turns
// as long as anyone's. The work then goes on in a fresh session, from that
// note, from the request sent again and from what is in the folder; what the
// turn ends with is the fresh session's. A press of Fresh start or Compact
// in a turn goes the same way (asked.go).
//
// The request is a steer: Pi gives it to the model after the tool calls
// under way, so nothing is cut off. It is only sent where the turn goes on:
// while a tool call is open, or on an answer that called tools.

// midStageMost is how many times the limit moves one turn to a fresh
// session. Past it the turn runs on: a limit below what the prompt and the
// request take must not start sessions without end.
const midStageMost = 4

// midStageMark begins the request, and tells it from any other message
// that reaches a member in a turn. It holds nothing JSON writes otherwise.
const midStageMark = "rig-roll: stop here, after this step."

// MidStagePrompt asks for the handover note in the middle of a turn.
const MidStagePrompt = midStageMark + " Stop the work here, in the middle of it: start nothing new and do not write your final answer or the stage's hand-over. " +
	"The work goes on at once in a fresh session, which will not have this conversation but will have the request again. " +
	"Commit what is worth keeping if you may commit. Then write a handover note for yourself: what the request asks, what is done and checked, " +
	"what you found that was not obvious, the files involved (name them, do not paste them), and what comes next, step by step. " +
	"Keep it under 400 words. Reply with the handover note only."

// midCompactPrompt ends a turn so that Pi can compact between two.
const midCompactPrompt = midStageMark + " Your older messages are summarised now and then the work goes on. " +
	"Start nothing new and do not write your final answer or the stage's hand-over. Reply with OK only."

// midStageGoOn and compactGoOn come before the request when it is sent again.
const (
	midStageGoOn = "Your context was full or a fresh start was asked for in the middle of this work, so you are in a fresh session now. " +
		"Do not start over: go on from your handover note, which is in your prompt, and from what is in the folder, " +
		"and end as the request asks. The request, as it was sent:\n\n"
	compactGoOn = "rig-roll stopped you for a moment to summarise your older messages, in the middle of this work. " +
		"Do not start over: go on where you stopped and end as the request asks. The request, as it was sent:\n\n"
)

// requestOf is a prompt without the words that sent it again.
func requestOf(text string) string {
	return strings.TrimPrefix(strings.TrimPrefix(text, midStageGoOn), compactGoOn)
}

// contextNow takes the context size a model call reported. going says the
// model called tools, so the turn goes on: a turn that is at the limit, or
// that was asked to start fresh or compact, is stopped there.
func (m *Member) contextNow(tokens int, going bool) {
	f := m.f
	m.onPiSession(func(s *SessionState) { s.Tokens, s.Called = tokens, time.Now() })
	w := m.wanted()
	f.mu.Lock()
	at := m.state().handoverAt()
	f.mu.Unlock()
	m.mu.Lock()
	m.ctx.Tokens = tokens
	if m.ctx.Window > 0 {
		m.ctx.Percent = 100 * float64(tokens) / float64(m.ctx.Window)
	}
	p, kind, byLimit := m.proc, "", false
	if going && m.midOn && m.midAsked == "" {
		if w != nil {
			kind = w.Kind
		} else if m.midAuto && at > 0 && tokens >= at {
			kind, byLimit = "fresh", true
			m.midByLimit = true
		}
		m.midAsked = kind
	}
	m.mu.Unlock()
	f.emitMember(m)
	if byLimit {
		f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: "Its context passed its limit in the middle of its work. Asking for a handover note; the work then goes on in a fresh session."})
	}
	steerNote(p, kind)
}

// steerAtStep stops a turn that is in a tool call for what was just asked
// for. One that is writing is stopped at its next call of a tool.
func (m *Member) steerAtStep() {
	w := m.wanted()
	if w == nil {
		return
	}
	m.mu.Lock()
	p, kind := m.proc, ""
	if m.midOn && m.midAsked == "" && len(m.calls) > 0 {
		kind = w.Kind
		m.midAsked = kind
	}
	m.mu.Unlock()
	steerNote(p, kind)
}

func steerNote(p *pirun.Proc, kind string) {
	if p == nil || kind == "" {
		return
	}
	prompt := MidStagePrompt
	if kind == "compact" {
		prompt = midCompactPrompt
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// A refusal means the turn ended first: it then ends as any other.
		p.Call(ctx, map[string]any{"type": "steer", "message": prompt})
	}()
}

// midNoteBegins reports whether a message the model was given is the
// request to stop, of this turn. From there on what the member says is the
// note, and nothing said before it counts.
func (m *Member) midNoteBegins(content []byte) bool {
	if !bytes.Contains(content, []byte(midStageMark)) {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.midAsked == "" {
		return false
	}
	m.midNote, m.side, m.sideLast, m.runText = true, false, false, ""
	m.late, m.after, m.teamLate = false, nil, false
	m.userMsgs++
	return true
}

// midReset clears the turn's state: may says it may be stopped in its
// middle, auto that the limit may stop it. Call with m.mu held.
func (m *Member) midReset(may, auto bool) {
	m.midOn, m.midAuto, m.midByLimit, m.midAsked, m.midNote = may, auto, false, "", false
}

func (m *Member) stopCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stops
}

// moveOn follows a turn that stopped as asked: note is what it said, kind
// what it was asked for. It starts the fresh session or compacts and returns
// the words the request is sent again with. stopped says the owner or the
// Lead pressed Stop since stops was read, so the work does not go on. Call
// with askMu held.
func (m *Member) moveOn(kind, note string, stops int) (goOn string, stopped bool, err error) {
	// A message that comes in meanwhile waits for the session it ends on.
	m.idleMu.Lock()
	defer m.idleMu.Unlock()
	w := m.wanted()
	switch {
	case kind == "fresh":
		goOn, err = midStageGoOn, m.startFresh(strings.TrimSpace(note))
	case w != nil && w.Kind == "fresh":
		// Asked for while it was stopping to be compacted.
		goOn, err = midStageGoOn, m.carry(*w)
	default:
		instructions := ""
		if w != nil {
			instructions = w.Instructions
		}
		goOn = compactGoOn
		if cerr := m.compactNow(instructions); cerr != nil {
			m.dropWant("compact")
			if w == nil {
				w = &Want{Kind: "compact"}
			}
			m.failed(*w, cerr)
		}
	}
	stopped = m.stopCount() != stops
	if stopped && err != nil && w != nil && w.Kind == "fresh" {
		// Stopped in the note a fresh start asked over a compaction: the
		// turn was stopped, it did not fail.
		m.noteStopped("fresh")
		err = nil
	}
	return goOn, stopped, err
}

// noteStopped follows a Stop while the turn wrote its note.
func (m *Member) noteStopped(kind string) {
	text := "Stopped while it wrote its handover note, so the session was kept."
	if kind == "compact" {
		text = "Stopped before it was compacted, so the session was kept."
	}
	m.dropWant(kind)
	m.owedNothing()
	m.f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: text})
}

// owedNothing forgets the conversation a reply was owed to: the work it
// was asked in does not go on.
func (m *Member) owedNothing() {
	m.mu.Lock()
	m.replyTo, m.replySide = "", false
	m.mu.Unlock()
}

// sayTurn follows a turn the owner's words began, which nothing else waits
// for: stopped as asked in its middle, it goes on as any other. It holds
// askMu from sayLocked.
func (m *Member) sayTurn(p *pirun.Proc, done chan struct{}, text string, images []Image, stops int) {
	f := m.f
	defer func() {
		m.mu.Lock()
		m.midReset(false, false)
		m.saying = false
		m.mu.Unlock()
		m.releaseAsk()
		if !f.isClosed() {
			m.idleFresh()
		}
	}()
	select {
	case <-done:
	case <-p.Done():
		return
	case <-f.closed:
		return
	}
	m.mu.Lock()
	said, kind, noted, aborted := m.lastText, m.midAsked, m.midNote, m.aborted
	failed := m.cut || m.lastErr != ""
	m.mu.Unlock()
	if !noted {
		return
	}
	if aborted {
		m.noteStopped(kind)
		return
	}
	if failed {
		m.owedNothing() // the chat has the model's error; the session is kept
		return
	}
	goOn, stopped, err := m.moveOn(kind, said, stops)
	if err == nil && !stopped {
		_, _, err = m.askLocked(goOn+requestOf(text), images, "", stops)
	}
	if err != nil || stopped {
		m.owedNothing()
	}
	if err != nil && !f.isClosed() && !isSignIn(err) {
		f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: "The work could not go on: " + err.Error()})
	}
}

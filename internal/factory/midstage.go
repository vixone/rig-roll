package factory

import (
	"bytes"
	"context"
	"time"
)

// A stage is one turn, and a turn may be hundreds of model calls. The
// team's limit used to be looked at between turns only (askWith, idle.go),
// so a long stage ran far past it: one build went from the limit of 175,000
// tokens to 526,000 in 69 more calls, each paying for the whole context
// again. Now the size is read from every answer of the model, and a stage
// of a member that passes the limit is asked for its handover note right
// there. The stage then goes on in a fresh session, from that note, from
// the stage's request sent again and from what is in the folder; the
// hand-over the stage ends with is the fresh session's.
//
// The request is a steer: Pi gives it to the model after the tool calls
// under way, so nothing is cut off. The Lead is left out: its turns are
// short, and its fresh starts happen between them (leadq.go).

// midStageMost is how many times one stage's turn is moved to a fresh
// session. Past it the turn runs on: a limit below what the prompt and the
// request take must not start sessions without end.
const midStageMost = 4

// midStageMark begins the request, and tells it from any other message
// that reaches a member in a turn. It holds nothing JSON writes otherwise.
const midStageMark = "rig-roll: your context passed the limit this team works with."

// MidStagePrompt asks for the handover note in the middle of a stage.
const MidStagePrompt = midStageMark + " Stop the work here, in the middle of the stage: start nothing new and do not write the stage's hand-over. " +
	"The stage goes on at once in a fresh session, which will not have this conversation but will have the stage's request again. " +
	"Commit what is worth keeping if you may commit. Then write a handover note for yourself: what the stage asks, what is done and checked, " +
	"what you found that was not obvious, the files involved (name them, do not paste them), and what comes next, step by step. " +
	"Keep it under 400 words. Reply with the handover note only."

// midStageGoOn comes before the stage's request when it is sent again.
const midStageGoOn = "Your context passed the team's limit in the middle of this stage, so you are in a fresh session now. " +
	"Do not start over: go on from your handover note, which is in your prompt, and from what is in the folder, " +
	"and end with the stage's hand-over as the request asks. The request, as it was sent:\n\n"

// contextNow takes the context size a model call reported. going says the
// model called tools, so the turn goes on. A stage's turn that is at the
// limit and going on is asked for its handover note, once.
func (m *Member) contextNow(tokens int, going bool) {
	f := m.f
	m.onPiSession(func(s *SessionState) { s.Tokens, s.Called = tokens, time.Now() })
	f.mu.Lock()
	at := f.st.Config.handoverAt()
	f.mu.Unlock()
	m.mu.Lock()
	m.ctx.Tokens = tokens
	if m.ctx.Window > 0 {
		m.ctx.Percent = 100 * float64(tokens) / float64(m.ctx.Window)
	}
	ask := going && m.midOn && !m.midAsked && at > 0 && tokens >= at
	if ask {
		m.midAsked = true
	}
	p := m.proc
	m.mu.Unlock()
	f.emitMember(m)
	if !ask || p == nil {
		return
	}
	f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: "Its context passed the team's limit in the middle of the stage. Asking for a handover note; the stage then goes on in a fresh session."})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// A refusal means the turn ended first: it then ends as any other.
		p.Call(ctx, map[string]any{"type": "steer", "message": MidStagePrompt})
	}()
}

// midNoteBegins reports whether a message the model was given is the
// request for a handover note of this turn. From there on what the member
// says is the note, and nothing said before it counts.
func (m *Member) midNoteBegins(content []byte) bool {
	if !bytes.Contains(content, []byte(midStageMark)) {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.midAsked {
		return false
	}
	m.midNote, m.side, m.sideLast, m.runText = true, false, false, ""
	m.late, m.after = false, nil
	m.userMsgs++
	return true
}

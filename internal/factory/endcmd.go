package factory

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// The Lead's message can end the command a member is in (T-301). Pi gives a
// steer only once the running tool calls have ended, and its abort ends the
// whole turn, so the extension runs each shell call with a signal of its own
// and ends the calls named by /rigroll-end (rigroll-tools.ts).

// endedMark is how a command's result says the message ended it: ENDED in
// rigroll-tools.ts.
const endedMark = "The Lead's message ended this command after"

// endWait is how long the answer to the Lead waits for the commands to end.
const endWait = 10 * time.Second

// sayEnding is say (given as in sayThen), and ends the commands the member is in, so that it reads
// the message at once. It says what happened. A tool that is not a command
// is left to finish.
func (m *Member) sayEnding(text string, given func()) (string, error) {
	m.mu.Lock()
	noting := m.idleNote || m.compacting
	var calls []openCall
	for _, c := range m.calls {
		if c.tool == "bash" || c.tool == "powershell" {
			calls = append(calls, c)
		}
	}
	m.mu.Unlock()
	// The message first: it then arrives once, whatever the commands do. Only
	// the commands running before it are ended, never one it set off.
	if err := m.sayThen(text, "", nil, given); err != nil {
		return "", err
	}
	if noting {
		return "No command was ended: it writes its handover note or compacts first, and the message follows.", nil
	}
	if len(calls) == 0 {
		return "No command was running; the message went as usual.", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), endWait)
	defer cancel()
	ids := make([]string, len(calls))
	for i, c := range calls {
		ids[i] = c.id
	}
	if p := m.running(); p != nil {
		if _, err := p.Call(ctx, map[string]any{"type": "prompt", "message": "/rigroll-end " + strings.Join(ids, " ")}); err != nil {
			cancel()
		}
	}
	said := make([]string, len(calls))
	for i, c := range calls {
		var ended, over bool
		select {
		case ended = <-c.end:
			over = true
		case <-ctx.Done():
		}
		ran := durWords(longNow().Sub(c.at).Round(time.Second))
		switch {
		case ended:
			said[i] = fmt.Sprintf("Ended `%s`, which had run %s.", c.words, ran)
		case over:
			said[i] = fmt.Sprintf("`%s` finished by itself after %s.", c.words, ran)
		default:
			said[i] = fmt.Sprintf("`%s` could not be ended: it has run %s, and the message waits for it.", c.words, ran)
		}
	}
	return strings.Join(said, " "), nil
}

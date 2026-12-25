package builder

// The New factory chat runs on the strong model of the provider a new team
// would run on (internal/factory/latest.go). --model still wins. A version the
// provider refuses is left alone for a day, and the chat asks again on the one
// before.

import (
	"fmt"
	"strings"
	"time"

	"rigroll/internal/factory"
)

// pickModel is what the chat's next Pi starts on; "" is Pi's own default.
func (b *Builder) pickModel() (string, error) {
	if m := b.opt.Hub.DefaultModel(); m != "" {
		return m, nil
	}
	model, maker := b.opt.Hub.ChatModel(b.refusedLately)
	if model == "" && maker != "" {
		return "", fmt.Errorf("%s refused every strong model Pi offers, so this chat has no model to run on. Start rig-roll with --model provider/model to name one.", maker)
	}
	return model, nil
}

// refusedLately says whether the provider refused this version lately.
//
// shortcut: forgotten at a restart, which costs one refused call; keep it in
// a file if that is ever felt.
func (b *Builder) refusedLately(m factory.ModelRef) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	at, ok := b.refused[m.String()]
	return ok && time.Since(at) < factory.RefusedWait
}

// failedLocked takes a failed model call of the chat: a refusal of the model
// rig-roll chose has the turn asked again, anything else is shown. Call with
// b.mu held.
func (b *Builder) failedLocked(c *Chat, said string) {
	text := "The model call failed: " + said
	if _, id, ok := strings.Cut(b.model, "/"); ok && factory.IsRefusal(said, id) {
		if b.opt.Hub.DefaultModel() == "" {
			if b.refused == nil {
				b.refused = map[string]time.Time{}
			}
			b.refused[b.model], b.again = time.Now(), true
			return
		}
		text += " Start rig-roll with another --model."
	}
	c.Messages = append(c.Messages, Message{Who: "error", Text: text})
}

// moveOn stops the Pi on a refused model, so the next turn starts one on
// another, and reports whether there was one to stop.
func (b *Builder) moveOn() bool {
	b.mu.Lock()
	again, p := b.again, b.proc
	b.again = false
	if again {
		b.proc = nil
	}
	b.mu.Unlock()
	if again && p != nil {
		p.Stop(5 * time.Second)
	}
	return again
}

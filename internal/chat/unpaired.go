package chat

import (
	"context"
	"errors"
	"time"
)

// What a chat is told while no phone is paired. Anyone who finds the bot can
// read it, so it names no team, project, person or computer.
const (
	notPaired = "This bot is not paired yet, so your message did not reach any team. To pair it: in rig-roll on your computer open the rig-roll menu > Phone > Show a code. Send the six digits here (or open the bot from that window and press Start), then send your message again."
	badCode   = "That code did not work. In rig-roll on your computer open the rig-roll menu > Phone and press Show a new code. If a code is still shown there, check its digits and send them again."
)

const (
	answerEvery = time.Minute // each answer, per chat
	answersKept = 100         // counted and waiting, so strangers cannot grow them
)

type unpairedAnswer struct {
	chat int64
	text string
}

// answerUnpaired puts an answer in line, unless the chat had it within
// answerEvery. It is kept in memory only. Call with b.mu held.
func (b *Bridge) answerUnpaired(chat int64, text string) {
	now := b.opt.Now()
	for a, at := range b.answered {
		if now.Sub(at) >= answerEvery {
			delete(b.answered, a)
		}
	}
	a := unpairedAnswer{chat, text}
	if _, had := b.answered[a]; had || len(b.answered) >= answersKept || len(b.answers) >= answersKept {
		return
	}
	if b.answered == nil {
		b.answered = map[unpairedAnswer]time.Time{}
	}
	b.answered[a] = now
	b.answers = append(b.answers, a)
}

// sendUnpaired sends the waiting answers while no phone is paired. Each is
// tried once, and a failure is not told to the owner: a stranger could make
// one. It says whether the bridge goes on.
func (b *Bridge) sendUnpaired() bool {
	for b.ctx.Err() == nil {
		b.mu.Lock()
		if b.st.Phone != nil || len(b.answers) == 0 {
			b.mu.Unlock()
			return true
		}
		a, token := b.answers[0], b.st.Token
		b.answers = b.answers[1:]
		b.mu.Unlock()
		ctx, cancel := context.WithTimeout(b.ctx, 15*time.Second)
		_, err := b.opt.Service.Send(ctx, token, a.chat, plain(a.text), nil)
		cancel()
		if wait, ok := errors.AsType[RetryAfter](err); ok && !b.wait(time.Duration(wait), nil) {
			return false
		}
	}
	return false
}

package chat

import (
	"fmt"
	"strings"
)

// What the owner replied to goes to the Lead with his words (docs/design.md
// 8.11): the start of that message, or for a settled card what it asked and
// what became of it.

// quoteRunes is how much of a message is quoted: enough to know it by.
const quoteRunes = 300

func quoteOf(text string) string { return cut(strings.TrimSpace(text), quoteRunes) }

// lateReply is the message for the Lead that a reply to a settled card
// becomes: end is what became of the card. Call without b.mu.
func (b *Bridge) lateReply(p press, end string) *message {
	b.mu.Lock()
	bot, _, _ := strings.Cut(b.st.Token, ":")
	var chat int64
	if b.st.Phone != nil {
		chat = b.st.Phone.Chat
	}
	b.mu.Unlock()
	end = cut(end, endRunes)
	quote := "Card " + p.ID + ", already settled."
	if q := quoteOf(b.opt.Teams.CardQuestion(p.Team, p.Item, p.ID)); q != "" {
		quote += "\n" + q
	}
	return &message{teamKey: cardKey(p.Team), Text: p.Text, Ref: fmt.Sprintf("%s:%d:%d", bot, chat, p.Msg),
		Quote: quote + "\nWhat became of it: " + end, Settled: end}
}

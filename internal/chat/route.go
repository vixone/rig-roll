package chat

// Which team a message from the phone is for (docs/design.md 8.11): the one
// it replies to, the one it starts with, the pinned one, the one the owner is
// talking with, or else the bot asks. rig-roll does it itself: no member's
// turn starts before the message has its team.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// talking is how long after the last message to or from a team the next
	// one still goes there. A guess.
	talking = 30 * time.Minute
	// maxAsked is the most messages that wait for a team at once.
	maxAsked = 20
	// keptFrom is the most sent messages whose team a reply finds.
	keptFrom  = 500
	quoted    = 100
	pinGone   = "The team you pinned was removed.\n"
	replyGone = "The team that message came from was removed.\n"
)

// teamKey is how a team is saved: its computer and the team.
type teamKey struct {
	Computer string `json:"computer,omitempty"` // "": this one
	Team     string `json:"team,omitempty"`
	Made     string `json:"made,omitempty"` // "": saved without it
}

func keyOf(t Team) teamKey { return teamKey{Team: t.ID, Made: t.Made} }

// cardKey is the team of a card, from Card.Team.
func cardKey(team string) teamKey {
	id, made, _ := strings.Cut(team, "@")
	return teamKey{Team: id, Made: made}
}

func find(teams []Team, k teamKey) (Team, bool) {
	for _, t := range teams {
		if k.Computer == "" && t.ID == k.Team && (k.Made == "" || k.Made == t.Made) {
			return t, true
		}
	}
	return Team{}, false
}

// label is the team's name, with its ID when another team has that name too.
func label(teams []Team, t Team) string {
	for _, o := range teams {
		if o.ID != t.ID && strings.EqualFold(o.Name, t.Name) {
			return t.Name + " (" + t.ID + ")"
		}
	}
	return t.Name
}

func named(teams []Team, name string) (found []Team) {
	for _, t := range teams {
		if strings.EqualFold(strings.TrimSpace(t.Name), name) {
			found = append(found, t)
		}
	}
	return found
}

// byName is the teams whose name the text starts with, before a colon or a
// comma, and the words after it. The longest name wins.
func byName(teams []Team, text string) (found []Team, rest string) {
	rest = text
	for i, r := range text {
		if r != ':' && r != ',' {
			continue
		}
		if f := named(teams, strings.TrimSpace(text[:i])); f != nil {
			found, rest = f, strings.TrimSpace(text[i+1:])
		}
	}
	return found, rest
}

// talk is the team the last message went to or came from, and when.
type talk struct {
	teamKey
	At time.Time `json:"at"`
}

func (b *Bridge) talkingWith() teamKey {
	if b.opt.Now().Sub(b.st.Talk.At) < talking {
		return b.st.Talk.teamKey
	}
	return teamKey{}
}

// route finds the team of text, a reply to the message replyTo or to none.
// With one team it is that one. rest is the words for it. Without a team, ask
// are the ones to choose from and note what to say first. Call with b.mu held.
func (b *Bridge) route(teams []Team, replyTo int64, text string) (to Team, rest string, ask []Team, note string) {
	if len(teams) == 1 {
		return teams[0], text, nil, ""
	}
	var replied teamKey
	if i := slices.IndexFunc(b.st.From, func(f sentFrom) bool { return f.Msg == replyTo }); i >= 0 {
		replied = b.st.From[i].teamKey
	}
	if t, ok := find(teams, replied); ok {
		return t, text, nil, ""
	}
	if found, after := byName(teams, text); len(found) == 1 {
		return found[0], after, nil, ""
	} else if found != nil {
		return Team{}, after, found, ""
	}
	if replied.Team != "" {
		return Team{}, text, teams, replyGone
	}
	if b.st.Pin.Team != "" {
		if t, ok := find(teams, b.st.Pin); ok {
			return t, text, nil, ""
		}
		return Team{}, text, teams, pinGone
	}
	if t, ok := find(teams, b.talkingWith()); ok {
		return t, text, nil, ""
	}
	return Team{}, text, teams, ""
}

// asked is a message that waits for the owner to tap its team.
type asked struct {
	message
	Choices []teamKey `json:"choices"`
}

// ask keeps p, the owner's message number id, and asks which of the teams it
// is for. Call with b.mu held.
func (b *Bridge) ask(teams, choices []Team, note string, id int64, p message) {
	if len(b.st.Asked) >= maxAsked {
		b.put(teamKey{}, fmt.Sprintf("Your message was not sent: %d messages already wait for a team. Tap a team under one of them first.", maxAsked))
		return
	}
	a := asked{message: p}
	buttons := make([]Button, len(choices))
	for i, t := range choices {
		a.Choices = append(a.Choices, keyOf(t))
		buttons[i] = Button{label(teams, t), fmt.Sprintf("to:%d:%d", id, i)}
	}
	b.st.Asked = append(b.st.Asked, a)
	b.st.Out = append(b.st.Out, piece{Text: note + "Which team?\n\n" + p.quoted(), Buttons: buttons})
}

func quote(text string) string { return "“" + cut(text, quoted) + "”" }

// tapped takes a waiting message to the team of the button pressed on the
// message question, and gives what the press is told. The message leaves
// those that wait in the same save that puts it on its way, so it is sent
// once. Call with b.mu held.
func (b *Bridge) tapped(data string, question int64) string {
	id, n, _ := strings.Cut(data, ":")
	bot, _, _ := strings.Cut(b.st.Token, ":")
	ref := fmt.Sprintf("%s:%d:%s", bot, b.st.Phone.Chat, id)
	i := slices.IndexFunc(b.st.Asked, func(a asked) bool { return a.Ref == ref })
	k, err := strconv.Atoi(n)
	if i < 0 || err != nil || k < 0 || k >= len(b.st.Asked[i].Choices) {
		return "That message was dealt with already."
	}
	p := b.st.Asked[i].message
	p.teamKey, p.Question = b.st.Asked[i].Choices[k], question
	b.st.Pending = &p
	// A copy: take puts the old state back if this cannot be saved.
	b.st.Asked = slices.Delete(slices.Clone(b.st.Asked), i, i+1)
	return ""
}

// picked is the teams arg names, by its number in /team or by name.
func picked(teams []Team, arg string) []Team {
	if n, err := strconv.Atoi(arg); err == nil && n >= 1 && n <= len(teams) {
		return teams[n-1 : n]
	}
	return named(teams, arg)
}

// pin answers /team: with a name or a number it pins that team. Call with
// b.mu held.
func (b *Bridge) pin(teams []Team, arg string) string {
	if arg = strings.TrimRight(arg, ":, "); arg != "" {
		if found := picked(teams, arg); len(found) == 1 {
			b.st.Pin = keyOf(found[0])
			return "Pinned " + label(teams, found[0]) + ": what you write goes to its Lead. /unpin lets it go."
		}
	}
	note := ""
	if _, ok := find(teams, b.st.Pin); !ok && b.st.Pin.Team != "" {
		b.st.Pin, note = teamKey{}, pinGone
	}
	return note + teamList(teams, b.st.Pin, b.talkingWith())
}

// teamList names the teams and marks the pinned one and the one he is talking
// with.
func teamList(teams []Team, pinned, talked teamKey) string {
	switch len(teams) {
	case 0:
		return "There is no team yet. Make one in rig-roll on your computer."
	case 1:
		return "You have one team: " + teams[0].Name + ". What you write here goes to its Lead."
	}
	s := "Your teams:\n"
	for i, t := range teams {
		s += strconv.Itoa(i+1) + ". " + label(teams, t)
		if _, ok := find(teams[i:i+1], pinned); ok {
			s += " (pinned)"
		}
		if _, ok := find(teams[i:i+1], talked); ok {
			s += " (you are talking with this one)"
		}
		s += "\n"
	}
	return s + "Send /team with a number or a name to pin a team, for example /team 2."
}

// --- what waits to go ---

// piece is one message that waits to go to the phone. Its team, if it has
// one, is what a reply to it finds.
type piece struct {
	teamKey
	Text    string   `json:"text"`
	Marks   []Mark   `json:"marks,omitempty"` // Text's formatting
	Buttons []Button `json:"buttons,omitempty"`
	Edit    int64    `json:"edit,omitempty"` // rewrites this message instead
	// File is sent instead, with Text under it (files.go).
	File *outFile `json:"file,omitempty"`
}

// sentFrom is the team of a message on the phone.
type sentFrom struct {
	teamKey
	Msg int64 `json:"msg"`
}

func (p piece) formatted() Text { return Text{p.Text, p.Marks} }

// put lines up words for the phone as they are, and putText with their
// formatting, in as many messages as they take. Call with b.mu held.
func (b *Bridge) put(k teamKey, text string) { b.putText(k, plain(text)) }

func (b *Bridge) putText(k teamKey, text Text) {
	for _, s := range pieces(text, b.opt.Service.Longest()) {
		b.st.Out = append(b.st.Out, piece{teamKey: k, Text: s.Text, Marks: s.Marks})
	}
}

// wasFrom notes the team of a sent message. Call with b.mu held.
func (b *Bridge) wasFrom(k teamKey, msg int64) {
	if k.Team == "" {
		return
	}
	b.st.From = append(b.st.From, sentFrom{k, msg})
	if n := len(b.st.From) - keptFrom; n > 0 {
		b.st.From = b.st.From[n:]
	}
}

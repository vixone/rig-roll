package chat

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// Cards on the phone (docs/design.md 8.11). Every card that waits on the
// owner is sent once, with buttons under its last piece. chat.json keeps
// what was sent, so that a restart sends none twice, and so that the
// message can be rewritten when the card is settled.

// Card is an open card that waits on the owner.
type Card struct {
	// Team names the team for Teams: its ID, then "@" and Team.Made. It is
	// kept as given.
	Team, ID, Item string
	TeamName, Task string // Task is the task's number and title, or ""
	Kind, Question string
	// Why it is asked, and what Yes and No each bring about, a sentence or
	// two each. One left empty is left out.
	Why, Yes, No string
	Facts        []string
	Words        bool // it takes the owner's own words, besides Yes and No
}

// Button is a button under a message; Data comes back when it is pressed.
type Button struct{ Text, Data string }

// ErrCheckFailed asks for a second Yes: a merge whose check failed.
var ErrCheckFailed = errors.New("the check failed")

const (
	// cardRoom is kept free in each piece for the line added later.
	cardRoom = 400
	// endMost is the most of what became of a card: units on the card,
	// runes in a quote (quote.go).
	endMost   = 150
	ackRunes  = 190
	keptCards = 200 // settled ones, for late presses and replies
)

// sentCard is a card on the phone, or on its way there.
type sentCard struct {
	Team string `json:"team"`
	Item string `json:"item"`
	ID   string `json:"id"`
	// Out are the pieces still to send, Msgs the numbers of those sent and
	// Last the words of the latest, which holds the buttons.
	Out  []string `json:"out,omitempty"`
	Msgs []int64  `json:"msgs,omitempty"`
	Last string   `json:"last,omitempty"`
	// Marks format the card's one piece and Short is what stays of it once
	// settled. A card saved before them has neither, and may have several
	// pieces.
	Marks   []Mark `json:"marks,omitempty"`
	Short   *Text  `json:"short,omitempty"`
	Confirm bool   `json:"confirm,omitempty"` // asking "Merge anyway?"
	End     string `json:"end,omitempty"`     // what became of it
	Edit    bool   `json:"edit,omitempty"`    // Last must be rewritten
}

// press is an answer read from the phone and not yet given to its card.
type press struct {
	Team   string `json:"team,omitempty"`
	Item   string `json:"item,omitempty"`
	ID     string `json:"id,omitempty"` // "": the message is not a card's
	Answer string `json:"answer"`       // yes | no | other | merge | cancel
	Text   string `json:"text,omitempty"`
	Ack    string `json:"ack,omitempty"` // empty for a reply
	Msg    int64  `json:"msg,omitempty"` // the number of a reply
}

// SetCards turns cards on the phone on or off.
func (b *Bridge) SetCards(on bool) error {
	return b.change(func(st *state) { st.NoCards = !on }, func() { kick(b.wakeTx) })
}

// card is the record of a card. Call with b.mu held.
func (b *Bridge) card(team, id string) *sentCard {
	for i := range b.st.Cards {
		if c := &b.st.Cards[i]; c.Team == team && c.ID == id {
			return c
		}
	}
	return nil
}

// cardOf is the card one of whose messages has this number. Call with b.mu
// held.
func (b *Bridge) cardOf(msg int64) *sentCard {
	for i := range b.st.Cards {
		if c := &b.st.Cards[i]; slices.Contains(c.Msgs, msg) {
			return c
		}
	}
	return nil
}

// pressed saves a button press of the paired phone. Call with b.mu held.
func (b *Bridge) pressed(m Message) {
	if data, ok := strings.CutPrefix(m.Press, "to:"); ok {
		// A "Which team?" button (route.go).
		b.st.Press = &press{Answer: "to", Text: b.tapped(data, m.ID), Ack: m.PressID}
		return
	}
	if id, ok := strings.CutPrefix(m.Press, resumeData); ok {
		b.st.Press = &press{Team: id, Answer: "resume", Ack: m.PressID}
		return
	}
	p := &press{Answer: m.Press, Ack: m.PressID}
	if c := b.cardOf(m.ID); c != nil {
		p.Team, p.Item, p.ID = c.Team, c.Item, c.ID
	}
	b.st.Press = p
}

// replied saves a reply to a card's message as the owner's own words. It
// says false for anything else. Call with b.mu held.
func (b *Bridge) replied(m Message, text string) bool {
	c := b.cardOf(m.ReplyTo)
	if c == nil {
		return false
	}
	b.st.Press = &press{Team: c.Team, Item: c.Item, ID: c.ID, Answer: "other", Text: text, Msg: m.ID}
	b.st.Talk = talk{cardKey(c.Team), b.opt.Now()}
	return true
}

// answerPress gives the saved answer to its card. One that comes too late
// changes nothing: a press is told what became of the card, and the words of
// a reply go to the Lead (quote.go).
func (b *Bridge) answerPress() {
	b.mu.Lock()
	p, token := b.st.Press, b.st.Token
	var rec sentCard
	if p != nil {
		if c := b.card(p.Team, p.ID); c != nil {
			rec = *c
		}
	}
	b.mu.Unlock()
	if p == nil || b.ctx.Err() != nil {
		return
	}
	if p.Answer == "resume" {
		b.answerResume(p, token)
		return
	}
	end, open := rec.End, false
	switch {
	case p.Answer == "to":
		end = p.Text
	case p.ID == "":
		end = "This card is no longer kept here. See rig-roll on your computer."
	case end == "":
		end, open = b.opt.Teams.CardEnd(p.Team, p.Item, p.ID)
	}
	say, asks := "", false
	if open && p.Answer != "cancel" {
		answer, confirm := p.Answer, false
		if answer == "merge" {
			// Only after the second question, else it is asked.
			answer, confirm = "yes", rec.Confirm
		}
		switch err := b.opt.Teams.AnswerCard(p.Team, p.ID, answer, p.Text, confirm); {
		case errors.Is(err, ErrCheckFailed):
			asks = true
		case err != nil:
			say = err.Error()
			if p.Ack == "" { // settled while the reply was on its way?
				if e, still := b.opt.Teams.CardEnd(p.Team, p.Item, p.ID); !still {
					end, open, say = e, false, ""
				}
			}
		}
	}
	toast := ""
	var late *message // a reply's words, on their way to the Lead
	switch {
	case open:
	case p.Ack == "":
		late = b.lateReply(*p, end)
	default:
		toast = end
	}
	teams := b.opt.Teams.ChatTeams()
	if t, ok := find(teams, cardKey(p.Team)); ok && say != "" && len(teams) > 1 {
		say = label(teams, t) + ":\n" + say
	}
	b.mu.Lock()
	if b.st.Press != p {
		b.mu.Unlock()
		return // unpaired meanwhile
	}
	b.st.Press = nil
	if late != nil {
		b.st.Pending = late // in the save that drops the press
	}
	if c := b.card(p.Team, p.ID); c != nil && open && c.Confirm != asks {
		c.Confirm, c.Edit = asks, true
	}
	if say != "" {
		b.put(cardKey(p.Team), say)
	}
	if err := b.save(); err != nil {
		b.opt.Log("chat.json could not be saved: " + err.Error())
	}
	b.mu.Unlock()
	kick(b.wakeTx)
	if p.Ack != "" {
		// Best effort: without it the phone only goes on waiting a while.
		if err := b.opt.Service.Ack(b.ctx, token, p.Ack, cut(toast, ackRunes)); err != nil {
			b.opt.Log("a press could not be answered: " + err.Error())
		}
	}
}

// syncCards notes which cards were settled and lines up the new ones. Only
// deliverOut calls it, so no card is dropped while it is being sent.
func (b *Bridge) syncCards() {
	b.mu.Lock()
	paired, gen, on := b.st.Phone != nil, b.gen, !b.st.NoCards
	waiting := slices.Clone(b.st.Cards)
	b.mu.Unlock()
	if !paired {
		return
	}
	// The teams are asked without b.mu: the page reads the status with it.
	type key struct{ team, id string }
	ends := map[key]string{}
	for _, c := range waiting {
		if c.End == "" {
			if end, open := b.opt.Teams.CardEnd(c.Team, c.Item, c.ID); !open {
				ends[key{c.Team, c.ID}] = end
			}
		}
	}
	var open []Card
	if on {
		open = b.opt.Teams.OpenCards()
	}
	b.collectFiles() // as for answers (collect)
	b.mu.Lock()
	defer b.mu.Unlock()
	if gen != b.gen {
		return
	}
	was := b.st.Cards
	var kept []sentCard
	changed, settled := false, 0
	for _, c := range was {
		end, over := ends[key{c.Team, c.ID}]
		switch {
		case len(c.Msgs) == 0 && c.End == "" && (over || b.st.NoCards):
			changed = true // never sent: it is forgotten
			continue
		case over:
			c.End, c.Out, c.Confirm, c.Edit, changed = clip(plain(end), endMost).Text, nil, false, true, true
		}
		if c.End != "" && !c.Edit {
			settled++
		}
		kept = append(kept, c)
	}
	// Forget the oldest settled ones.
	kept = slices.DeleteFunc(kept, func(c sentCard) bool {
		if settled <= keptCards || c.End == "" || c.Edit {
			return false
		}
		settled--
		changed = true
		return true
	})
	if !b.st.NoCards {
		for _, c := range open {
			if !slices.ContainsFunc(kept, func(s sentCard) bool { return s.Team == c.Team && s.ID == c.ID }) {
				full, short := cardText(c, b.opt.Service.Longest()-cardRoom)
				kept = append(kept, sentCard{Team: c.Team, Item: c.Item, ID: c.ID, Out: []string{full.Text}, Marks: full.Marks, Short: &short})
				changed = true
			}
		}
	}
	if !changed {
		return
	}
	// Saved before anything of it is sent.
	b.st.Cards = kept
	if err := b.save(); err != nil {
		b.st.Cards = was
		b.opt.Log("chat.json could not be saved: " + err.Error())
	}
}

// What shows of a card without a tap, in UTF-16 units, and the lines a card
// may carry besides its own words.
const (
	visibleMost = 950 // four full parts, at their limits (factory/cardwords.go)
	headMost    = 80  // the team and the kind
	taskMost    = 100
	ownWords    = "Or reply to this message with your own words."
	onComputer  = "The rest is on the card in rig-roll on your computer."
	mergeAsk    = "\n\nThe check failed. Merge anyway?"
)

// cardText is a card's one message, of at most most units, and the short one
// that stays of it once it is settled.
func cardText(c Card, most int) (full, short Text) {
	// line is a field as it shows: on one line.
	line := func(s string) Text {
		t := formatted(s)
		t.Text = strings.ReplaceAll(t.Text, "\n", " ")
		for i := range t.Marks {
			if t.Marks[i].Kind == Block { // a block would break the line
				t.Marks[i].Kind = Code
			}
		}
		return t
	}
	head := c.TeamName
	if c.Kind != "" {
		head += " · " + c.Kind
	}
	top := marked(clip(plain(strings.ReplaceAll(head, "\n", " ")), headMost).Text, Bold)
	if c.Task != "" {
		top = join(top, plain("\n"), clip(line(c.Task), taskMost))
	}
	bold := func(t Text) Text {
		return Text{t.Text, append([]Mark{{0, len(t.Text), Bold}}, t.Marks...)}
	}
	// The question, then each of why, Yes and No that is set.
	labels, words := []string{""}, []string{c.Question}
	for _, f := range [][2]string{{"Why: ", c.Why}, {"Yes: ", c.Yes}, {"No: ", c.No}} {
		if strings.TrimSpace(f[1]) != "" {
			labels, words = append(labels, f[0]), append(words, f[1])
		}
	}
	visible := func(fields []Text) Text {
		t := join(top, plain("\n\n"), bold(fields[0]))
		for i := 1; i < len(fields); i++ {
			gap := "\n"
			if i == 1 {
				gap = "\n\n"
			}
			t = join(t, plain(gap+labels[i]), fields[i])
		}
		if c.Words {
			t = join(t, plain("\n\n"+ownWords))
		}
		return t
	}
	fields, want := make([]Text, len(words)), make([]int, len(words))
	// The 2 are the break before the details.
	room := visibleMost - units(mergeAsk) - units(visible(fields).Text) - 2
	for i, s := range words {
		fields[i] = line(s)
		want[i] = units(fields[i].Text)
	}
	// The details: what was cut, in full, then the facts.
	var details []Text
	for i, n := range shares(want, room) {
		if n < want[i] {
			details = append(details, join(plain(labels[i]), formatted(words[i])))
			fields[i] = clip(fields[i], n)
		}
	}
	for _, f := range c.Facts {
		details = append(details, join(plain("- "), formatted(f)))
	}
	full = visible(fields)
	short = join(top, plain("\n\n"), bold(clip(line(c.Question), visibleMost-endMost-units(top.Text)-4)))
	if len(details) == 0 {
		return full, short
	}
	var d Text
	for i, x := range details {
		if i > 0 {
			d = join(d, plain("\n"))
		}
		d = join(d, x)
	}
	if room := most - units(full.Text) - 2; units(d.Text) > room {
		p := pieces(d, room-units("\n"+onComputer))[0]
		d = join(p.slice(0, len(strings.TrimRight(p.Text, " \n"))), plain("\n"+onComputer))
	}
	d.Marks = append(d.Marks, Mark{0, len(d.Text), Details})
	return join(full, plain("\n\n"), d), short
}

// shares gives each of the lengths its part of room: the short ones leave
// what they do not use to the longer ones.
func shares(want []int, room int) []int {
	order := make([]int, len(want))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return want[a] - want[b] })
	got := make([]int, len(want))
	for n, i := range order {
		got[i] = min(want[i], room/(len(want)-n))
		room -= got[i]
	}
	return got
}

// look is how a card's last message should read now.
func (c sentCard) look() (Text, []Button) {
	last := Text{c.Last, c.Marks}
	switch {
	case c.End != "":
		if c.Short != nil {
			last = *c.Short
		}
		return join(last, plain("\n\n"+c.End)), nil
	case len(c.Out) > 0:
		return last, nil
	case c.Confirm:
		return join(last, plain(mergeAsk)), []Button{{"Merge anyway", "merge"}, {"Cancel", "cancel"}}
	}
	return last, []Button{{"Yes", "yes"}, {"No", "no"}}
}

// nextCard is the next piece of a card to send, or else the next message to
// rewrite. See next.
func (b *Bridge) nextCard(token string, chat int64) (func(context.Context) (int64, error), func(int64, error)) {
	for _, c := range b.st.Cards {
		if len(c.Out) == 0 || b.st.NoCards && len(c.Msgs) == 0 {
			continue
		}
		piece, team, id := Text{c.Out[0], c.Marks}, c.Team, c.ID
		var buttons []Button
		if len(c.Out) == 1 {
			_, buttons = sentCard{}.look()
		}
		return func(ctx context.Context) (int64, error) {
				return b.opt.Service.Send(ctx, token, chat, piece, buttons)
			}, func(msg int64, err error) {
				c := b.card(team, id)
				c.Out = c.Out[1:]
				if err == nil {
					c.Msgs, c.Last = append(c.Msgs, msg), piece.Text
				}
			}
	}
	for _, c := range b.st.Cards {
		if !c.Edit || len(c.Msgs) == 0 {
			continue
		}
		msg, team, id := c.Msgs[len(c.Msgs)-1], c.Team, c.ID
		text, buttons := c.look()
		return func(ctx context.Context) (int64, error) {
				// Rejected: it reads so already, or cannot be
				// changed any more. Neither is a problem.
				err := b.opt.Service.Edit(ctx, token, chat, msg, text, buttons)
				if errors.Is(err, ErrRejected) {
					err = nil
				}
				return msg, err
			}, func(int64, error) {
				// Changed meanwhile: rewritten once more.
				if c := b.card(team, id); c != nil {
					now, _ := c.look()
					c.Edit = now.Text != text.Text
				}
			}
	}
	return nil, nil
}

// cut shortens s to n runes.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

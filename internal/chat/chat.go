// Package chat lets the owner talk to a team's Lead from his phone, and
// answer there the cards that wait on him (cards.go). There is
// one bot and one paired phone for the whole rig-roll. Service is the chat
// service (Telegram: internal/chat/telegram), Teams is the hub; neither
// knows the other.
//
// What the bridge keeps is in one file in rig-roll's home folder, chat.json,
// which only the owner can read, since it holds the bot's token. A message
// from the phone is saved there, with how far the service was read, before it
// is handed to the team, and the team takes a ref only once: so a restart at
// any point loses nothing and gives the Lead nothing twice. What goes to the
// phone waits there too, piece by piece.
package chat

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"rigroll/internal/store"
)

// Service is one chat service. Its errors never hold the token.
type Service interface {
	Name() string // "Telegram"
	// Check asks whether the token works and gives the bot's name.
	Check(ctx context.Context, token string) (string, error)
	// Receive waits for messages after the one numbered after (0: whatever
	// the service still holds) and returns them in order. It confirms to
	// the service all up to after.
	Receive(ctx context.Context, token string, after int64) ([]Message, error)
	// Send sends one message of at most Longest, formatted as its marks say
	// (text.go), with buttons under it if any, and gives its number in the
	// chat. Its words are never read as markup.
	Send(ctx context.Context, token string, chat int64, text Text, buttons []Button) (int64, error)
	// Edit rewrites a sent message; without buttons it loses those it had.
	Edit(ctx context.Context, token string, chat, id int64, text Text, buttons []Button) error
	// Ack ends a press, with a short note shown on the phone if any.
	Ack(ctx context.Context, token, press, text string) error
	// Longest is the most one message holds, in UTF-16 units.
	Longest() int
	// SendFile sends a file, and Largest is the most a file and a photo may
	// hold, in bytes (files.go).
	SendFile(ctx context.Context, token string, chat int64, u Upload) (int64, error)
	Largest() (file, photo int)
	// SetCommands sets the commands the bot's menu lists (tasks.go).
	SetCommands(ctx context.Context, token string, commands []Command) error
	// Download gives the file of an Attached, of at most limit bytes; more
	// is ErrTooBig (pictures.go).
	Download(ctx context.Context, token, file string, limit int) ([]byte, error)
}

// Message is one message the service received.
type Message struct {
	Seq        int64 // its place in the service's line
	ID         int64 // its number in its chat
	Chat, From int64
	Name       string // who wrote it, for the page
	Private    bool   // a chat of one person with the bot
	Text       string // the words: of the message, or under what it holds
	// Attached is what it holds besides words, and Group names the album it
	// is part of (pictures.go).
	Attached []Attached
	Group    string
	ReplyTo  int64 // the number of the message it answers, 0: none
	// Quote is the words of that message, or under what it holds; "" when
	// the sender wrote it himself.
	Quote string
	// Press is the data of a pressed button, of the message ID; PressID is
	// what Ack takes.
	Press, PressID string
}

// What a Service says went wrong, besides errors to try again after.
var (
	ErrRefused  = errors.New("the token was refused")
	ErrTaken    = errors.New("another program reads this bot")
	ErrRejected = errors.New("the message was not accepted")
	ErrTooBig   = fmt.Errorf("%w: it is too large", ErrRejected)
	// ErrUnreachable: nothing came back, so a download waits.
	ErrUnreachable = errors.New("Telegram cannot be reached")
)

var errSave = errors.New("chat.json could not be saved")

// RetryAfter says to wait before the next try.
type RetryAfter time.Duration

func (r RetryAfter) Error() string { return "asked to wait " + time.Duration(r).String() }

// Team is a team the phone can talk to. Made is when it was made: it tells a
// team from one removed before it under the same ID.
type Team struct{ ID, Name, Made string }

// Reply is a Lead's answer to a message from the phone.
type Reply struct {
	Ref, Text       string
	Stopped, Failed bool
}

// Teams is what the bridge needs of the hub.
type Teams interface {
	ChatTeams() []Team
	// SayOutside gives the team's Lead the owner's words once per ref, with
	// the message they answer, quoted, or "", and any pictures, with words
	// or without (pictures.go). waits says the Lead has something of the
	// owner's to finish first; blind that the Lead's model takes no images.
	SayOutside(team, text, quote, ref string, pictures [][]byte) (waits, blind bool, err error)
	// OutsideReplies are the answers not yet taken over with OutsideSent.
	OutsideReplies(team string) []Reply
	OutsideSent(team, ref string) error
	// Files are those the team's Lead showed, not yet taken over with
	// FileSent; ReadFile reads one, at most limit+1 bytes (files.go).
	Files(team string) []File
	FileSent(team, ref string) error
	ReadFile(team, path string, limit int) ([]byte, error)
	// OpenCards are the cards that wait on the owner, in every team.
	OpenCards() []Card
	// CardEnd says whether a card is still open, and if not what became of
	// it.
	CardEnd(team, item, card string) (end string, open bool)
	// CardQuestion is what a card asks, "" when it is no longer kept.
	CardQuestion(team, item, card string) string
	// AnswerCard answers a card as the page does; confirm is the second Yes
	// that ErrCheckFailed asks for.
	AnswerCard(team, card, answer, text string, confirm bool) error
	// Subscribe is signalled when anything on the hub changes, Changed
	// tells the page that something did.
	Subscribe() (chan struct{}, func())
	Changed()
	// ResumeTeam ends a team's pause and says what goes on (pause.go).
	ResumeTeam(team string) (string, error)
	// AddTask puts a task with these words and any pictures in line, once
	// per ref, and gives its number (tasks.go). blind as for SayOutside.
	AddTask(team, text, ref string, pictures [][]byte) (id string, blind bool, err error)
	// Standing is how a team stands; false when it cannot be opened.
	Standing(team string) (Standing, bool)
	// Stats are a team's figures of a period, "7d" or "today"; false when it
	// cannot be opened (stats.go).
	Stats(team, period string) (Stats, bool)
	// News are the ends of tasks, and the waits of scheduled ones, not yet
	// taken over with NewsSent, in every team.
	News() []News
	NewsSent(team, item, card string)
}

// Options make a Bridge.
type Options struct {
	Home    string
	Service Service
	Teams   Teams
	Now     func() time.Time // nil: time.Now
	Retry   time.Duration    // the first wait after a failure; 0: a second
	Log     func(string)     // nil: standard output
	Upload  time.Duration    // the most one upload takes; 0: by its size
	Album   time.Duration    // how long the rest of an album is waited for; 0: 3 s
	// CanAwake: rig-roll can hold off sleep on this computer (awake.go).
	CanAwake bool
}

const (
	codeFor   = 10 * time.Minute
	codeTries = 5
	// idleAfter: after a week without updates Telegram numbers them anew
	// from anywhere, so after six idle days no place is asked for.
	idleAfter = 6 * 24 * time.Hour
	keptRefs  = 200
)

type phone struct {
	Chat int64  `json:"chat"`
	User int64  `json:"user"`
	Name string `json:"name,omitempty"`
}

type pairing struct {
	Code  string    `json:"code"`
	Until time.Time `json:"until"`
	Wrong int       `json:"wrong,omitempty"`
}

type message struct {
	teamKey
	Text string `json:"text"`
	Ref  string `json:"ref"`
	// Quote is the message the words answer (quote.go). Settled: that one is
	// a card, and this is what became of it.
	Quote   string `json:"quote,omitempty"`
	Settled string `json:"settled,omitempty"`
	Kind    string `json:"kind,omitempty"` // "": words for the Lead; task, status, stats
	// Question is the "Which team?" message the team was tapped on.
	Question int64 `json:"question,omitempty"`
	// Attached are the pictures it goes with, downloaded once the team is
	// known; Group their album (pictures.go).
	Attached []Attached `json:"attached,omitempty"`
	Group    string     `json:"group,omitempty"`
}

// state is chat.json.
type state struct {
	Awake bool `json:"awake,omitempty"` // stay awake for the phone

	Token string   `json:"token,omitempty"`
	Bot   string   `json:"bot,omitempty"`
	Phone *phone   `json:"phone,omitempty"`
	Code  *pairing `json:"code,omitempty"`
	// Pin is the team pinned with /team, Talk the one talked with last.
	Pin  teamKey `json:"pin,omitzero"`
	Talk talk    `json:"talk,omitzero"`
	// Asked are the messages that wait for their team, From whose the sent
	// messages were (route.go).
	Asked []asked    `json:"asked,omitempty"`
	From  []sentFrom `json:"from,omitempty"`
	// Seq is the last message read, at SeqAt.
	Seq   int64     `json:"seq,omitempty"`
	SeqAt time.Time `json:"seqAt,omitzero"`
	// Album is one whose parts are still coming in (pictures.go).
	Album *Message `json:"album,omitempty"`
	// Pending is a message read and not yet with its team.
	Pending *message `json:"pending,omitempty"`
	// Out are the pieces waiting to go to the phone; Took the refs whose
	// answers were moved into them.
	Out  []piece  `json:"out,omitempty"`
	Took []string `json:"took,omitempty"`
	// Cards are the cards sent to the phone or waiting to be (cards.go),
	// Press an answer read and not yet given.
	Cards   []sentCard `json:"cards,omitempty"`
	Press   *press     `json:"press,omitempty"`
	NoCards bool       `json:"noCards,omitempty"` // the switch is off
	// Reports says whose ends are sent: "" those of tasks from the phone,
	// all or none (tasks.go).
	Reports string `json:"reports,omitempty"`
}

// Status is what the page shows. It never holds the token.
type Status struct {
	// Awake is the switch (awake.go), offered only where CanAwake.
	Awake    bool `json:"awake"`
	CanAwake bool `json:"canAwake"`

	Set    bool   `json:"set"` // a token is saved
	Bot    string `json:"bot,omitempty"`
	Paired bool   `json:"paired"`
	Phone  string `json:"phone,omitempty"`
	Code   string `json:"code,omitempty"`
	Until  string `json:"until,omitempty"`
	// Spent says why the last code no longer works: old or wrong.
	Spent   string `json:"spent,omitempty"`
	Team    string `json:"team,omitempty"`
	Teams   int    `json:"teams"`
	Cards   bool   `json:"cards"`   // cards are sent to the phone
	Reports string `json:"reports"` // phone, all or none
	Problem string `json:"problem,omitempty"`
}

// Bridge carries messages between the phone and the teams.
type Bridge struct {
	opt  Options
	file string

	// tx is held from a send until its message number is saved, so that a
	// press or reply that comes at once finds its card. It is taken before
	// mu.
	tx sync.Mutex
	mu sync.Mutex
	st state
	// gen grows when the token or the phone goes: what was under way for
	// the old one is dropped.
	gen int
	// recv and send are what is wrong with each direction now.
	recv, send string
	takenAt    time.Time
	stopRecv   context.CancelFunc
	// stopUpload cuts the upload under way (files.go).
	stopUpload context.CancelFunc
	// stopFetch cuts the download under way, and albumAt is when the last
	// part of an album came (pictures.go).
	stopFetch context.CancelFunc
	albumAt   time.Time
	// The answers to unpaired chats and when each was last given
	// (unpaired.go).
	answers  []unpairedAnswer
	answered map[unpairedAnswer]time.Time

	ctx              context.Context
	stop             context.CancelFunc
	wakeRecv, wakeTx chan struct{}
	wg               sync.WaitGroup
}

// New reads chat.json. Nothing happens until Start.
func New(opt Options) (*Bridge, error) {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Retry == 0 {
		opt.Retry = time.Second
	}
	if opt.Album == 0 {
		opt.Album = 3 * time.Second
	}
	if opt.Log == nil {
		opt.Log = func(s string) { fmt.Println(time.Now().Format(time.RFC3339), "phone:", s) }
	}
	b := &Bridge{opt: opt, file: filepath.Join(opt.Home, "chat.json"), wakeRecv: make(chan struct{}, 1), wakeTx: make(chan struct{}, 1)}
	if _, err := store.ReadJSON(b.file, &b.st); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", b.file, err)
	}
	b.ctx, b.stop = context.WithCancel(context.Background())
	return b, nil
}

// Start reads and sends from now on.
func (b *Bridge) Start() {
	b.albumAt = time.Now() // the rest of a saved album is waited for again
	b.wg.Add(2)
	go b.receive()
	go b.deliverOut()
}

// Close stops both directions and waits for them.
func (b *Bridge) Close() {
	b.stop()
	b.wg.Wait()
}

func kick(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// save writes chat.json: store writes it readable by the owner only. Call
// with b.mu held.
func (b *Bridge) save() error { return store.WriteJSON(b.file, b.st) }

// change is one change the page makes to chat.json: saved, or else the old
// values are back. done, when given, runs after a good save, with b.mu held.
func (b *Bridge) change(edit func(*state), done func()) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	was := b.st
	edit(&b.st)
	if err := b.save(); err != nil {
		b.st = was
		return err
	}
	if done != nil {
		done()
	}
	b.opt.Teams.Changed()
	return nil
}

// once runs add for key one time only, and saves what it lined up together
// with the key. An error means neither is kept.
func (b *Bridge) once(key string, add func()) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.Contains(b.st.Took, key) {
		return nil
	}
	was := b.st
	add()
	b.st.Took = append(b.st.Took, key)
	if i := len(b.st.Took) - keptRefs; i > 0 {
		b.st.Took = b.st.Took[i:]
	}
	err := b.save()
	if err != nil {
		b.st = was
		b.opt.Log("chat.json could not be saved: " + err.Error())
	}
	return err
}

// --- what the page does ---

var tokenShape = regexp.MustCompile(`^[0-9]{3,20}:[A-Za-z0-9_-]{20,100}$`)

// SetToken checks a bot's token with the service and keeps it. A new token
// unpairs the phone.
func (b *Bridge) SetToken(ctx context.Context, token string) error {
	token = strings.TrimSpace(token)
	name := b.opt.Service.Name()
	if !tokenShape.MatchString(token) {
		return errors.New("That is not a bot token. Copy the whole line BotFather gives you: digits, a colon, then letters.")
	}
	bot, err := b.opt.Service.Check(ctx, token)
	if err != nil {
		if errors.Is(err, ErrRefused) {
			return errors.New(name + " refuses this token. Copy it again from BotFather.")
		}
		return errors.New(name + " cannot be reached, so the token was not saved. Try again.")
	}
	return b.reset(state{Token: token, Bot: bot})
}

// RemoveToken forgets the bot and the phone.
func (b *Bridge) RemoveToken() error { return b.reset(state{}) }

func (b *Bridge) reset(to state) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	to.Awake, to.Took = b.st.Awake, b.st.Took
	was := b.st
	to.NoCards, to.Reports = was.NoCards, was.Reports
	b.st = to
	if err := b.save(); err != nil {
		b.st = was
		return err
	}
	b.dropWork()
	b.recv, b.takenAt = "", time.Time{}
	if b.stopRecv != nil {
		b.stopRecv()
	}
	kick(b.wakeRecv)
	kick(b.wakeTx)
	b.opt.Teams.Changed()
	return nil
}

// dropWork gives up what is under way for the old bot or phone. Call with
// b.mu held.
func (b *Bridge) dropWork() {
	b.gen++
	b.send, b.answers = "", nil
	if b.stopUpload != nil {
		b.stopUpload()
	}
	if b.stopFetch != nil {
		b.stopFetch()
	}
}

// NewCode makes a one-time code to pair the phone with.
func (b *Bridge) NewCode() error {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.st.Token == "":
		return errors.New("Paste the bot's token first.")
	case b.st.Phone != nil:
		return errors.New("A phone is paired already. Unpair it first.")
	}
	was := b.st.Code
	b.st.Code = &pairing{Code: fmt.Sprintf("%06d", n.Int64()), Until: b.opt.Now().Add(codeFor)}
	if err := b.save(); err != nil {
		b.st.Code = was
		return err
	}
	b.opt.Teams.Changed()
	return nil
}

// Unpair forgets the phone: it is answered no more.
func (b *Bridge) Unpair() error {
	return b.change(func(st *state) {
		st.Phone, st.Code, st.Pending, st.Out = nil, nil, nil, nil
		st.Cards, st.Press, st.Album = nil, nil, nil
		st.Pin, st.Talk, st.Asked, st.From = teamKey{}, talk{}, nil, nil
	}, b.dropWork)
}

// Status is where the bridge stands.
func (b *Bridge) Status() Status {
	teams := b.opt.Teams.ChatTeams()
	b.mu.Lock()
	defer b.mu.Unlock()
	s := Status{Set: b.st.Token != "", Bot: b.st.Bot, Paired: b.st.Phone != nil, Teams: len(teams), Cards: !b.st.NoCards, Reports: cmp.Or(b.st.Reports, "phone"), Problem: b.recv}
	if s.Problem == "" {
		s.Problem = b.send
	}
	s.Awake, s.CanAwake = b.st.Awake, b.opt.CanAwake
	if p := b.st.Phone; p != nil {
		s.Phone = p.Name
		// Team is where every message goes, when there is such a one.
		if len(teams) == 1 {
			s.Team = teams[0].Name
		} else if t, ok := find(teams, b.st.Pin); ok {
			s.Team = label(teams, t)
		}
	}
	if c := b.st.Code; c != nil {
		switch {
		case c.Wrong >= codeTries:
			s.Spent = "wrong"
		case !b.opt.Now().Before(c.Until):
			s.Spent = "old"
		default:
			s.Code, s.Until = c.Code, c.Until.UTC().Format(time.RFC3339)
		}
	}
	return s
}

// --- from the phone ---

// wait sleeps d, less when woken. It says whether the bridge goes on.
func (b *Bridge) wait(d time.Duration, wake chan struct{}) bool {
	var t <-chan time.Time
	if d > 0 {
		t = time.After(d)
	}
	select {
	case <-b.ctx.Done():
		return false
	case <-wake:
	case <-t:
	}
	return true
}

// after is how long to wait after the n-th failure in a row.
func (b *Bridge) after(err error, n int) time.Duration {
	var r RetryAfter
	if errors.As(err, &r) {
		return time.Duration(r)
	}
	if errors.Is(err, ErrTaken) {
		return 5 * b.opt.Retry
	}
	return b.opt.Retry << min(n, 5)
}

// words says what an error means to the owner.
func (b *Bridge) words(err error) string {
	name := b.opt.Service.Name()
	switch {
	case errors.Is(err, errSave):
		return "rig-roll could not save what came from your phone: " + err.Error()
	case errors.Is(err, ErrRefused):
		return name + " refuses this bot's token. Remove it and paste a new one from BotFather."
	case errors.Is(err, ErrTaken):
		return name + " does not hand over messages: another program is reading this bot, most likely a second rig-roll with the same token. Stop that one, or give this rig-roll a bot of its own."
	case errors.Is(err, ErrRejected):
		return name + " did not accept a message for your phone, so it was left out. Did you block the bot?"
	}
	return name + " cannot be reached. rig-roll keeps trying."
}

// problem records what is wrong in one direction. Call with b.mu held.
func (b *Bridge) problem(at *string, words string) {
	if *at == words {
		return
	}
	*at = words
	if words != "" {
		b.opt.Log(words)
	}
	b.opt.Teams.Changed()
}

func (b *Bridge) receive() {
	defer b.wg.Done()
	fails, menu := 0, ""
	for b.ctx.Err() == nil {
		b.handOver()
		b.mu.Lock()
		token, after := b.st.Token, b.st.Seq
		if b.opt.Now().Sub(b.st.SeqAt) >= idleAfter {
			after = 0
		}
		ctx, cancel := b.receiving()
		b.stopRecv = cancel
		b.mu.Unlock()
		if token == "" {
			cancel()
			if !b.wait(0, b.wakeRecv) {
				return
			}
			continue
		}
		if menu != token {
			menu = b.setMenu(ctx, token)
		}
		msgs, err := b.opt.Service.Receive(ctx, token, after)
		changed := errors.Is(ctx.Err(), context.Canceled)
		quiet := errors.Is(ctx.Err(), context.DeadlineExceeded) // an album is whole
		cancel()
		if changed {
			continue // the token changed, or the hub stops
		}
		if quiet && len(msgs) == 0 {
			if err := b.closeAlbum(token); err != nil {
				b.mu.Lock()
				b.problem(&b.recv, b.words(err))
				b.mu.Unlock()
				if !b.wait(b.opt.Retry, b.wakeRecv) {
					return
				}
			}
			continue
		}
		for _, m := range msgs {
			// A message still pending means the hub stops: the rest
			// comes again after the restart.
			if err != nil || b.ctx.Err() != nil {
				break
			}
			// It ends an album and comes after it.
			if b.endsAlbum(m) {
				if err = b.closeAlbum(token); err != nil || b.ctx.Err() != nil {
					break
				}
			}
			err = b.take(token, m)
			b.handOver()
		}
		b.mu.Lock()
		if b.st.Token != token {
			b.mu.Unlock()
			continue
		}
		if errors.Is(err, ErrTaken) {
			b.takenAt = b.opt.Now()
		}
		if err != nil {
			b.problem(&b.recv, b.words(err))
		} else if b.opt.Now().Sub(b.takenAt) > 2*time.Minute {
			// Two readers get through by turns: one good read in between
			// does not mean the other has stopped.
			b.problem(&b.recv, "")
		}
		b.mu.Unlock()
		if err == nil {
			fails = 0
			continue
		}
		fails++
		d := b.after(err, fails)
		if errors.Is(err, ErrRefused) {
			d = 0 // until the token changes
		}
		if !b.wait(d, b.wakeRecv) {
			return
		}
	}
}

// handOver gives the waiting message to its team, and a waiting answer to
// its card.
func (b *Bridge) handOver() {
	b.answerPress()
	b.mu.Lock()
	p := b.st.Pending
	b.mu.Unlock()
	if p == nil || b.ctx.Err() != nil {
		return
	}
	var pictures [][]byte
	var left []string
	if len(p.Attached) > 0 {
		var ok bool
		if pictures, left, ok = b.fetch(p); !ok {
			return // stopped: it waits
		}
	}
	said, took := b.deliver(p, pictures, left)
	var buttons []Button // asked before b.mu: the teams are
	if p.Kind == "status" {
		buttons = b.resumeButtons()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.st.Pending != p {
		return // unpaired meanwhile
	}
	b.st.Pending = nil
	if took {
		b.st.Talk = talk{p.teamKey, b.opt.Now()}
	}
	if said != "" {
		n := len(b.st.Out)
		if p.Question != 0 {
			said += "\n\n" + p.quoted()
		}
		b.put(p.teamKey, said)
		b.buttons(buttons)
		if p.Question != 0 {
			b.st.Out[n].Edit = p.Question
		}
	}
	if err := b.save(); err != nil {
		b.opt.Log("chat.json could not be saved: " + err.Error())
	}
	kick(b.wakeTx)
}

// take reads one message: it saves what follows from it together with its
// place, so that it is read once.
func (b *Bridge) take(token string, m Message) error {
	if m.ReplyTo != 0 || m.Press != "" {
		b.tx.Lock() // until the card just sent is saved
		defer b.tx.Unlock()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.st.Token != token {
		return nil
	}
	was := b.st
	b.st.Seq, b.st.SeqAt = m.Seq, b.opt.Now()
	shown := false // the page shows what changed
	reply := ""    // to a chat that is not paired
	switch p := b.st.Phone; {
	case !m.Private:
	case p == nil:
		shown, reply = b.pair(m)
	case m.Chat != p.Chat || m.From != p.User:
	case m.Press != "":
		b.pressed(m)
	case m.Group != "":
		b.albumPart(m)
	default:
		shown = b.fromPhone(m)
	}
	if err := b.save(); err != nil {
		b.st = was
		return fmt.Errorf("%w: %v", errSave, err)
	}
	if reply != "" {
		b.answerUnpaired(m.Chat, reply)
	}
	if shown {
		b.opt.Teams.Changed()
	}
	kick(b.wakeTx)
	return nil
}

var sixDigits = regexp.MustCompile(`^[0-9]{6}$`)

// pair takes a code from a phone that is not paired. reply says what a
// message that did not pair is answered (unpaired.go); a button press is not.
// Call with b.mu held.
func (b *Bridge) pair(m Message) (shown bool, reply string) {
	if m.Press != "" {
		return false, ""
	}
	text := strings.TrimSpace(m.Text)
	if rest, ok := strings.CutPrefix(text, "/start "); ok {
		text = strings.TrimSpace(rest)
	} else if !sixDigits.MatchString(text) {
		return false, notPaired
	}
	c := b.st.Code
	if c == nil || c.Wrong >= codeTries || !b.opt.Now().Before(c.Until) {
		return false, badCode
	}
	if text != c.Code {
		wrong := *c
		wrong.Wrong++
		b.st.Code = &wrong
		return true, badCode
	}
	b.st.Phone, b.st.Code = &phone{Chat: m.Chat, User: m.From, Name: m.Name}, nil
	teams := b.opt.Teams.ChatTeams()
	said := "This phone is paired with rig-roll. "
	switch {
	case len(teams) == 1:
		said += "What you write here goes to the Lead of " + teams[0].Name + "."
	default:
		said += teamList(teams, teamKey{}, teamKey{})
		if len(teams) > 1 {
			said += "\n\nOr start a message with a team's name and a colon, or reply to its message. When rig-roll cannot tell, it asks which team."
		}
	}
	b.put(teamKey{}, said)
	return true, ""
}

// fromPhone is a message of the paired phone: a command, or words for a
// team's Lead (route.go finds which). Call with b.mu held.
func (b *Bridge) fromPhone(m Message) (shown bool) {
	say := func(s string) { b.put(teamKey{}, s) }
	text := strings.TrimSpace(m.Text)
	if text == "" && len(m.Attached) == 0 {
		say("Nothing was sent: only text and pictures are taken.")
		return false
	}
	if len(m.Attached) > 0 && b.cardOf(m.ReplyTo) != nil {
		b.pictureReply(m, text)
		return false
	}
	if b.replied(m, text) {
		return false
	}
	pictures, left := usable(m.Attached)
	if len(m.Attached) > 0 && len(pictures) == 0 {
		say(notSent(left))
		return false
	}
	teams := b.opt.Teams.ChatTeams()
	words, kind, command := text, "", ""
	if f := strings.Fields(text); len(f) > 0 {
		if m := commandWord.FindStringSubmatch(f[0]); m != nil {
			command, words = strings.ToLower(m[1]), strings.TrimSpace(strings.TrimPrefix(text, f[0]))
		}
	}
	if len(pictures) > 0 && command != "" && command != "task" {
		defer say("The picture did not go along: a command takes none.")
	}
	switch command {
	case "team":
		say(b.pin(teams, words))
		return true
	case "unpin":
		if b.st.Pin.Team == "" {
			say("No team is pinned.")
			return false
		}
		b.st.Pin = teamKey{}
		say("Unpinned. A message goes to the team you are talking with again, and when there is none rig-roll asks which team.")
		return true
	case "status", "stats":
		kind = command
	case "task":
		kind = command
		if words == "" {
			s := "Write what the task is after the command, for example: /task Fix the typo on the start page."
			if len(pictures) > 0 {
				s += " The picture was not sent."
			}
			say(s)
			return false
		}
	case "":
	case "start", "help":
		say(commandList)
		return false
	default:
		say("There is no command /" + command + ".\n\n" + commandList)
		return false
	}
	bot, _, _ := strings.Cut(b.st.Token, ":")
	p := message{Ref: fmt.Sprintf("%s:%d:%d", bot, m.Chat, m.ID), Kind: kind}
	if command == "" { // words for a Lead, not a command
		p.Quote = quoteOf(m.Quote)
	}
	if kind == "stats" { // it never asks which team, nor moves the pin
		period, team, bad := statsAsked(teams, words)
		if bad != "" {
			say(bad)
			return false
		}
		p.Text, p.teamKey = period, team
		b.st.Pending = &p
		return false
	}
	if kind != "status" && len(teams) < 2 {
		if _, ok := find(teams, b.st.Pin); !ok && b.st.Pin.Team != "" {
			// Told once: the next goes to the only team left.
			b.st.Pin = teamKey{}
			say("Your message was not sent: the team you pinned is gone. " + teamList(teams, teamKey{}, teamKey{}))
			return true
		}
		if len(teams) == 0 {
			say("Your message was not sent. " + teamList(teams, teamKey{}, teamKey{}))
			return false
		}
	}
	to, rest, ask, note := b.route(teams, m.ReplyTo, words)
	if to.ID != "" {
		p.teamKey = keyOf(to)
	}
	switch {
	case kind == "status":
		// Every team has its line without one; it never asks.
		b.st.Pending = &p
		return false
	case rest == "" && (len(pictures) == 0 || kind == "task"):
		name := to.Name
		if len(ask) > 0 {
			name = ask[0].Name
		}
		say("Write your message after the name, for example: " + name + ": fix the login")
		return false
	}
	p.Text, p.Attached, p.Group = rest, pictures, m.Group
	if len(left) > 0 {
		say(leftOut(left))
	}
	if note == pinGone {
		b.st.Pin = teamKey{}
	}
	if len(ask) > 0 {
		b.ask(teams, ask, note, m.ID, p)
		return note == pinGone
	}
	b.st.Pending = &p
	return false
}

// --- to the phone ---

// collect moves the Leads' answers into the pieces that wait to be sent.
// An answer to another bot or phone than the present one is dropped.
func (b *Bridge) collect() {
	b.collectNews() // ends of tasks (tasks.go)
	teams := b.opt.Teams.ChatTeams()
	for _, t := range teams {
		replies := b.opt.Teams.OutsideReplies(t.ID)
		b.collectFiles() // after the read: a file shown before an answer goes first
		for _, r := range replies {
			err := b.once(r.Ref, func() {
				bot, _, _ := strings.Cut(b.st.Token, ":")
				if p := b.st.Phone; p != nil && strings.HasPrefix(r.Ref, fmt.Sprintf("%s:%d:", bot, p.Chat)) {
					b.putText(keyOf(t), answer(label(teams, t), r, len(teams) > 1))
					b.st.Talk = talk{keyOf(t), b.opt.Now()}
				}
			})
			if err == nil {
				if err := b.opt.Teams.OutsideSent(t.ID, r.Ref); err != nil {
					b.opt.Log("an answer could not be marked as sent: " + err.Error())
				}
			}
		}
	}
}

// answer is what the phone is sent for a reply.
func answer(team string, r Reply, named bool) Text {
	text := r.Text
	switch {
	case r.Stopped:
		text = "The Lead was stopped before it answered."
	case r.Failed:
		text = "The Lead gave no answer. See rig-roll on your computer."
	}
	if named {
		return join(plain(team+":\n"), formatted(text))
	}
	return formatted(text)
}

func (b *Bridge) deliverOut() {
	defer b.wg.Done()
	changed, done := b.opt.Teams.Subscribe()
	defer done()
	fails := 0
	for b.ctx.Err() == nil {
		b.collect()
		b.syncCards()
		if !b.sendUnpaired() {
			return
		}
		b.tx.Lock()
		b.mu.Lock()
		var send func(context.Context) (int64, error)
		var sent func(int64, error)
		if p := b.st.Phone; p != nil {
			send, sent = b.next(b.st.Token, p.Chat)
		}
		gen := b.gen
		upload := send != nil && len(b.st.Out) > 0 && b.st.Out[0].File != nil
		b.mu.Unlock()
		if send == nil {
			b.tx.Unlock()
			select {
			case <-b.ctx.Done():
				return
			case <-changed:
			case <-b.wakeTx:
			}
			continue
		}
		// Not cut off by Close: a send cut off may be repeated.
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if upload {
			b.tx.Unlock() // it takes long, and a press must not wait for it
		}
		id, err := send(ctx)
		cancel()
		if upload {
			b.tx.Lock()
		}
		b.mu.Lock()
		if gen != b.gen {
			b.mu.Unlock()
			b.tx.Unlock()
			continue
		}
		if err == nil || errors.Is(err, ErrRejected) {
			sent(id, err)
			if serr := b.save(); serr != nil {
				b.opt.Log("chat.json could not be saved: " + serr.Error())
			}
		}
		var wait RetryAfter
		switch {
		case err == nil:
			b.problem(&b.send, "")
		case !errors.As(err, &wait):
			b.problem(&b.send, b.words(err))
		}
		b.mu.Unlock()
		b.tx.Unlock()
		if err == nil || errors.Is(err, ErrRejected) {
			fails = 0
			continue
		}
		fails++
		d, wake := b.after(err, fails), b.wakeTx
		switch {
		case errors.Is(err, ErrRefused):
			d = 0 // until the token changes
		case errors.As(err, &wait):
			wake = nil // the service said how long
		}
		if !b.wait(d, wake) {
			return
		}
	}
}

// next is what goes to the phone now: the call, and what to note once the
// service took it or rejected it. Both are nil with nothing to send. Call
// with b.mu held; the note is made with it held too.
func (b *Bridge) next(token string, chat int64) (func(context.Context) (int64, error), func(int64, error)) {
	if len(b.st.Out) > 0 {
		p := b.st.Out[0]
		if p.File != nil {
			return b.nextFile(token, chat, p)
		}
		return func(ctx context.Context) (int64, error) {
				if p.Edit != 0 {
					// Rejected: the question cannot be changed any
					// more, so what it became goes as a new message.
					if err := b.opt.Service.Edit(ctx, token, chat, p.Edit, p.formatted(), nil); !errors.Is(err, ErrRejected) {
						return p.Edit, err
					}
				}
				return b.opt.Service.Send(ctx, token, chat, p.formatted(), p.Buttons)
			}, func(msg int64, err error) {
				b.st.Out = b.st.Out[1:]
				if err == nil {
					b.wasFrom(p.teamKey, msg)
				}
			}
	}
	return b.nextCard(token, chat)
}

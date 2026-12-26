package chat

// Pictures from the phone (docs/design.md 8.11). chat.json keeps only the
// service's name for a file: it is downloaded when its message goes to its
// team, so nothing is fetched for a refusal, a card or a message that still
// waits for its team, and a restart downloads it again.
//
// An album comes as one message per picture, with neither their number nor an
// end mark. Its parts are kept until none came for Options.Album, or until
// another message of the owner's comes, and then go as one.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Attached is something a message holds besides words.
type Attached struct {
	File  string `json:"file,omitempty"` // what Download takes
	Size  int64  `json:"size,omitempty"`
	Other string `json:"other,omitempty"` // what it is, when it is never taken
}

const (
	// maxPicture is the most a file attached on the page may hold, and the
	// most Telegram lets a bot download.
	maxPicture = 20 << 20
	// fetchTries is how often a download fails before it is given up.
	fetchTries = 3

	tooBig     = "a file is larger than 20 MB" // it may be no picture
	noDownload = "a picture could not be downloaded from Telegram, so send it again"
	heic       = "a HEIC picture cannot be read, so send it as a photo"
	notPicture = "a file is not a PNG, JPEG, WebP or GIF picture"

	blindLead = "The Lead's model takes no images, so it cannot see your picture and got only the file's path."
	blindTask = "The Lead's model takes no images, so the Lead cannot see your picture, but the task has the file."
)

// usable are those of attached that can be tried, and why the others are not
// taken.
func usable(attached []Attached) (pictures []Attached, left []string) {
	for _, a := range attached {
		switch {
		case a.Other != "":
			left = once(left, a.Other+" is not taken")
		case a.Size > maxPicture:
			left = once(left, tooBig)
		default:
			pictures = append(pictures, a)
		}
	}
	return pictures, left
}

func once(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

func notSent(left []string) string { return "Nothing was sent: " + strings.Join(left, "; ") + "." }

func leftOut(left []string) string { return "Left out: " + strings.Join(left, "; ") + "." }

// quoted is how the bot names a message back to the owner.
func (p message) quoted() string {
	n := len(p.Attached)
	if n == 0 {
		return quote(p.Text)
	}
	s := "Your picture"
	if n > 1 {
		s = fmt.Sprintf("Your %d pictures", n)
	}
	if p.Text != "" {
		s += " with " + quote(p.Text)
	}
	return s
}

// pictureReply is a reply to a card that holds something besides words: the
// words are the answer, the rest does not go. A settled card takes neither.
// Call with b.mu held.
func (b *Bridge) pictureReply(m Message, text string) {
	what := "The picture"
	if slices.ContainsFunc(m.Attached, func(a Attached) bool { return a.Other != "" }) {
		what = "What you attached"
	}
	what += " did not go along, since a card takes only words"
	switch c := b.cardOf(m.ReplyTo); {
	case c.End != "":
		b.put(teamKey{}, what+". Nothing was changed. "+c.End)
	case text != "":
		b.replied(m, text)
		b.put(teamKey{}, what+": your words are the answer.")
	default:
		b.put(teamKey{}, what+": it is still open, so answer it in words.")
	}
}

// joinWords puts the captions of an album's pictures together.
func joinWords(a, b string) string {
	return strings.TrimSpace(strings.TrimSpace(a) + "\n" + strings.TrimSpace(b))
}

// albumPart keeps a part of an album. One that comes after its album went to
// wait for a team joins it there. Call with b.mu held.
func (b *Bridge) albumPart(m Message) {
	if i := slices.IndexFunc(b.st.Asked, func(a asked) bool { return a.Group == m.Group }); i >= 0 {
		pictures, left := usable(m.Attached)
		// Copies: take puts the old state back if this cannot be saved.
		b.st.Asked = slices.Clone(b.st.Asked)
		a := &b.st.Asked[i]
		a.Attached = append(slices.Clip(a.Attached), pictures...)
		a.Text = joinWords(a.Text, m.Text)
		if a.Kind == "" && a.Quote == "" {
			a.Quote = quoteOf(m.Quote)
		}
		if len(left) > 0 {
			b.put(teamKey{}, leftOut(left))
		}
		return
	}
	album := m
	if was := b.st.Album; was != nil {
		album = *was
		album.Attached = append(slices.Clip(was.Attached), m.Attached...)
		album.Text = joinWords(album.Text, m.Text)
		if album.ReplyTo == 0 {
			album.ReplyTo, album.Quote = m.ReplyTo, m.Quote
		}
	}
	b.st.Album, b.albumAt = &album, time.Now()
}

// endsAlbum says whether m is the paired phone's and no part of the album
// that is coming in.
func (b *Bridge) endsAlbum(m Message) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	a, p := b.st.Album, b.st.Phone
	return a != nil && p != nil && m.Private && m.Chat == p.Chat && m.From == p.User && (m.Press != "" || m.Group != a.Group)
}

// closeAlbum takes the parts that came as one message, and hands it over.
func (b *Bridge) closeAlbum(token string) error {
	b.tx.Lock() // it may answer a card just sent
	b.mu.Lock()
	shown, err := false, error(nil)
	if b.st.Token == token && b.st.Album != nil {
		was := b.st
		album := *b.st.Album
		b.st.Album = nil
		shown = b.fromPhone(album)
		if serr := b.save(); serr != nil {
			b.st, shown, err = was, false, fmt.Errorf("%w: %v", errSave, serr)
		}
	}
	b.mu.Unlock()
	b.tx.Unlock()
	if shown {
		b.opt.Teams.Changed()
	}
	if err == nil {
		kick(b.wakeTx)
		b.handOver()
	}
	return err
}

// receiving is the context of one read: with an album coming in, it ends when
// the album has been quiet long enough. Call with b.mu held.
func (b *Bridge) receiving() (context.Context, context.CancelFunc) {
	if b.st.Album != nil {
		return context.WithDeadline(b.ctx, b.albumAt.Add(b.opt.Album))
	}
	return context.WithCancel(b.ctx)
}

// fetch downloads the pictures of p, which waits to go to its team. ok is
// false when it was stopped: rig-roll closes, or the phone or the bot went.
func (b *Bridge) fetch(p *message) (pictures [][]byte, left []string, ok bool) {
	if _, there := find(b.opt.Teams.ChatTeams(), p.teamKey); !there {
		return nil, nil, true // deliver says so
	}
	ctx, cancel := context.WithCancel(b.ctx)
	defer cancel()
	b.mu.Lock()
	if b.st.Pending != p {
		b.mu.Unlock()
		return nil, nil, false
	}
	token := b.st.Token
	b.stopFetch = cancel
	b.mu.Unlock()
	for _, a := range p.Attached {
		data, why := b.download(ctx, token, a.File)
		if ctx.Err() != nil {
			return nil, nil, false
		}
		if why != "" {
			left = once(left, why)
			continue
		}
		pictures = append(pictures, data)
	}
	return pictures, left, true
}

// download gets one picture, or why it is not taken. An unreachable service,
// or one that asks to wait, is waited for; other failures are tried
// fetchTries times.
func (b *Bridge) download(ctx context.Context, token, file string) ([]byte, string) {
	for n, fails := 1, 0; ctx.Err() == nil; n++ {
		one, cancel := context.WithTimeout(ctx, 2*time.Minute)
		data, err := b.opt.Service.Download(one, token, file, maxPicture)
		cancel()
		var wait RetryAfter
		switch {
		case ctx.Err() != nil:
			return nil, ""
		case err == nil:
			return data, unreadable(data)
		case errors.Is(err, ErrTooBig):
			return nil, tooBig
		case errors.Is(err, ErrRejected):
			return nil, noDownload
		case !errors.Is(err, ErrUnreachable) && !errors.Is(err, ErrRefused) && !errors.As(err, &wait):
			if fails++; fails == fetchTries {
				return nil, noDownload
			}
		}
		b.mu.Lock()
		if ctx.Err() == nil {
			b.problem(&b.recv, b.words(err))
		}
		b.mu.Unlock()
		after := time.After(b.after(err, n))
		if errors.Is(err, ErrRefused) {
			after = nil // until the token changes
		}
		select {
		case <-ctx.Done():
		case <-after:
		}
	}
	return nil, ""
}

// unreadable says why data is no picture a model reads, "" when it is one.
// Its first bytes tell, not the name or type the sender gave it.
func unreadable(data []byte) string {
	switch http.DetectContentType(data) {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return ""
	}
	if len(data) >= 12 && string(data[4:8]) == "ftyp" && slices.Contains([]string{"heic", "heix", "heim", "heis", "hevc", "hevx", "mif1", "msf1"}, string(data[8:12])) {
		return heic
	}
	return notPicture
}

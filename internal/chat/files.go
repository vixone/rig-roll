package chat

// The files a Lead shows the owner go to his phone (docs/design.md 8.11).
// They wait in chat.json with the other pieces, by path, and are read when
// they are sent. One that cannot go becomes a line that says why.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// File is a file a Lead showed. Ref names it within its team.
type File struct{ Ref, Path, Caption string }

// Upload is a file to send. Photo asks for it to show as a picture.
type Upload struct {
	Name, Caption string
	Data          []byte
	Photo         bool
}

// outFile is a file among the pieces that wait to be sent. Team is its team's
// name as the owner reads it.
type outFile struct {
	Path string `json:"path"`
	Team string `json:"team"`
	// tries counts those that failed while the service could be reached.
	tries int
}

const (
	captionMost = 1024 // Telegram's, in UTF-16 units
	fileTries   = 3
	closeGrace  = 15 * time.Second
)

var photoTypes = []string{".png", ".jpg", ".jpeg", ".webp"}

// FileLimit is the largest file the paired phone takes, 0 with no phone.
func (b *Bridge) FileLimit() int {
	if !b.Paired() {
		return 0
	}
	most, _ := b.opt.Service.Largest()
	return most
}

// collectFiles moves the files the Leads showed into the pieces that wait to
// be sent. It is called after each read of what a Lead wrote (answers, cards,
// ends of tasks) and before that is lined up, so that a file shown before it
// goes first. Without a paired phone a file is dropped.
func (b *Bridge) collectFiles() {
	teams := b.opt.Teams.ChatTeams()
	for _, t := range teams {
		for _, x := range b.opt.Teams.Files(t.ID) {
			key := "file:" + t.ID + "@" + t.Made + ":" + x.Ref
			b.mu.Lock()
			var err error
			if !slices.Contains(b.st.Took, key) {
				was := b.st
				if b.st.Phone != nil {
					name := label(teams, t)
					b.st.Out = append(b.st.Out, piece{teamKey: keyOf(t), Text: fileCaption(name, x), File: &outFile{Path: x.Path, Team: name}})
				}
				b.st.Took = append(b.st.Took, key)
				if i := len(b.st.Took) - keptRefs; i > 0 {
					b.st.Took = b.st.Took[i:]
				}
				if err = b.save(); err != nil {
					b.st = was
					b.opt.Log("chat.json could not be saved: " + err.Error())
				}
			}
			b.mu.Unlock()
			if err == nil {
				if err := b.opt.Teams.FileSent(t.ID, x.Ref); err != nil {
					b.opt.Log("a file could not be marked as taken: " + err.Error())
				}
			}
		}
	}
}

// fileCaption is the words under a file: the team's name, then the caption or
// else the file's name, as much as fits.
func fileCaption(team string, x File) string {
	s := team + ":\n" + cmp.Or(strings.TrimSpace(x.Caption), filepath.Base(x.Path))
	if p := split(s, captionMost-1); len(p) > 1 {
		s = p[0] + "…"
	}
	return s
}

// nextFile is next for a file. The call takes no notice of next's deadline:
// an upload has its own, by its size. Call with b.mu held.
func (b *Bridge) nextFile(token string, chat int64, p piece) (func(context.Context) (int64, error), func(int64, error)) {
	f, gen, why := p.File, b.gen, ""
	return func(context.Context) (msg int64, err error) {
			msg, why, err = b.upload(gen, token, chat, p.teamKey, f.Path, p.Text)
			if err != nil && b.failedForGood(token, f, err) {
				why, err = fmt.Sprintf("%s did not take it in %d tries", b.opt.Service.Name(), fileTries), nil
			}
			return msg, err
		}, func(msg int64, err error) {
			if why == "" {
				b.st.Out = b.st.Out[1:]
				if err == nil {
					b.wasFrom(p.teamKey, msg)
				}
				return
			}
			// The line takes the file's place, so that the order stays.
			line := f.Team + ": " + filepath.Base(f.Path) + " did not come to your phone: " + why + ". It is on the page."
			b.st.Out = append([]piece{{teamKey: p.teamKey, Text: line}}, b.st.Out[1:]...)
		}
}

// upload sends one file. why says, for the owner, that it cannot go at all;
// err that it is worth another try.
func (b *Bridge) upload(gen int, token string, chat int64, team teamKey, path, caption string) (msg int64, why string, err error) {
	most, mostPhoto := b.opt.Service.Largest()
	data, err := b.opt.Teams.ReadFile(team.Team, path, most)
	switch {
	case err != nil:
		return 0, "it was moved or removed, or cannot be read", nil
	case len(data) == 0:
		return 0, "it is empty", nil
	case len(data) > most:
		return 0, fmt.Sprintf("it is larger than %d MB", most>>20), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), cmp.Or(b.opt.Upload, time.Minute+time.Duration(len(data)/100_000)*time.Second))
	defer cancel()
	// Closing gives it a while more, since a send cut off may be repeated;
	// unpairing cuts it at once (dropWork).
	defer context.AfterFunc(b.ctx, func() { time.AfterFunc(closeGrace, cancel) })()
	b.mu.Lock()
	if gen != b.gen {
		b.mu.Unlock()
		return 0, "", context.Canceled
	}
	b.stopUpload = cancel
	b.mu.Unlock()
	u := Upload{Name: filepath.Base(path), Caption: caption, Data: data}
	u.Photo = len(data) <= mostPhoto && slices.Contains(photoTypes, strings.ToLower(filepath.Ext(path)))
	msg, err = b.opt.Service.SendFile(ctx, token, chat, u)
	if u.Photo && errors.Is(err, ErrRejected) {
		// Its sides are too long or too unlike for a photo, for one.
		u.Photo = false
		msg, err = b.opt.Service.SendFile(ctx, token, chat, u)
	}
	switch {
	case errors.Is(err, ErrTooBig):
		return 0, "it is too large for " + b.opt.Service.Name(), nil
	case errors.Is(err, ErrRejected):
		return 0, b.opt.Service.Name() + " did not accept it", nil
	}
	return msg, "", err
}

// failedForGood counts a failed upload against its file when the service can
// be reached, and says when it has had its tries. A lost network counts for
// nothing: the file waits, as a message does.
func (b *Bridge) failedForGood(token string, f *outFile, err error) bool {
	var wait RetryAfter
	if errors.As(err, &wait) || errors.Is(err, ErrRefused) || b.ctx.Err() != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(b.ctx, 15*time.Second)
	defer cancel()
	if _, err := b.opt.Service.Check(ctx, token); err != nil {
		return false
	}
	f.tries++ // deliverOut's alone
	return f.tries >= fileTries
}

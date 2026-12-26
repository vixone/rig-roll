package chat_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram"
	"rigroll/internal/chat/telegram/standin"
)

var (
	png  = "\x89PNG\r\n\x1a\n" + "a png"
	jpeg = "\xff\xd8\xff\xe0" + "a jpeg"
	gif  = "GIF89a" + "a gif"
	webp = "RIFF\x00\x00\x00\x00WEBPVP8 " + "a webp"
	heic = "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00"
)

// pictureStub is what the teams got with pictures.
type pictureStub struct {
	taken []string // the pictures of each message taken, joined by "+"
	blind bool
}

func (s *hubStub) SayPictures(team, text, quote, ref string, pictures [][]byte) (bool, bool, error) {
	if s.onSay != nil {
		s.onSay()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return false, false, s.err
	}
	if !slices.Contains(s.refs, ref) {
		s.refs = append(s.refs, ref)
		s.said = append(s.said, team+": "+text)
		s.quotes = append(s.quotes, quote)
		s.taken = append(s.taken, joined(pictures))
	}
	return s.waits, s.blind, nil
}

func (s *hubStub) AddPictureTask(team, text, ref string, pictures [][]byte) (string, bool, error) {
	id, err := s.AddTask(team, text, ref)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.taken = append(s.taken, joined(pictures))
	}
	return id, s.blind, err
}

func joined(pictures [][]byte) string {
	var out []string
	for _, p := range pictures {
		out = append(out, string(p))
	}
	return strings.Join(out, "+")
}

func (s *hubStub) pictures() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.taken)
}

func photo(data, words string) standin.From {
	return standin.From{Kind: "photo", File: []byte(data), Text: words}
}

func file(data, words string) standin.From {
	return standin.From{Kind: "document", File: []byte(data), Text: words}
}

func inAlbum(f standin.From, album string) standin.From {
	f.Album = album
	return f
}

// took waits for the n-th message with pictures.
func (r *rig) took(n int) string {
	r.t.Helper()
	waitFor(r.t, fmt.Sprintf("%d messages with pictures", n), func() bool { return len(r.hub.pictures()) >= n })
	return r.hub.pictures()[n-1]
}

// answers waits for the next message to the phone after before.
func (r *rig) tells(before int, want ...string) {
	r.t.Helper()
	has(r.t, r.sent(before + 1)[before], want...)
}

func (r *rig) sentCount() int { return len(r.tg.Sent()) }

// waiting reads what chat.json holds.
func (r *rig) saved() string {
	b, _ := os.ReadFile(filepath.Join(r.home, "chat.json"))
	return string(b)
}

func TestAPictureReachesTheLeadWithItsWords(t *testing.T) {
	r := newRig(t, "Shop")
	r.pair()
	for i, m := range []standin.From{
		photo(jpeg, "look at this"), file(png, "a png"), file(jpeg, "a jpeg"), file(webp, "a webp"), file(gif, "a gif"),
		{Kind: "animation", Mime: "image/gif", File: []byte(gif), Text: "a moving one"}, photo(jpeg, ""),
	} {
		r.tg.Say(m)
		if got := r.took(i + 1); got != string(m.File) {
			t.Fatalf("%d: got %q", i, got)
		}
		r.said("shop: " + m.Text)
	}
	r.read()
	if n := r.sentCount(); n != 2 {
		t.Fatalf("the phone was told too: %q", r.sent(n))
	}
}

func TestPicturesSentTogetherAreOneMessage(t *testing.T) {
	r := newRig(t, "Shop")
	r.pair()
	r.tg.Say(inAlbum(photo(jpeg, "both of these"), "a1"))
	r.tg.Say(inAlbum(file(png, "and this"), "a1"))
	if got := r.took(1); got != jpeg+"+"+png {
		t.Fatalf("got %q", got)
	}
	r.said("shop: both of these\nand this")

	// Another message ends an album at once, and comes after it.
	r.b.Close()
	r.album = time.Hour
	r.start()
	r.tg.Say(inAlbum(photo(jpeg, "first"), "a2"))
	r.tg.Say(inAlbum(photo(gif, "second"), "a3"))
	r.tg.Say(standin.From{Text: "third"})
	waitFor(t, "three messages", func() bool { return len(r.hub.got()) == 3 })
	r.said("shop: first", "shop: second", "shop: third")
}

func TestARestartWhileAnAlbumComesInLosesNothing(t *testing.T) {
	r := newRig(t, "Shop")
	r.album = time.Hour
	r.b.Close()
	r.start()
	r.pair()
	r.tg.Say(inAlbum(photo(jpeg, "two"), "a1"))
	waitFor(t, "the first part to be saved", func() bool { return strings.Contains(r.saved(), `"a1"`) })
	r.b.Close()
	r.tg.Say(inAlbum(photo(png, ""), "a1"))
	r.album = 100 * time.Millisecond
	r.start()
	if got := r.took(1); got != jpeg+"+"+png {
		t.Fatalf("got %q", got)
	}
	r.said("shop: two")
}

func TestARestartAroundTheDownloadHandsAPictureOverOnce(t *testing.T) {
	r := newRig(t, "Shop")
	r.pair()
	// Before the download ends.
	r.tg.Fail("download", standin.Hang)
	r.tg.Say(photo(jpeg, "one"))
	waitFor(t, "the download", func() bool { return r.tg.Failing("download") == 0 })
	r.b.Close()
	r.said()
	// After it, before chat.json says the team has it.
	var before string
	r.hub.onSay = func() { before = r.saved() }
	r.start()
	r.took(1)
	r.b.Close()
	r.said("shop: one")
	os.WriteFile(filepath.Join(r.home, "chat.json"), []byte(before), 0o600)
	r.start()
	r.read()
	if got := r.hub.pictures(); len(got) != 1 {
		t.Fatalf("handed over %d times", len(got))
	}
}

func TestThePicturesWaitWithWhichTeam(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.album = time.Hour
	r.b.Close()
	r.start()
	r.pair()
	r.tg.Say(inAlbum(photo(jpeg, "where"), "a1"))
	r.tg.Say(inAlbum(photo(png, ""), "a1"))
	n := r.sentCount()
	r.tg.Say(standin.From{Text: "/help"}) // ends the album
	r.tells(n, "Which team?", "Your 2 pictures", "“where”")
	q := r.tg.Sent()[n]
	if got := r.tg.Fetched(); len(got) != 0 {
		t.Fatalf("downloaded before the team is known: %q", got)
	}
	r.b.Close()
	// A part that comes late joins the question.
	r.tg.Say(inAlbum(photo(gif, "late words"), "a1"))
	r.start()
	r.read()
	has(t, r.tap(q, "Books"), "Sent to Books.", "Your 3 pictures")
	if got := r.took(1); got != jpeg+"+"+png+"+"+gif {
		t.Fatalf("got %q", got)
	}
	r.said("books: where\nlate words")

	// The same rules as for words: the name, the pinned team.
	r.tg.Say(photo(jpeg, "shop: here"))
	r.took(2)
	r.said("shop: here")
	r.tg.Say(standin.From{Text: "/team books"})
	r.tg.Say(photo(jpeg, ""))
	r.took(3)
	r.said("books: ")
}

func TestATaskWithAPicture(t *testing.T) {
	r := newRig(t, "Shop")
	r.pair()
	n := r.sentCount()
	r.tg.Say(photo(jpeg, "/task Fix this"))
	r.tells(n, "T-1 is in line for Shop.")
	if got := r.took(1); got != jpeg {
		t.Fatalf("got %q", got)
	}
	for words, answers := range map[string]int{"/task": 1, "/status": 2, "/nonsense": 2} {
		n = r.sentCount()
		r.tg.Say(photo(jpeg, words))
		got := r.sent(n + answers)
		has(t, strings.Join(got[n:], "\n"), "picture")
		r.read()
	}
	if got := r.hub.pictures(); len(got) != 1 || len(r.hub.got()) != 0 {
		t.Fatalf("taken: %q %q", got, r.hub.got())
	}
}

func TestWhatIsNotTakenIsSaidOnThePhone(t *testing.T) {
	r := newRig(t, "Shop")
	r.pair()
	say := func(m standin.From, want ...string) {
		t.Helper()
		n := r.sentCount()
		r.tg.Say(m)
		r.tells(n, want...)
		r.read()
		if got := r.sentCount(); got != n+2 {
			t.Fatalf("%q", r.sent(got)[n:])
		}
	}
	big := photo(jpeg, "big one")
	big.Size = 20<<20 + 1
	say(big, "Nothing was sent", "larger than 20 MB")
	say(file(heic, "from my iPhone"), "Nothing was sent", "HEIC", "as a photo")
	say(file("%PDF-1.7", "the bill"), "Nothing was sent", "not a PNG, JPEG, WebP or GIF picture")
	bill := file("%PDF-1.7", "the big bill")
	bill.Size = 50 << 20
	say(bill, "Nothing was sent", "a file is larger than 20 MB")
	for kind, name := range map[string]string{"voice": "a voice message", "video": "a video", "video_note": "a video message",
		"audio": "an audio file", "sticker": "a sticker", "animation": "an animation"} {
		say(standin.From{Kind: kind, File: []byte("x"), Text: "hear this"}, "Nothing was sent", name+" is not taken")
	}
	r.said()

	// A download that keeps failing is given up after three tries.
	for range 3 {
		r.tg.Fail("download", 500)
	}
	say(photo(jpeg, "never"), "Nothing was sent", "could not be downloaded")
	r.said()
	// An unreachable Telegram is waited out, and so is one that asks to.
	r.tg.Fail("getFile", 0)
	r.tg.Fail("getFile", 429)
	r.tg.Fail("download", 500)
	r.tg.Fail("download", 500)
	r.tg.Say(photo(jpeg, "at last"))
	r.took(1)
	r.said("shop: at last")

	// The good ones of several go, and the rest is named.
	n := r.sentCount()
	r.tg.Say(inAlbum(photo(png, "some"), "a1"))
	r.tg.Say(inAlbum(standin.From{Kind: "video", File: []byte("x")}, "a1"))
	r.tg.Say(inAlbum(file("%PDF-1.7", ""), "a1"))
	if got := r.took(2); got != png {
		t.Fatalf("got %q", got)
	}
	got := r.sent(n + 2)[n:]
	has(t, strings.Join(got, "\n"), "Left out", "a video", "not a PNG")
	r.said("shop: some")

	// A Lead that cannot see them.
	r.hub.blind = true
	say2 := r.sentCount()
	r.tg.Say(photo(jpeg, "see?"))
	r.tells(say2, "takes no images", "cannot see")
}

func TestAPictureAsAReplyToACard(t *testing.T) {
	r := newRig(t, "Shop")
	r.pair()
	r.hub.raise(chat.Card{Team: "shop", TeamName: "Shop", ID: "D-1", Item: "T-1", Question: "Which colour?", Words: true})
	card := r.card("Which colour?")
	n := r.sentCount()
	m := photo(jpeg, "")
	m.ReplyTo = card.ID
	r.tg.Say(m)
	r.tells(n, "still open", "did not go along")
	r.read()
	if a := r.hub.answers(); len(a) != 0 {
		t.Fatalf("answered: %q", a)
	}
	n = r.sentCount()
	m = photo(jpeg, "Green")
	m.ReplyTo = card.ID
	r.tg.Say(m)
	r.tells(n, "did not go along")
	waitFor(t, "the answer", func() bool { return len(r.hub.answers()) == 1 })
	if a := r.hub.answers()[0]; !strings.Contains(a, "Green") {
		t.Fatalf("answered: %q", a)
	}
	// A settled card takes neither, and is not called open.
	r.hub.raise(chat.Card{Team: "shop", TeamName: "Shop", ID: "D-2", Item: "T-2", Question: "Which size?", Words: true})
	card = r.card("Which size?")
	r.hub.close("D-2", "Closed, not answered: the task was stopped.")
	r.shows(card.ID, "Closed, not answered")
	for _, words := range []string{"", "Blue"} {
		n = r.sentCount()
		m = photo(jpeg, words)
		m.ReplyTo = card.ID
		r.tg.Say(m)
		r.tells(n, "did not go along", "Nothing was changed. Closed, not answered")
		r.read()
		// One reply, then /help's: nothing calls it open or answered.
		if got := r.sent(n + 2)[n:]; len(got) != 2 || strings.Contains(got[0], "still open") || strings.Contains(got[0], "are the answer") {
			t.Fatalf("%q", got)
		}
	}
	if a := r.hub.answers(); len(a) != 1 {
		t.Fatalf("answered: %q", a)
	}
	if got := r.tg.Fetched(); len(got) != 0 {
		t.Fatalf("downloaded: %q", got)
	}
}

func TestOnlyThePairedPhonesPicturesAreDownloaded(t *testing.T) {
	r := newRig(t, "Shop")
	r.code()
	code := r.b.Status().Code
	r.tg.Say(photo(jpeg, "before pairing"))
	r.sent(1)
	r.tg.Say(standin.From{Text: code})
	r.sent(2)
	stranger := photo(jpeg, "a stranger")
	stranger.User = 7
	group := photo(jpeg, "a group")
	group.Group, group.Chat = true, -5
	r.tg.Say(stranger)
	r.tg.Say(group)
	r.tg.Say(inAlbum(stranger, "a1"))
	r.read()
	if got := r.tg.Fetched(); len(got) != 0 || strings.Contains(r.saved(), "file_id") || len(r.hub.got()) != 0 {
		t.Fatalf("downloaded %q, saved %s", got, r.saved())
	}
}

func TestAFailedDownloadNamesNoToken(t *testing.T) {
	r := newRig(t, "Shop")
	r.pair()
	for _, status := range []int{0, 500, 500, 500} {
		r.tg.Fail("download", status)
	}
	r.tg.Say(photo(jpeg, "x"))
	waitFor(t, "the answer", func() bool { return strings.Contains(r.last().Text, "could not be downloaded") })
	r.mu.Lock()
	said := strings.Join(r.logs, "\n")
	r.mu.Unlock()
	for _, s := range r.tg.Sent() {
		said += s.Text
	}
	said += r.b.Status().Problem
	// The bridge has given that one up, so these failures are all ours.
	bot := telegram.New(r.url)
	for _, status := range []int{302, 401, 404, 500} {
		r.tg.Fail("download", status)
		_, err := bot.Download(context.Background(), token, r.tg.Fetched()[0], 100)
		if err == nil {
			t.Fatalf("status %d: no error", status)
		}
		said += err.Error()
	}
	r.tg.Recover()
	_, gone := telegram.New("http://127.0.0.1:1").Download(context.Background(), token, "file1", 100)
	if !errors.Is(gone, chat.ErrUnreachable) {
		t.Fatalf("no network: %v", gone)
	}
	said += gone.Error()
	_, err := bot.Download(context.Background(), token, r.tg.Fetched()[0], 1)
	if !errors.Is(err, chat.ErrTooBig) {
		t.Fatalf("over the limit: %v", err)
	}
	said += err.Error()
	_, secret, _ := strings.Cut(token, ":")
	if strings.Contains(said, secret) {
		t.Fatalf("the token: %s", said)
	}
}

func TestUnpairingDropsAPictureThatWaits(t *testing.T) {
	r := newRig(t, "Shop")
	r.pair()
	r.tg.Fail("download", standin.Hang)
	r.tg.Say(photo(jpeg, "gone"))
	waitFor(t, "the download", func() bool { return r.tg.Failing("download") == 0 })
	if err := r.b.Unpair(); err != nil {
		t.Fatal(err)
	}
	r.said()
	r.tg.Say(standin.From{Text: r.newCode()})
	r.read()
	r.said()
}

func (r *rig) newCode() string {
	r.t.Helper()
	if err := r.b.NewCode(); err != nil {
		r.t.Fatal(err)
	}
	return r.b.Status().Code
}

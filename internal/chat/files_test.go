package chat_test

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram"
	"rigroll/internal/chat/telegram/standin"
)

// fileStub is the files the teams' Leads showed.
type fileStub struct {
	files map[string][]chat.File // by team id
	disk  map[string][]byte      // by path; a path not here is gone
	// hook runs, with mu held, before the replies and the open cards are
	// read.
	hook func(what string)
}

func (s *hubStub) Files(team string) []chat.File {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.files[team])
}

func (s *hubStub) FileSent(team, ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[team] = slices.DeleteFunc(s.files[team], func(f chat.File) bool { return f.Ref == ref })
	return nil
}

func (s *hubStub) ReadFile(team, path string, limit int) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.disk[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return data[:min(len(data), limit+1)], nil
}

// show is a Lead's send_file: nil data is a file that is gone.
func (s *hubStub) show(team, ref, path, caption string, data []byte) {
	s.mu.Lock()
	if s.files == nil {
		s.files, s.disk = map[string][]chat.File{}, map[string][]byte{}
	}
	if data != nil {
		s.disk[path] = data
	}
	s.files[team] = append(s.files[team], chat.File{Ref: ref, Path: path, Caption: caption})
	s.mu.Unlock()
	s.Changed()
}

func (s *hubStub) waiting(team string) int { return len(s.Files(team)) }

func (s *hubStub) before(what string) {
	if s.hook != nil {
		s.hook(what)
	}
}

// files are the files the phone got, as "method name".
func (r *rig) files() (out []string) {
	for _, m := range r.tg.Sent() {
		if m.File != "" {
			out = append(out, m.Method+" "+m.File)
		}
	}
	return out
}

// last waits for a message with these words, and gives it.
func (r *rig) message(want string) string {
	r.t.Helper()
	var got string
	waitFor(r.t, want, func() bool {
		for _, m := range r.tg.Sent() {
			if strings.Contains(m.Text, want) {
				got = m.Text
				return true
			}
		}
		return false
	})
	return got
}

func TestALeadsFileGoesToThePhoneOnce(t *testing.T) {
	r := newRig(t, "Alpha", "Beta")
	r.pair()
	r.hub.show("alpha", "FILE-1", "/p/plan.md", "The swarm design", []byte("the design"))
	r.hub.show("beta", "FILE-1", "/q/shot.PNG", "", []byte("png bytes"))
	waitFor(t, "both files", func() bool { return len(r.files()) == 2 })
	got := r.tg.Sent()[1:]
	if got[0].Method != "sendDocument" || got[0].File != "plan.md" || string(got[0].Data) != "the design" || got[0].Text != "Alpha:\nThe swarm design" {
		t.Fatalf("the document: %+v", got[0])
	}
	if got[1].Method != "sendPhoto" || got[1].Text != "Beta:\nshot.PNG" {
		t.Fatalf("the picture: %+v", got[1])
	}

	// A team that still holds the file, as after a stop before it forgot it,
	// does not send it again, and nor does a restart.
	r.b.Close()
	r.hub.show("alpha", "FILE-1", "/p/plan.md", "The swarm design", nil)
	r.start()
	waitFor(t, "the file to be forgotten", func() bool { return r.hub.waiting("alpha") == 0 })
	r.read()
	if got := r.files(); len(got) != 2 {
		t.Fatalf("sent again: %v", got)
	}

	// Lined up and not sent: a restart sends it, once.
	r.tg.Fail("sendDocument", 429)
	r.hub.show("alpha", "FILE-2", "/p/notes.md", "", []byte("notes"))
	waitFor(t, "the file to be lined up", func() bool { return r.hub.waiting("alpha") == 0 })
	r.b.Close()
	r.tg.Recover()
	r.start()
	waitFor(t, "the file after the restart", func() bool { return len(r.files()) == 3 })
	r.read()
	if got := r.files(); len(got) != 3 || got[2] != "sendDocument notes.md" {
		t.Fatalf("after the restart: %v", got)
	}
}

func TestAPictureThatIsNoPhotoGoesAsAFile(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.tg.Fail("sendPhoto", 400)
	r.hub.show("alpha", "FILE-1", "/p/tall.jpg", strings.Repeat("😀", 700), []byte("jpg"))
	waitFor(t, "the file", func() bool { return len(r.files()) == 1 })
	if got := r.files(); got[0] != "sendDocument tall.jpg" {
		t.Fatalf("a refused photo: %v", got)
	}
	caption := r.tg.Sent()[1].Text
	if n := len(utf16.Encode([]rune(caption))); n > 1024 || n < 900 || !strings.HasSuffix(caption, "…") {
		t.Fatalf("a long caption has %d units", n)
	}
	// Over 10 MB it is no photo at all.
	r.hub.show("alpha", "FILE-2", "/p/huge.webp", "", make([]byte, 10<<20+1))
	waitFor(t, "the large picture", func() bool { return len(r.files()) == 2 })
	if got := r.files(); got[1] != "sendDocument huge.webp" {
		t.Fatalf("a large picture: %v", got)
	}
}

func TestAFileArrivesBeforeWhatTheLeadWroteAfterIt(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.tg.Say(standin.From{Text: "the design, please"})
	r.read()
	texts := func() (out []string) {
		for _, m := range r.tg.Sent() {
			out = append(out, m.Text)
		}
		return out
	}

	// The Lead shows a file and answers while the bridge is between reading
	// the files and the answers.
	n := len(texts())
	r.hub.mu.Lock()
	ref := r.hub.refs[0]
	r.hub.hook = func(what string) {
		if what == "replies" {
			r.hub.hook = nil
			r.hub.disk = map[string][]byte{"/p/plan.md": []byte("x")}
			r.hub.files = map[string][]chat.File{"alpha": {{Ref: "FILE-1", Path: "/p/plan.md"}}}
			r.hub.replies["alpha"] = []chat.Reply{{Ref: ref, Text: "The design is the file I just sent."}}
		}
	}
	r.hub.mu.Unlock()
	r.hub.Changed()
	waitFor(t, "the file and the answer", func() bool { return len(texts()) == n+2 })
	if got := texts()[n:]; got[0] != "Alpha:\nplan.md" || got[1] != "The design is the file I just sent." {
		t.Fatalf("the order: %q", got)
	}

	// The same for a card.
	n = len(texts())
	r.hub.mu.Lock()
	r.hub.hook = func(what string) {
		if what == "cards" {
			r.hub.hook = nil
			r.hub.files["alpha"] = []chat.File{{Ref: "FILE-2", Path: "/p/plan.md", Caption: "second"}}
			r.hub.cards = []chat.Card{{Team: "alpha", ID: "D-1", Item: "T-1", TeamName: "Alpha", Kind: "Question", Question: "Is that right?"}}
		}
	}
	r.hub.mu.Unlock()
	r.hub.Changed()
	waitFor(t, "the file and the card", func() bool { return len(texts()) == n+2 })
	if got := texts()[n:]; got[0] != "Alpha:\nsecond" || !strings.Contains(got[1], "Is that right?") {
		t.Fatalf("the order: %q", got)
	}
}

func TestAFileThatDoesNotComeBecomesALine(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	const onPage = ". It is on the page."
	check := func(ref, path string, data []byte, why string) {
		t.Helper()
		r.hub.show("alpha", ref, path, "", data)
		want := "Alpha: " + strings.TrimPrefix(path, "/p/") + " did not come to your phone: " + why
		if got := r.message(want); got != want+onPage {
			t.Fatalf("the line: %q", got)
		}
	}
	check("FILE-1", "/p/big.zip", make([]byte, 50<<20+1), "it is larger than 50 MB")
	check("FILE-2", "/p/empty.txt", []byte{}, "it is empty")
	check("FILE-3", "/p/gone.txt", nil, "it was moved or removed, or cannot be read")
	r.tg.Fail("sendDocument", 400)
	check("FILE-4", "/p/refused.txt", []byte("x"), "Telegram did not accept it")
	r.tg.Fail("sendDocument", 413)
	check("FILE-5", "/p/large.txt", []byte("x"), "it is too large for Telegram")
	for range 3 {
		r.tg.Fail("sendDocument", 500)
	}
	check("FILE-6", "/p/broken.txt", []byte("x"), "Telegram did not take it in 3 tries")
	if got := r.files(); len(got) != 0 {
		t.Fatalf("files: %v", got)
	}
	if p := r.b.Status().Problem; p != "" {
		t.Fatalf("the page shows %q", p)
	}
	// What comes after goes on.
	r.read()
}

func TestAnUploadThatHangsIsGivenUp(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.b.Close()
	b, err := chat.New(chat.Options{Home: r.home, Service: telegram.New(r.url), Teams: r.hub, Retry: time.Millisecond,
		Upload: 50 * time.Millisecond, Log: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	b.Start()
	t.Cleanup(b.Close)
	r.b = b
	for range 3 {
		r.tg.Fail("sendDocument", standin.Hang)
	}
	r.hub.show("alpha", "FILE-1", "/p/slow.bin", "", []byte("x"))
	r.message("slow.bin did not come to your phone: Telegram did not take it in 3 tries.")
	r.read()
}

func TestANetworkThatIsDownDoesNotGiveAFileUp(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	for range 8 {
		r.tg.Fail("sendDocument", 0)
		r.tg.Fail("getMe", 0)
	}
	r.hub.show("alpha", "FILE-1", "/p/plan.md", "", []byte("x"))
	waitFor(t, "the file once the network is back", func() bool { return len(r.files()) == 1 })
}

func TestAPressIsAnsweredWhileAFileUploads(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.hub.mu.Lock()
	r.hub.cards = []chat.Card{{Team: "alpha", ID: "D-1", Item: "T-1", TeamName: "Alpha", Kind: "Question", Question: "Go on?"}}
	r.hub.mu.Unlock()
	r.hub.Changed()
	r.sent(2)
	r.tg.Fail("sendDocument", standin.Hang)
	r.hub.show("alpha", "FILE-1", "/p/slow.bin", "", []byte("x"))
	waitFor(t, "the upload to begin", func() bool { return r.tg.Failing("sendDocument") == 0 })
	r.tg.Press(standin.From{}, r.tg.Sent()[1].ID, "yes")
	waitFor(t, "the press to be answered", func() bool { return len(r.tg.Acks()) == 1 })

	// Unpairing cuts the upload, so that the next phone is not held back.
	if err := r.b.Unpair(); err != nil {
		t.Fatal(err)
	}
	if err := r.b.NewCode(); err != nil {
		t.Fatal(err)
	}
	r.tg.Say(standin.From{Text: "/start " + r.b.Status().Code})
	waitFor(t, "the pairing's answer", func() bool {
		n := 0
		for _, m := range r.tg.Sent() {
			if strings.HasPrefix(m.Text, "This phone is paired") {
				n++
			}
		}
		return n == 2
	})
}

func TestNoFileGoesWithoutAPairedPhone(t *testing.T) {
	r := newRig(t, "Alpha")
	if n := r.b.FileLimit(); n != 0 {
		t.Fatalf("the limit with no phone: %d", n)
	}
	r.hub.show("alpha", "FILE-1", "/p/early.md", "", []byte("x"))
	waitFor(t, "the file to be dropped", func() bool { return r.hub.waiting("alpha") == 0 })
	r.pair()
	if n := r.b.FileLimit(); n != 50<<20 {
		t.Fatalf("the limit: %d", n)
	}
	r.read()
	if got := r.files(); len(got) != 0 {
		t.Fatalf("files: %v", got)
	}
}

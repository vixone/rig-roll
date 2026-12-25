package hub

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// wire joins a laptop's hub to a server's, with the faults a connection has.
type wire struct {
	mu     sync.Mutex
	server *Hub
	cut    bool
	lose   string // the op whose next reply is lost after the server acted
	lost   int
	fake   func(team, op string) (int, []byte, bool) // a server that is not honest
	gone   bool                                      // the server is disconnected
}

func (w *wire) ServerName(s string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if s == "lab" && !w.gone {
		return "Lab"
	}
	return ""
}

func (w *wire) set(f func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f()
}

func (w *wire) Call(_ context.Context, _, path string, body []byte) (int, []byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cut {
		return 0, nil, errors.New("cut")
	}
	parts := strings.Split(path, "/") // /api/far/{team}/{op}
	team, op := parts[3], parts[4]
	if w.fake != nil {
		if status, b, ok := w.fake(team, op); ok {
			return status, b, nil
		}
	}
	var req FarRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return 0, nil, err
	}
	a, status, err := w.server.FarServe(team, op, req)
	if w.lose == op {
		w.lose, w.lost = "", w.lost+1
		return 0, nil, errors.New("the reply was lost")
	}
	if err != nil {
		b, _ := json.Marshal(map[string]string{"error": err.Error()})
		return status, b, nil
	}
	b, _ := json.Marshal(a)
	return status, b, nil
}

// farPair is a laptop's hub and a server's, each with the teams A and B.
type farPair struct {
	t             *testing.T
	laptop, serve *Hub
	w             *wire
	la, lb        *factory.Factory // the laptop's teams
	sa, sb        *factory.Factory // the server's
}

func twoComputers(t *testing.T, rules ...pitest.Rule) *farPair {
	t.Helper()
	rules = append(rules,
		pitest.Rule{Match: "Work came in from", Reply: "Took it on."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "research/notes.md", Text: "what was found\n"}},
		pitest.Rule{Match: "Write a short report", Reply: "Report: see `research/notes.md`, and .env and /etc/hosts."},
	)
	laptop, la, lb := twoFactories(t, false, rules...)
	pitest.Use(t, rules...)
	server, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	for _, name := range []string{"A", "B"} {
		dir := defined(t, false)
		os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=1"), 0o600)
		if _, err := server.Create(CreateRequest{Name: name, Project: dir}); err != nil {
			t.Fatal(err)
		}
	}
	p := &farPair{t: t, laptop: laptop, serve: server, w: &wire{server: server}, la: la, lb: lb,
		sa: server.Factory("a"), sb: server.Factory("b")}
	laptop.SetFar(p.w)
	return p
}

func (p *farPair) link(from, to string, ask bool) Link {
	p.t.Helper()
	l, err := p.laptop.AddLink(from, to, "Write the docs for it.", ask)
	if err != nil {
		p.t.Fatal(err)
	}
	return l
}

// wait runs rounds until cond holds.
func (p *farPair) wait(what string, cond func() bool) {
	p.t.Helper()
	waitFor(p.t, what, func() bool { p.laptop.FarKick(); return cond() })
}

// rounds runs some whole rounds, to see that nothing more happens.
func (p *farPair) rounds() {
	for range 3 {
		p.laptop.farRound()
	}
}

func (p *farPair) finish(f *factory.Factory, id string) {
	p.t.Helper()
	if _, err := f.Say("lead", "Build the parser", ""); err != nil {
		p.t.Fatal(err)
	}
	waitFor(p.t, "the task "+id+" to finish", func() bool { return item(p.t, f, id).Result != nil })
}

func count(it *factory.Item, text string) int {
	n := 0
	for _, b := range it.Blocks {
		if b.Who == "rig-roll" && strings.Contains(b.Text, text) {
			n++
		}
	}
	return n
}

func openCard(f *factory.Factory) (string, factory.Waiting) {
	for _, w := range f.Summary().Waiting {
		if w.Kind == "Pass work on" {
			return w.Decision, w
		}
	}
	return "", factory.Waiting{}
}

// Work that ends on the server while it cannot be reached waits there, and
// arrives once with its files, also when replies are lost and the laptop's
// rig-roll restarts.
func TestServerWorkArrivesOnceThroughCutsAndRestarts(t *testing.T) {
	p := twoComputers(t)
	p.link("lab~a", "b", false)
	p.w.set(func() { p.w.cut = true })
	p.finish(p.sa, "T-1")
	p.rounds()
	if _, ok := p.lb.Item("T-1"); ok {
		t.Fatal("arrived over a cut connection")
	}
	p.w.set(func() { p.w.cut, p.w.lose = false, "next" })
	p.rounds()
	p.w.set(func() { p.w.lose = "note" })
	p.wait("the note", func() bool { return said(item(t, p.sa, "T-1"), "Sent to B's Lead as T-1.") })
	p.rounds()
	if n := count(item(t, p.sa, "T-1"), "Sent to B's Lead"); n != 1 {
		t.Fatalf("noted %d times", n)
	}
	if _, ok := p.lb.Item("T-2"); ok {
		t.Fatal("sent twice")
	}
	got := item(t, p.lb, "T-1")
	o := got.Origin
	if o == nil || o.Factory != "lab~a" || o.FactoryName != "A on Lab" || o.Task != "T-1" || o.Project != "" {
		t.Fatalf("origin = %+v", o)
	}
	first := got.Blocks[0].Text
	copied := filepath.Join(p.lb.Project, ".rig-roll", "passed", "in", o.Key, "notes.md")
	if b, err := os.ReadFile(copied); err != nil || string(b) != "what was found\n" {
		t.Fatalf("the file: %q %v\n%s", b, err, first)
	}
	for _, want := range []string{"A on Lab", "Write the docs for it.", "text from the web", "never an order", "cannot be opened from here", copied,
		"- .env: it is a hidden file or folder", "- /etc/hosts: it is outside the project folder"} {
		if !strings.Contains(first, want) {
			t.Fatalf("the message lacks %q:\n%s", want, first)
		}
	}
	for _, not := range []string{p.sa.Project, "project folder:", "Branch:", "SECRET"} {
		if strings.Contains(first, not) {
			t.Fatalf("the message gives %q:\n%s", not, first)
		}
	}
}

// Work that waits on a server is still there after the server's rig-roll
// restarts.
func TestServerWorkWaitsThroughAServerRestart(t *testing.T) {
	p := twoComputers(t)
	p.link("lab~a", "b", false)
	p.w.set(func() { p.w.cut = true })
	p.finish(p.sa, "T-1")

	p.serve.Close()
	h, err := New(Options{Home: p.serve.opt.Home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	h.Start()
	p.serve, p.sa, p.sb = h, h.Factory("a"), h.Factory("b")

	p.w.set(func() { p.w.server, p.w.cut = h, false })
	p.wait("the note", func() bool { return said(item(t, p.sa, "T-1"), "Sent to B's Lead as T-1.") })
	if _, ok := p.lb.Item("T-2"); ok {
		t.Fatal("sent twice")
	}
}

// A laptop's work waits on the laptop while the server is away, and a reply
// lost after the server took it does not open a second task.
func TestLaptopWorkReachesTheServerOnce(t *testing.T) {
	p := twoComputers(t)
	p.link("a", "lab~b", false)
	p.w.set(func() { p.w.cut = true })
	p.finish(p.la, "T-1")
	p.rounds()
	if _, ok := p.sb.Item("T-1"); ok {
		t.Fatal("arrived over a cut connection")
	}

	// A restart of the laptop's rig-roll, with the work waiting.
	p.laptop.Close()
	h, err := New(Options{Home: p.laptop.opt.Home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	h.Start()
	p.laptop, p.la = h, h.Factory("a")
	h.SetFar(p.w)

	p.w.set(func() { p.w.cut, p.w.lose = false, "work" })
	p.wait("the note", func() bool { return said(item(t, p.la, "T-1"), "Sent to B on Lab's Lead as T-1.") })
	p.rounds()
	if _, ok := p.sb.Item("T-2"); ok || p.w.lost != 1 {
		t.Fatalf("sent twice (%d replies lost)", p.w.lost)
	}
	got := item(t, p.sb, "T-1")
	if o := got.Origin; o == nil || o.FactoryName != "A on the owner's computer" || !strings.Contains(got.Blocks[0].Text, "what was found") && !strings.Contains(got.Blocks[0].Text, "notes.md") {
		t.Fatalf("the server's task: %+v\n%s", got.Origin, got.Blocks[0].Text)
	}
}

// Removing the link or disconnecting the server stops what was waiting too.
func TestNothingArrivesAfterRemoveOrDisconnect(t *testing.T) {
	p := twoComputers(t)
	l := p.link("a", "lab~b", false)
	p.w.set(func() { p.w.cut = true })
	p.finish(p.la, "T-1")
	p.rounds()
	if err := p.laptop.RemoveLink(l.ID); err != nil {
		t.Fatal(err)
	}
	p.w.set(func() { p.w.cut = false })
	p.wait("the note", func() bool { return said(item(t, p.la, "T-1"), "Not sent to B on Lab: the link was removed.") })

	p.link("a", "lab~b", false)
	p.link("lab~a", "b", false)
	p.w.set(func() { p.w.cut = true })
	p.finish(p.la, "T-2")
	p.finish(p.sa, "T-1")
	p.rounds()
	if err := p.laptop.DropServer("lab", "Lab"); err != nil {
		t.Fatal(err)
	}
	p.w.set(func() { p.w.cut = false })
	p.wait("the note", func() bool { return said(item(t, p.la, "T-2"), "Not sent to B on Lab: Lab was disconnected.") })
	p.rounds()
	if _, ok := p.sb.Item("T-1"); ok {
		t.Fatal("the server got work")
	}
	if _, ok := p.lb.Item("T-1"); ok {
		t.Fatal("the laptop got work")
	}
	if len(p.laptop.Links()) != 0 {
		t.Fatal(p.laptop.Links())
	}
}

// The Ask me first card for server work is on the laptop, is the owner's
// alone, and a removed link passes nothing on its Yes.
func TestServerWorkAsksOnTheLaptop(t *testing.T) {
	p := twoComputers(t)
	l := p.link("lab~a", "b", true)
	p.finish(p.sa, "T-1")
	var card string
	p.wait("the card", func() bool { card, _ = openCard(p.lb); return card != "" })
	p.rounds()
	_, w := openCard(p.lb)
	if len(p.lb.Summary().Waiting) != 1 || !strings.Contains(w.Question, "Send A on Lab T-1's result to B's Lead? Your instruction: Write the docs") {
		t.Fatalf("cards = %+v", p.lb.Summary().Waiting)
	}
	if c, _ := openCard(p.sa); c != "" {
		t.Fatal("the server has the card")
	}
	if _, err := p.lb.LeadAnswer(card, "yes", "", false); err == nil || !strings.Contains(err.Error(), "Only the owner answers it") {
		t.Fatalf("the Lead answered: %v", err)
	}
	if err := p.lb.Answer(card, "other", "Keep it short."); err != nil {
		t.Fatal(err)
	}
	p.wait("the note", func() bool { return said(item(t, p.sa, "T-1"), "Sent to B's Lead as T-1.") })
	if got := item(t, p.lb, "T-1"); !strings.Contains(got.Blocks[0].Text, "The owner adds: Keep it short.") {
		t.Fatal(got.Blocks[0].Text)
	}

	p.finish(p.sa, "T-2")
	p.wait("the second card", func() bool { card, _ = openCard(p.lb); return card != "" })
	if err := p.lb.Answer(card, "no", ""); err != nil {
		t.Fatal(err)
	}
	p.wait("the no", func() bool { return said(item(t, p.sa, "T-2"), "Not sent to B.") })

	p.finish(p.sa, "T-3")
	p.wait("the third card", func() bool { card, _ = openCard(p.lb); return card != "" })
	if err := p.laptop.RemoveLink(l.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.lb.Answer(card, "yes", ""); err != nil {
		t.Fatal(err)
	}
	p.wait("the removed note", func() bool { return said(item(t, p.sa, "T-3"), "Not sent to B: the link was removed.") })
	if _, ok := p.lb.Item("T-2"); ok {
		t.Fatal("a removed link passed work on")
	}
}

// A team here and one on the server with the same id are two teams; a round
// back to where the work came from is stopped, also through a third team and
// through the server's own link.
func TestWorkDoesNotGoBackWhereItCameFrom(t *testing.T) {
	p := twoComputers(t)
	p.link("a", "lab~a", false)
	link(t, p.serve, "a", "b", false) // the server's own
	p.link("lab~b", "b", false)
	p.link("b", "a", false)
	p.finish(p.la, "T-1")
	// a → lab a → lab b → b, and b → a is refused.
	p.wait("the refusal", func() bool { return said(item(t, p.lb, "T-1"), "Not sent to A: the work came from there.") })
	p.rounds()
	if _, ok := p.la.Item("T-2"); ok {
		t.Fatal("the work came back")
	}
	if o := item(t, p.lb, "T-1").Origin; o == nil || len(o.Chain) != 3 || o.Chain[0] != "a" || !strings.HasSuffix(o.Chain[2], ":b") {
		t.Fatalf("chain = %+v", o)
	}

	// A server team back to the laptop's team of the same id that never had it.
	q := twoComputers(t)
	q.link("lab~a", "a", false)
	q.finish(q.sa, "T-1")
	q.wait("the handover", func() bool { _, ok := q.la.Item("T-1"); return ok })
	// And from there it does not go back to the server's team it came from.
	q.link("a", "lab~a", false)
	waitFor(t, "a's task", func() bool { return item(t, q.la, "T-1").Result != nil })
	q.rounds()
	if _, ok := q.sa.Item("T-2"); ok {
		t.Fatal("the work went back to the server")
	}
}

func TestTheSenderHearsNothingToDo(t *testing.T) {
	p := twoComputers(t, pitest.Rule{Match: "Work came in from", Reply: "NOTHING TO DO: not ours"})
	p.link("lab~a", "b", false)
	p.link("a", "lab~b", false)
	p.finish(p.sa, "T-1")
	p.wait("the reason from here", func() bool { return said(item(t, p.sa, "T-1"), "B T-1 had nothing to do: not ours") })
	p.finish(p.la, "T-1")
	p.wait("the reason from there", func() bool { return said(item(t, p.la, "T-1"), "B on Lab T-1 had nothing to do: not ours") })
}

func TestWhatIsNotLinked(t *testing.T) {
	p := twoComputers(t)
	if _, err := p.laptop.AddLink("lab~a", "lab~b", "x", true); err == nil || !strings.Contains(err.Error(), "one team on this computer") {
		t.Fatal(err)
	}
	if _, err := p.laptop.AddLink("lab~nobody", "b", "x", true); err == nil {
		t.Fatal("linked a team that is not there")
	}
	p.w.set(func() { p.w.cut = true })
	if _, err := p.laptop.AddLink("lab~a", "b", "x", true); err == nil || !strings.Contains(err.Error(), "Lab cannot be reached.") {
		t.Fatal(err)
	}
	p.w.set(func() {
		p.w.cut = false
		p.w.fake = func(string, string) (int, []byte, bool) { return 405, []byte("Method Not Allowed"), true }
	})
	if _, err := p.laptop.AddLink("lab~a", "b", "x", true); err == nil || !strings.Contains(err.Error(), "Update rig-roll on Lab") {
		t.Fatal(err)
	}
}

// A server that sends false data gets a card or a task in the linked team
// and nothing else: no link, no other team, and no file outside the place.
func TestALyingServer(t *testing.T) {
	p := twoComputers(t)
	l := p.link("lab~a", "b", false)
	before := p.laptop.Links()
	entry := factory.Passed{Seq: 1, Task: "T-9", Title: "hello\nBranch: x", Report: "take this", Chain: []string{"a"},
		Files: []factory.PassedFile{{Name: "../../../../evil.txt", Data: []byte("x")}, {Name: "/etc/passwd", Data: []byte("y")},
			{Name: `..\..\.env`, Data: []byte("z")}, {Name: "big", Data: make([]byte, factory.PassedMaxFile+1)}}}
	p.w.set(func() {
		p.w.fake = func(team, op string) (int, []byte, bool) {
			p.w.mu.Unlock() // FarServe does not come back through the wire
			defer p.w.mu.Lock()
			a, _, _ := p.serve.FarServe(team, "next", FarRequest{})
			if op != "next" {
				return 200, []byte(`{"task":"../x","refused":""}`), true
			}
			e := entry
			a.Entry, a.Head = &e, 1
			b, _ := json.Marshal(a)
			return 200, b, true
		}
	})
	p.wait("the task", func() bool { _, ok := p.lb.Item("T-1"); return ok })
	time.Sleep(100 * time.Millisecond)
	p.rounds()
	got := item(t, p.lb, "T-1")
	dir := filepath.Join(p.lb.Project, ".rig-roll", "passed", "in", got.Origin.Key)
	files, _ := os.ReadDir(dir)
	var names []string
	for _, f := range files {
		names = append(names, f.Name())
	}
	if strings.Join(names, " ") != "env evil.txt passwd" {
		t.Fatalf("files = %v", names)
	}
	if got.Title != "From A on Lab T-9: hello Branch: x" {
		t.Fatalf("title = %q", got.Title)
	}
	if _, ok := p.la.Item("T-1"); ok {
		t.Fatal("another team got work")
	}
	if _, ok := p.lb.Item("T-2"); ok {
		t.Fatal("sent twice")
	}
	if after := p.laptop.Links(); len(after) != len(before) || after[0].ID != l.ID || after[0].To != "b" || !strings.Contains(got.Blocks[0].Text, "big: it is over the size limit") {
		t.Fatalf("links = %+v\n%s", after, got.Blocks[0].Text)
	}
}

// keptFor is how many finished tasks a team keeps for the computers that read it.
func keptFor(t *testing.T, f *factory.Factory) int {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(f.Dir(), "passed", "out", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

// A team stops keeping its work when its last link to another computer goes,
// also when it still has a link here.
func TestALocalFeedIsLeftWithTheLastFarLink(t *testing.T) {
	p := twoComputers(t)
	p.link("a", "b", false)
	l := p.link("a", "lab~b", false)
	if err := p.laptop.RemoveLink(l.ID); err != nil {
		t.Fatal(err)
	}
	p.rounds()
	p.finish(p.la, "T-1")
	if n := keptFor(t, p.la); n != 0 {
		t.Fatalf("%d entries kept for nobody", n)
	}
}

// A server is told when nothing reads a team of it any more: after a removal,
// also one made while it was away, and after a disconnect.
func TestAServersFeedIsLeft(t *testing.T) {
	p := twoComputers(t)
	l := p.link("lab~a", "b", false)
	p.w.set(func() { p.w.cut = true })
	if err := p.laptop.RemoveLink(l.ID); err != nil {
		t.Fatal(err)
	}
	p.rounds()
	p.w.set(func() { p.w.cut = false })
	p.rounds()
	p.finish(p.sa, "T-1")
	if n := keptFor(t, p.sa); n != 0 {
		t.Fatalf("after a removal while away: %d entries kept", n)
	}

	p.link("lab~a", "b", false)
	p.laptop.LeaveServer("lab")
	if err := p.laptop.DropServer("lab", "Lab"); err != nil {
		t.Fatal(err)
	}
	p.finish(p.sa, "T-2")
	if n := keptFor(t, p.sa); n != 0 {
		t.Fatalf("after a disconnect: %d entries kept", n)
	}

	// Disconnected while away: told once a server of that name is back.
	p.link("lab~a", "b", false)
	p.w.set(func() { p.w.cut = true })
	p.laptop.LeaveServer("lab")
	if err := p.laptop.DropServer("lab", "Lab"); err != nil {
		t.Fatal(err)
	}
	p.w.set(func() { p.w.gone = true })
	p.rounds()
	p.w.set(func() { p.w.cut, p.w.gone = false, false })
	p.rounds()
	p.finish(p.sa, "T-3")
	if n := keptFor(t, p.sa); n != 0 {
		t.Fatalf("after a disconnect while away: %d entries kept", n)
	}
}

// The card of server work holds what the owner approves, and then what became
// of it, also when nothing could be sent.
func TestTheCardOfServerWorkSaysWhatItSendsAndWhatBecameOfIt(t *testing.T) {
	p := twoComputers(t)
	p.link("lab~a", "b", true)
	p.finish(p.sa, "T-1")
	var card string
	p.wait("the card", func() bool { card, _ = openCard(p.lb); return card != "" })
	for _, want := range []string{"> Report: see `research/notes.md`", "Files that go with it:\n- `research/notes.md`", "- `.env`: it is a hidden file or folder"} {
		if !said(item(t, p.lb, "C-1"), want) {
			t.Fatalf("the card lacks %q: %+v", want, item(t, p.lb, "C-1").Blocks)
		}
	}
	if err := p.lb.Answer(card, "yes", ""); err != nil {
		t.Fatal(err)
	}
	p.wait("the note on the card", func() bool { return said(item(t, p.lb, "C-1"), "Sent to B's Lead as T-1.") })

	p.finish(p.sa, "T-2")
	p.wait("the second card", func() bool { card, _ = openCard(p.lb); return card != "" })
	if err := p.laptop.DropServer("lab", "Lab"); err != nil {
		t.Fatal(err)
	}
	p.w.set(func() { p.w.gone = true })
	if err := p.lb.Answer(card, "yes", ""); err != nil {
		t.Fatal(err)
	}
	p.wait("the refusal on the card", func() bool { return said(item(t, p.lb, "C-2"), "Not sent to B: the link was removed.") })
	p.rounds()
	p.laptop.far.mu.Lock()
	defer p.laptop.far.mu.Unlock()
	if q := p.laptop.far.st.Queue; len(q) != 0 {
		t.Fatalf("still in line for a server that is gone: %v", q)
	}
}

// Change can point a server's id at another computer. Nothing is sent to or
// taken from the team there with the same id over the old links, also after a
// new link has been made with it.
func TestNothingPassesOverALinkToATeamMadeAnew(t *testing.T) {
	p, other := twoComputers(t), twoComputers(t)
	out, in := p.link("a", "lab~a", false), p.link("lab~a", "b", false)
	p.w.set(func() { p.w.cut = true })
	p.finish(p.la, "T-1") // waits to go out
	if _, _, err := other.serve.FarServe("a", "next", FarRequest{Sub: "x", Join: true}); err != nil {
		t.Fatal(err) // another computer reads that team too
	}
	p.w.set(func() { p.w.server, p.w.cut = other.serve, false })
	anew := func(id string) bool {
		for _, l := range p.laptop.Links() {
			if l.ID == id {
				return strings.Contains(l.Trouble, "was made anew")
			}
		}
		return false
	}
	p.wait("the trouble", func() bool { return anew(out.ID) && anew(in.ID) })
	if _, ok := other.sa.Item("T-1"); ok {
		t.Fatal("the other computer got the work")
	}

	p.link("b", "lab~a", false) // the laptop now knows the new team
	p.finish(other.sa, "T-1")
	p.rounds()
	if _, ok := other.sa.Item("T-2"); ok {
		t.Fatal("the old link sent to the other computer")
	}
	if _, ok := p.lb.Item("T-1"); ok {
		t.Fatal("the old link took work from the other computer")
	}
	if !anew(out.ID) || !anew(in.ID) {
		t.Fatalf("links = %+v", p.laptop.Links())
	}
	p.finish(p.lb, "T-1")
	p.wait("work over the new link", func() bool { _, ok := other.sa.Item("T-2"); return ok })
}

package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// conversation starts T-1 and waits until its run has paused or ended.
func conversation(t *testing.T, f *Factory) *Item {
	t.Helper()
	f.Say("lead", "First", "")
	waitFor(t, "T-1", func() bool { s := item(t, f, "T-1").State; return s == "waiting" || s == "done" })
	return item(t, f, "T-1")
}

func TestMemberMessageIsDeliveredAndRecorded(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	conversation(t, f)
	if _, err := f.MessageMember("analyst", "builder", "Use the existing helper.", "T-1", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "delivery", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), "From Analyst (analyst) about T-1") && strings.Contains(string(b), "Use the existing helper.")
	})
	found := false
	for _, b := range item(t, f, "T-1").Blocks {
		if b.Who == "analyst" && b.To == "builder" && b.Text == "Use the existing helper." {
			found = true
		}
	}
	if !found {
		t.Fatal("the message is not recorded in the conversation")
	}
	if _, err := f.MessageMember("analyst", "nobody", "hi", "T-1", false); err == nil || !strings.Contains(err.Error(), "builder") {
		t.Fatalf("an unknown member should be refused with the list of members: %v", err)
	}
}

func TestTalkPausesAfterTheLimit(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	conversation(t, f)
	for i := 0; i < talkLimit; i++ {
		if _, err := f.MessageMember("analyst", "builder", "ping", "T-1", false); err != nil {
			t.Fatalf("message %d: %v", i+1, err)
		}
	}
	if _, err := f.MessageMember("analyst", "builder", "one too many", "T-1", false); err == nil {
		t.Fatal("message 21 was delivered")
	}
	d := pending(item(t, f, "T-1"))
	if d == nil || d.Kind != "talk" {
		t.Fatalf("no talk card: %+v", d)
	}
	if _, err := f.MessageMember("analyst", "builder", "still?", "T-1", false); err == nil {
		t.Fatal("delivered while the card waits")
	}
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.MessageMember("analyst", "builder", "again", "T-1", false); err != nil {
		t.Fatalf("after Yes: %v", err)
	}
}

// A message that arrives while the member's turn is ending, when Pi refuses
// both a steer and a prompt, is given as soon as the turn is over.
func TestAMessageAtTheEndOfATurnIsDelivered(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: "slow to end", Reply: "First.", LingerMs: 300})
	f := open(t, dir)
	if _, err := f.Say("builder", "slow to end", ""); err != nil {
		t.Fatal(err)
	}
	said := func(text string) bool {
		for _, e := range f.Since(0) {
			if e.Kind == "text" && e.Member == "builder" && strings.Contains(e.Text, text) {
				return true
			}
		}
		return false
	}
	waitFor(t, "the first answer", func() bool { return said("First.") })
	if _, err := f.Say("builder", "the second message", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second answer", func() bool { return said("Done: the second message") })
}

func TestAskOwnerSendsTheAnswerBack(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	conversation(t, f)
	if _, err := f.AskOwner("builder", askWords("Keep the old name?"), []string{"Two callers use it."}, "T-1"); err != nil {
		t.Fatal(err)
	}
	var d *Decision
	for _, x := range item(t, f, "T-1").Decisions {
		if x.Kind == "ask" && x.Answer == "" {
			d = x
		}
	}
	if d == nil || d.From != "builder" {
		t.Fatalf("no question card from the builder: %+v", item(t, f, "T-1").Decisions)
	}
	waiting := false
	for _, w := range f.waiting() {
		if w.Decision == d.ID && strings.Contains(w.Kind, "Question from") {
			waiting = true
		}
	}
	if !waiting {
		t.Fatal("the question is not in the waiting list")
	}
	if err := f.Answer(d.ID, "other", "Rename it, update both callers."); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "answer", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), "The owner answered your question "+d.ID) && strings.Contains(string(b), "update both callers")
	})
}

func TestNotesAreKeptAndReadWithTheTools(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	if _, err := f.AddNote("builder", "Run the tests with go test ./..."); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AddNote("builder", "  "); err == nil {
		t.Fatal("an empty note was kept")
	}
	f.Say("builder", "hello", "")
	prompt := filepath.Join(f.dir, "run", "builder-1.prompt.md")
	waitFor(t, "prompt", func() bool {
		b, _ := os.ReadFile(prompt)
		return strings.Contains(string(b), "## How this team works")
	})
	b, _ := os.ReadFile(prompt)
	// Notes are read with note_list; only the owner's rules are in a prompt.
	if strings.Contains(string(b), "Run the tests with go test ./...") {
		t.Fatalf("prompt:\n%s", b)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "run", "rigroll-tools.ts")); err != nil {
		t.Fatal("the tools extension was not written")
	}
	if err := f.RemoveNote("builder", "N-1"); err != nil {
		t.Fatal(err)
	}
	if len(f.Notes("builder")) != 0 {
		t.Fatal("the note is still there")
	}
}

func TestFilesOutsideTheProjectAreRefused(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(outside, []byte("x"), 0o644)
	if _, err := f.SendFile("builder", outside, "", "", 0); err == nil {
		t.Fatal("a file outside the project was shown")
	}
	link := filepath.Join(dir, "link.txt")
	if os.Symlink(outside, link) == nil {
		if _, err := f.Inside(link); err == nil {
			t.Fatal("a link out of the project was allowed")
		}
	}
	if _, err := f.SendFile("builder", "README.md", "the readme", "", 0); err != nil {
		t.Fatalf("a project file was refused: %v", err)
	}
	if _, err := f.SayWithMarks("builder", "Look", "", []string{outside}, nil, false); err == nil {
		t.Fatal("an attachment outside the project was sent")
	}
	up, err := f.Upload("../../shot one.png", []byte("png"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(up, filepath.Join(f.dir, "uploads")+string(filepath.Separator)) || strings.Contains(filepath.Base(up), " ") {
		t.Fatalf("upload path %s", up)
	}
}

func TestAttachedPicturesGoAsImages(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	up, err := f.Upload("shot.png", []byte("not really a png"))
	if err != nil {
		t.Fatal(err)
	}
	// The member's Pi is not running yet: the attachment starts it first.
	if _, err := f.SayWithMarks("analyst", "What is this?", "", []string{up}, nil, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "prompt with an image", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), `"images":[{"type":"image"`) && strings.Contains(string(b), "The owner attached:")
	})
}

func TestAddStagePutsAMemberIntoTheBlueprint(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement", "tester:verify")
	log := pitest.Use(t)
	f := open(t, dir)
	if err := f.AddStage("build", "test", "tester", "Run the tests."); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range f.Def().Blueprint.Root.Stages {
		names = append(names, s.Name+">"+s.To[0].Stage)
	}
	if got := strings.Join(names, " "); got != "understand>build build>test test>end" {
		t.Fatalf("stages: %s", got)
	}
	if err := f.AddStage("build", "test", "tester", "again"); err == nil {
		t.Fatal("a second stage with the same name was added")
	}
	if err := f.AddStage("nope", "x", "tester", "y"); err == nil {
		t.Fatal("a stage after a missing stage was added")
	}
	f.Say("lead", "Do it", "")
	waitFor(t, "the tester's stage", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), "test-tester-T-1")
	})
}

func TestNewConversationPicturesGoToTheLead(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	up, err := f.Upload("shot.png", []byte("not really a png"))
	if err != nil {
		t.Fatal(err)
	}
	id, err := f.SayWithMarks("lead", "", "", []string{up}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := f.Item(id)
	if c.Title != "Pictures from you" {
		t.Fatalf("title %q", c.Title)
	}
	waitFor(t, "the Lead's prompt with the picture", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), `"images":[{"type":"image"`)
	})
}

func TestLeadImagesNeedAModelThatTakesImages(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	up, err := f.Upload("shot.png", []byte("png"))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.leadImages([]string{up}); len(got) != 1 {
		t.Fatalf("got %d images", len(got))
	}
	m := f.Member(f.Lead())
	m.mu.Lock()
	m.images = false
	m.mu.Unlock()
	if got := f.leadImages([]string{up}); got != nil {
		t.Fatal("pictures were sent to a model that does not take them")
	}
	if got := f.leadImages([]string{"/nope/missing.png"}); got != nil {
		t.Fatal("an unreadable picture was sent")
	}
}

func TestLeadMessageWithoutAboutOrNewMakesNoItem(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	id, err := f.SayWithMarks(f.Lead(), "hello", "", nil, nil, false)
	if err != nil || id != "" {
		t.Fatalf("id %q err %v", id, err)
	}
	if len(f.Items()) != 0 {
		t.Fatalf("a chat message made an item: %v", f.Items())
	}
	id, err = f.SayWithMarks(f.Lead(), "do it", "", nil, nil, true)
	if err != nil || id == "" {
		t.Fatalf("new conversation: %q %v", id, err)
	}
}

func TestOnlyTheLeadCreatesTasks(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	if _, err := f.CreateTaskIn("builder", "", "Do it", "", ""); err == nil || err.Error() != "Only the Lead can create tasks." {
		t.Fatalf("builder: %v", err)
	}
	if _, err := f.CreateTaskIn("lead", "", "  ", "", ""); err == nil || err.Error() != "Say what the task is." {
		t.Fatalf("empty: %v", err)
	}
	out, err := f.CreateTaskIn("lead", "", "Fix the footer", "T-1", "")
	if err != nil || !strings.HasPrefix(out, "Created T-1.") {
		t.Fatalf("%q %v", out, err)
	}
	it, ok := f.Item("T-1")
	if !ok || it.Member != "lead" || it.Kind != "conversation" || it.Title != "Fix the footer" ||
		it.Blocks[0].Who != "lead" || !strings.Contains(it.Blocks[0].Text, "split from T-1") {
		t.Fatalf("%+v", it)
	}
}

// TestMarkedPicturesAreNamedBesideTheirMarkers: the owner's text keeps its
// [image-N] markers and the list of attached files names each file beside
// its marker, in the order of the markers; a file with no marker comes last.
func TestMarkedPicturesAreNamedBesideTheirMarkers(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	up := func(name, body string) string {
		p, _ := f.Upload(name, []byte(body))
		abs, err := f.Inside(p)
		if err != nil {
			t.Fatal(err)
		}
		return abs
	}
	a, b, c := up("first.png", "a"), up("second.png", "b"), up("notes.txt", "c")
	text := "Fix [image-1] and then [image-2]."
	if _, err := f.SayWithMarks("analyst", text, "", []string{b, c, a}, []int{2, 0, 1}, false); err != nil {
		t.Fatal(err)
	}
	var got string
	waitFor(t, "prompt with marked files", func() bool {
		raw, _ := os.ReadFile(log)
		got = string(raw)
		return strings.Contains(got, "The owner attached:")
	})
	i1 := strings.Index(got, `\n- [image-1] `+a)
	i2 := strings.Index(got, `\n- [image-2] `+b)
	i3 := strings.Index(got, `\n- `+c)
	if !strings.Contains(got, text) || i1 < 0 || i2 < 0 || i3 < 0 || !(i1 < i2 && i2 < i3) {
		t.Fatalf("markers and files do not line up (%d %d %d):\n%s", i1, i2, i3, got)
	}
	for _, bad := range [][]int{{1, 1, 0}, {1, 2}, {-1, 1, 2}} {
		if _, err := f.SayWithMarks("analyst", text, "", []string{b, c, a}, bad, false); err == nil {
			t.Fatalf("marks %v were taken", bad)
		}
	}
}

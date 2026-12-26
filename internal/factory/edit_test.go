package factory

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// waiting gives a task of heldQueue a request and first block, as a task
// made from the owner's words has.
func waiting(f *Factory, id, text string) {
	f.mu.Lock()
	it := f.items[id]
	it.Run.Request = text
	it.Blocks = []Block{{Who: "you", To: "lead", Text: text, At: now()}}
	f.saveItem(it)
	f.mu.Unlock()
}

func editLines(it *Item) []string {
	var out []string
	for _, b := range it.Blocks {
		if b.Who == "rig-roll" && strings.HasPrefix(b.Text, "Edited by") {
			out = append(out, b.Text)
		}
	}
	return out
}

func TestEditAWaitingTask(t *testing.T) {
	f, dir := heldQueue(t)
	waiting(f, "T-3", "Make beta")
	out, err := f.EditTask("lead", "t-3", "Make zeta now", "Make zeta, not beta.", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Edited T-3: the title and the request.") {
		t.Fatalf("answer %q", out)
	}
	it := item(t, f, "T-3")
	if it.Title != "Make zeta now" || it.Run.Request != "Make zeta, not beta." || it.Blocks[0].Text != "Make zeta, not beta." || it.Blocks[0].Who != "you" {
		t.Fatalf("not edited: %q %q %+v", it.Title, it.Run.Request, it.Blocks[0])
	}
	if len(it.Edits) != 1 || it.Edits[0].Title != "Task T-3" || it.Edits[0].Text != "Make beta" || it.Edits[0].By != "the Lead" || it.Edits[0].At == "" {
		t.Fatalf("history %+v", it.Edits)
	}
	if l := editLines(it); len(l) != 1 || !strings.HasPrefix(l[0], "Edited by the Lead at ") {
		t.Fatalf("lines %q", l)
	}
	if got := queueOf(f); got != "T-2 T-3 T-4 T-5" {
		t.Fatalf("queue %s", got)
	}
	// The history is kept on disk too.
	var saved Item
	b, _ := os.ReadFile(f.itemPath("T-3"))
	json.Unmarshal(b, &saved)
	if len(saved.Edits) != 1 {
		t.Fatalf("saved edits %+v (%s)", saved.Edits, dir)
	}

	// The owner edits from the page; add appends a dated line.
	if _, err := f.EditTaskByOwner("T-3", "", "Make omega."); err != nil {
		t.Fatal(err)
	}
	if _, err := f.EditTask("lead", "T-3", "", "", "use blue"); err != nil {
		t.Fatal(err)
	}
	it = item(t, f, "T-3")
	want := "Make omega.\n\nChanged on " + time.Now().Format("Jan 2") + ": use blue"
	if it.Run.Request != want || it.Blocks[0].Text != want {
		t.Fatalf("request %q", it.Run.Request)
	}
	if len(it.Edits) != 3 || it.Edits[1].By != "you" || it.Edits[2].Text != "Make omega." {
		t.Fatalf("history %+v", it.Edits)
	}
	if l := editLines(it); len(l) != 3 || !strings.HasPrefix(l[1], "Edited by you at ") {
		t.Fatalf("lines %q", l)
	}
}

func TestEditIsRefused(t *testing.T) {
	f, _ := heldQueue(t)
	waiting(f, "T-4", "Make beta")
	f.mu.Lock()
	f.items["T-5"].Run.Step = "work"
	f.items["T-2"].Run.Log = []StageRun{{}}
	f.mu.Unlock()
	cases := []struct {
		who, id, title, text, add, want string
	}{
		{"builder", "T-4", "x", "", "", "Only the Lead can edit tasks."},
		{"lead", "T-1", "", "x", "", "T-1 has already started, so its text is locked. Its title can still be changed. Send the change to the member working on it, or stop it."},
		{"lead", "T-5", "", "x", "", "T-5 has already started,"},
		{"lead", "T-2", "", "", "x", "T-2 has already started,"},
		{"lead", "T-2", "x", "", "", "does not start with an area"},
		{"lead", "T-6", "x", "", "", "T-6 is finished, so it cannot be edited."},
		{"lead", "T-9", "x", "", "", "There is no task T-9."},
		{"lead", "T-4", "", "", "", "Say what to change"},
		{"lead", "T-4", "", "   ", "", "The text of a task cannot be empty."},
		{"lead", "T-4", "", "new", "more", "not both"},
	}
	for _, c := range cases {
		_, err := f.EditTask(c.who, c.id, c.title, c.text, c.add)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%+v: %v", c, err)
		}
	}
	// Not in line.
	f.mu.Lock()
	f.shift(f.items["T-4"], LaneOwner, "test", "out of line")
	f.mu.Unlock()
	if _, err := f.EditTask("lead", "T-4", "", "x", ""); err == nil || err.Error() != "T-4 is not waiting in line. Its title can still be changed." {
		t.Fatalf("out of line: %v", err)
	}
	if it := item(t, f, "T-4"); it.Title != "Task T-4" || len(it.Edits) != 0 || len(editLines(it)) != 0 {
		t.Fatalf("changed after refusals: %+v", it)
	}
}

// Once the engine has taken a task off the line, an edit is refused whole.
func TestEditAfterTheTaskStartedIsRefused(t *testing.T) {
	f, _ := heldQueue(t)
	waiting(f, "T-2", "Make beta")
	f.mu.Lock()
	f.active = nil
	f.park(f.items["T-1"], LaneStopped, EndStopped)
	f.mu.Unlock()
	if id := f.nextRunnable(); id != "T-2" {
		t.Fatalf("started %q", id)
	}
	if _, err := f.EditTask("lead", "T-2", "New", "New text", ""); err == nil || !strings.Contains(err.Error(), "has already started") {
		t.Fatalf("edit after start: %v", err)
	}
	it := item(t, f, "T-2")
	if it.Title != "Task T-2" || it.Run.Request != "Make beta" || len(it.Edits) != 0 || len(editLines(it)) != 0 {
		t.Fatalf("half applied: %+v", it)
	}
}

// Edits racing the start: each either lands before the start, so the task
// starts with the new words, or is refused and changes nothing.
func TestEditRacingTheStart(t *testing.T) {
	for round := 0; round < 30; round++ {
		f, _ := heldQueue(t)
		waiting(f, "T-2", "Make beta")
		f.mu.Lock()
		f.active = nil
		f.park(f.items["T-1"], LaneStopped, EndStopped)
		f.mu.Unlock()
		var wg sync.WaitGroup
		var started string
		var startReq string
		wg.Add(2)
		go func() {
			defer wg.Done()
			started = f.nextRunnable()
			f.mu.Lock()
			startReq = f.items["T-2"].Run.Request
			f.mu.Unlock()
		}()
		var err error
		go func() {
			defer wg.Done()
			_, err = f.EditTask("lead", "T-2", "", "Make zeta", "")
		}()
		wg.Wait()
		if started != "T-2" {
			t.Fatalf("started %q", started)
		}
		it := item(t, f, "T-2")
		if err == nil {
			if startReq != "Make zeta" || it.Run.Request != "Make zeta" || len(it.Edits) != 1 {
				t.Fatalf("edit applied but the task started with %q", startReq)
			}
		} else if it.Run.Request != "Make beta" || startReq != "Make beta" || len(it.Edits) != 0 || len(editLines(it)) != 0 {
			t.Fatalf("edit refused but changed: %+v", it)
		}
	}
}

// End to end: the builder's first brief has the edited request.
func TestTheFirstBriefHasTheEditedRequest(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	build := pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: build.File, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waitFor(t, "T-1 running", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	if _, err := f.EditTaskByOwner("T-2", "Make zeta", "Make zeta instead"); err != nil {
		t.Fatal(err)
	}
	build.Next() // T-1's build ends; T-2's stays under way
	waitFor(t, "T-2 to start", func() bool { return f.BusyWith()["builder-1"] == "T-2" })
	var brief string
	waitFor(t, "the brief of T-2", func() bool {
		b, _ := os.ReadFile(log)
		for _, line := range strings.Split(string(b), "\n") {
			_, raw, _ := strings.Cut(line, " ")
			var c struct{ Type, Message string }
			if json.Unmarshal([]byte(raw), &c) == nil && c.Type == "prompt" && strings.HasPrefix(c.Message, "# T-2:") {
				brief = c.Message
				return true
			}
		}
		return false
	})
	if !strings.Contains(brief, "# T-2: Make zeta\n") || !strings.Contains(brief, "Make zeta instead") || strings.Contains(brief, "Make beta") {
		t.Fatalf("brief:\n%s", brief)
	}
	it := item(t, f, "T-2")
	if it.Title != "Make zeta" || !strings.Contains(it.Branch, "make-zeta") {
		t.Fatalf("title %q branch %q", it.Title, it.Branch)
	}
	if _, err := f.EditTask("lead", "T-2", "", "x", ""); err == nil || !strings.Contains(err.Error(), "has already started") {
		t.Fatalf("edit of a running task: %v", err)
	}
}

func TestTheLeadIsToldToEditNotRefile(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lead, builder := f.composePrompt(f.member("lead"), f.work), f.composePrompt(f.member("builder"), f.work)
	if !strings.Contains(lead, "- task_edit:") || !strings.Contains(lead, "do not stop it and file a new one") {
		t.Fatalf("lead prompt:\n%s", lead)
	}
	if strings.Contains(builder, "task_edit") {
		t.Fatal("a builder is told about task_edit")
	}
}

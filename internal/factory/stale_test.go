package factory

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

const lookMatch = "rig-roll shows you what is old"

// rfc writes a moment as the store does.
func rfc(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// stood sets since when a task is in its lane.
func stood(f *Factory, id string, d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[id].LaneAt = rfc(staleNow().Add(-d))
}

// judged marks a task as judged by the Lead that long ago.
func judged(f *Factory, id string, d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[id].Kept = &Kept{At: rfc(staleNow().Add(-d)), Why: "not yet."}
}

// turns counts the Lead's turns of one kind in the queue.
func turns(f *Factory, kind string) int {
	n := 0
	for _, q := range leadQueue(f) {
		if q.Kind == kind {
			n++
		}
	}
	return n
}

// endLook takes the weekly look by hand and gives it an answer; it returns
// the prompt and what the owner reads.
func endLook(t *testing.T, f *Factory, res leadResult, during func()) (prompt, said string) {
	t.Helper()
	f.mu.Lock()
	turn := f.leadTurnOf("look")
	if turn == nil || !f.lookTake(turn) {
		f.mu.Unlock()
		t.Fatal("no weekly look")
	}
	turn.Running = true
	f.mu.Unlock()
	if during != nil {
		during()
	}
	seen := len(f.Since(0))
	f.mu.Lock()
	f.leadNotesLine() // at the head of every turn
	f.removeTurn(turn.ID)
	after := f.lookEnded(turn, res)
	f.saveState()
	f.mu.Unlock()
	after()
	for _, e := range f.Since(0)[seen:] {
		if e.Kind == "note" || e.Kind == "error" {
			said += e.Text
		}
	}
	return turn.Prompt, said
}

func noLead(f *Factory) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.def.Foreman = ""
}

// S4: every lane has its limit, and the board gives it to the page.
func TestS4EachLaneHasItsLimit(t *testing.T) {
	f := idleTeam(t)
	day := 24 * 60
	want := map[string]int{LaneBacklog: 0, LaneWaiting: 3 * day, LaneBlocked: 14 * day, LanePlanning: day, LaneBuilding: day, LaneReviewing: day,
		LaneLead: 60, LaneOwner: 7 * day, LaneMerging: int(mergeLimits.inLane / time.Minute), LaneDone: 0, LaneStopped: 30 * day}
	got := map[string]int{}
	for _, l := range f.Board().Lanes {
		got[l.ID] = l.Late
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("limits %v, want %v", got, want)
	}
}

// S4: the top bar counts the tasks that waited on the owner past the limit,
// and the page is told when the count changes.
func TestS4TheTopBarCountsWhatWaitedLongOnTheOwner(t *testing.T) {
	f := idleTeam(t)
	line := func() string { return f.Summary().LateLine }
	for i := 1; i <= 3; i++ {
		id := newTask(f, fmt.Sprintf("Task %d", i))
		hand(t, f, id, LaneOwner, HandMove{})
		stood(f, id, 6*dayLong)
	}
	other := newTask(f, "Not the owner's")
	stood(f, other, 60*dayLong)
	if line() != "" {
		t.Fatalf("inside the limit: %q", line())
	}
	stood(f, "T-1", 8*dayLong)
	if line() != "1 task waited on you over 7 days" {
		t.Fatalf("one: %q", line())
	}
	stood(f, "T-2", 9*dayLong)
	if line() != "2 tasks waited on you over 7 days" {
		t.Fatalf("two: %q", line())
	}
	f.mu.Lock()
	f.lookAgain = staleNow().Add(dayLong) // only the count is looked at here
	before := f.lateSeen
	f.mu.Unlock()
	f.watchAges()
	f.mu.Lock()
	seen := f.lateSeen
	f.mu.Unlock()
	if before != 0 || seen != 2 {
		t.Fatalf("the page was told of %d, then %d", before, seen)
	}
}

// S4: a task past its limit is told of once per stay: not again the next
// week, and again after it moved.
func TestS4ATaskIsToldOfOncePerStay(t *testing.T) {
	f := idleTeam(t)
	start := time.Now()
	atClock(t, start)
	id, inside := newTask(f, "Stands still"), newTask(f, "Came today")
	stood(f, id, 4*dayLong)
	mine := newTask(f, "The owner's")
	hand(t, f, mine, LaneOwner, HandMove{})
	stood(f, mine, 40*dayLong)
	gone := newTask(f, "Stopped")
	hand(t, f, gone, LaneStopped, HandMove{})
	stood(f, gone, 40*dayLong)
	f.watchAges()
	prompt, said := endLook(t, f, leadResult{reply: "Left it."}, nil)
	if !strings.Contains(prompt, "- "+id+" (Stands still): in Waiting to start for 4 days.") || said != "" {
		t.Fatalf("said %q, prompt:\n%s", said, prompt)
	}
	for _, x := range []string{inside + " (", mine + " (", gone + " (", "## Your answer"} {
		if strings.Contains(prompt, x) {
			t.Errorf("the look has %q:\n%s", x, prompt)
		}
	}
	atClock(t, start.Add(8*dayLong))
	hand(t, f, inside, LaneStopped, HandMove{})
	f.watchAges()
	if turns(f, "look") != 0 {
		t.Fatal("told twice in one stay")
	}
	hand(t, f, id, LaneBacklog, HandMove{})
	hand(t, f, id, LaneWaiting, HandMove{})
	stood(f, id, 4*dayLong)
	f.watchAges()
	if turns(f, "look") != 1 {
		t.Fatal("a new stay is not told of")
	}
}

// S5: 50 old Backlog tasks make one look in a simulated week, asked every
// hour, and a week with nothing new makes none, also over a restart.
func TestS5FiftyBacklogTasksMakeOneTurnAWeek(t *testing.T) {
	f, dir := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	setAuto(t, f, true)
	start := time.Now()
	atClock(t, start)
	var reply []string
	for i := 1; i <= 50; i++ {
		id := later(t, f, "lead", fmt.Sprintf("Idea %d", i), "Think.")
		stood(f, id, 45*dayLong)
		judged(f, id, 31*dayLong)
		f.mu.Lock()
		f.saveItem(f.items[id])
		f.mu.Unlock()
		reply = append(reply, id+": keep: still right.")
	}
	week := func(from int) (n int) {
		for h := 0; h < 7*24; h++ {
			atClock(t, start.Add(time.Duration(from*7*24+h)*time.Hour))
			f.backlogAsk()
			f.watchAges()
			if turns(f, "backlog") != 0 {
				t.Fatal("asked twice about the same tasks")
			}
			if turns(f, "look") == 0 {
				continue
			}
			n++
			prompt, said := endLook(t, f, leadResult{reply: strings.Join(reply, "\n")}, nil)
			if got := strings.Count(prompt, "\n### T-"); got != 50 || !strings.Contains(prompt, "T-n: start after T-m, T-k") {
				t.Fatalf("%d tasks in\n%s", got, prompt)
			}
			if !strings.HasPrefix(said, "The Lead looked at the tasks that were in the Backlog for over 30 days. Stayed: T-1 (still right)") {
				t.Fatalf("the owner reads %q", said)
			}
		}
		return n
	}
	if n := week(0); n != 1 {
		t.Fatalf("%d looks in the first week, want 1", n)
	}
	if n := week(1); n != 0 {
		t.Fatalf("%d looks in a quiet week", n)
	}
	f.Close()
	f = heldOpen(t, dir)
	if n := week(2); n != 0 {
		t.Fatalf("%d looks after a restart", n)
	}
	if n := week(4); n != 1 { // 30 days after they were kept
		t.Fatalf("%d looks a month later, want 1", n)
	}
}

// S5: the look leaves out what the idle team's turn asks, comes only while
// the Lead is free and may work, and never more than once a week.
func TestS5WhenTheWeeklyLookIsAsked(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(f *Factory)
		want int
	}{
		{"an old kept task", func(f *Factory) {}, 1},
		{"auto off", func(f *Factory) { f.PatchConfig(ConfigPatch{Auto: ptr(false)}) }, 1},
		{"kept 29 days ago", func(f *Factory) { judged(f, "T-1", 29*dayLong) }, 0},
		{"not judged: the Backlog's own turn asks", func(f *Factory) { f.mu.Lock(); f.items["T-1"].Kept = nil; f.mu.Unlock() }, 0},
		{"a rebuild waits", func(f *Factory) { f.SetDrain(true) }, 0},
		{"over the limit", func(f *Factory) { f.PatchConfig(ConfigPatch{SpendLimit: ptr(1.0)}); f.AddSpend(2) }, 0},
		{"the Lead has a turn", func(f *Factory) { f.TellLead("Hello.") }, 0},
		{"looked 6 days ago", func(f *Factory) { f.mu.Lock(); f.st.LookAt = rfc(staleNow().Add(-6 * dayLong)); f.mu.Unlock() }, 0},
		{"looked 8 days ago", func(f *Factory) { f.mu.Lock(); f.st.LookAt = rfc(staleNow().Add(-8 * dayLong)); f.mu.Unlock() }, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := idleTeam(t)
			later(t, f, "lead", "Idea", "Think.")
			stood(f, "T-1", 60*dayLong)
			judged(f, "T-1", 40*dayLong)
			c.set(f)
			f.watchAges()
			f.watchAges()
			if n := turns(f, "look"); n != c.want {
				t.Fatalf("%d looks, want %d", n, c.want)
			}
		})
	}
}

// S5: the answer lines are carried out; no line counts as keep, and a task
// the owner put there needs the owner, in the Lead's tools too.
func TestS5TheAnswersOfTheWeeklyLook(t *testing.T) {
	f := idleTeam(t)
	for _, who := range []string{"lead", "lead", "lead", "owner"} {
		id := later(t, f, who, "Idea", "Think.")
		stood(f, id, 60*dayLong)
		judged(f, id, 40*dayLong)
	}
	f.watchAges()
	_, said := endLook(t, f, leadResult{reply: "T-1: start\nT-2: close: done elsewhere\nT-4: close: old"}, func() {
		if _, err := f.StopTask("lead", "T-4", "old"); err == nil || !strings.Contains(err.Error(), "only the owner") {
			t.Errorf("the Lead closes the owner's task: %v", err)
		}
	})
	if a, b := laneOfTask(f, "T-1"), item(t, f, "T-2"); a != LaneWaiting || b.Ended != EndClosed {
		t.Fatalf("T-1 in %s, T-2 ended %q", a, b.Ended)
	}
	if got := keptWhy(t, f, "T-3"); got != "the Lead gave no readable answer for it." {
		t.Fatalf("T-3 kept for %q", got)
	}
	if got := keptWhy(t, f, "T-4"); !strings.Contains(got, "you put it here") {
		t.Fatalf("T-4 kept for %q", got)
	}
	if !strings.Contains(said, "Started: T-1. Closed: T-2") {
		t.Fatalf("the owner reads %q", said)
	}
}

// S5: a look that failed counts as none and comes again after 15 minutes.
func TestS5AFailedWeeklyLookComesAgain(t *testing.T) {
	f := idleTeam(t)
	start := time.Now()
	atClock(t, start)
	id := newTask(f, "Stands still")
	stood(f, id, 4*dayLong)
	f.watchAges()
	if _, said := endLook(t, f, leadResult{err: fmt.Errorf("No credit.")}, nil); said != "The Lead did not get through the weekly look at old tasks: No credit. It is asked again in 15 minutes." {
		t.Fatalf("the owner reads %q", said)
	}
	f.watchAges()
	if turns(f, "look") != 0 {
		t.Fatal("asked again at once")
	}
	atClock(t, start.Add(16*time.Minute))
	f.watchAges()
	if turns(f, "look") != 1 {
		t.Fatal("not asked again")
	}
}

// S5: a team with no Lead gets one card. Yes keeps the Backlog's tasks for
// 30 days, No changes nothing, and Other is refused.
func TestS5ATeamWithNoLeadGetsOneCard(t *testing.T) {
	for _, answer := range []string{"yes", "no"} {
		f := idleTeam(t)
		start := time.Now()
		atClock(t, start)
		later(t, f, "lead", "Idea", "Think.")
		stood(f, "T-1", 60*dayLong)
		id := newTask(f, "Stands still")
		stood(f, id, 4*dayLong)
		noLead(f)
		cards := func() (out []*Decision) {
			f.mu.Lock()
			defer f.mu.Unlock()
			for _, it := range f.items {
				for _, d := range it.Decisions {
					if d.Kind == "look" {
						out = append(out, d)
					}
				}
			}
			return out
		}
		f.watchAges()
		atClock(t, start.Add(8*dayLong))
		f.watchAges() // one card, however long it waits
		c := cards()
		if len(c) != 1 || c[0].Question != "Keep 1 task in the Backlog that has been there for over 30 days?" || !lookInOrder(c[0].Evidence, id) {
			t.Fatalf("cards %+v", c)
		}
		if err := f.Answer(c[0].ID, "other", "hm"); err == nil {
			t.Fatal("Other was taken")
		}
		if err := f.Answer(c[0].ID, answer, ""); err != nil {
			t.Fatal(err)
		}
		if kept := item(t, f, "T-1").Kept != nil; kept != (answer == "yes") {
			t.Fatalf("%s: kept %v", answer, kept)
		}
		for _, x := range f.Items() {
			if x.Kind == "team" && x.State != "done" {
				t.Fatalf("the card's item is %s", x.State)
			}
		}
		f.watchAges()
		if len(cards()) != 1 {
			t.Fatalf("%s: asked again at once", answer)
		}
		atClock(t, start.Add(16*dayLong))
		f.watchAges()
		if n, want := len(cards()), map[string]int{"yes": 1, "no": 2}[answer]; n != want {
			t.Fatalf("%s: %d cards a week later, want %d", answer, n, want)
		}
	}
}

// lookInOrder: the Backlog's task the question is about and what an answer
// does come first, then the other task under a line of its own.
func lookInOrder(ev []string, still string) bool {
	return len(ev) == 5 && strings.HasPrefix(ev[0], "T-1 (Idea): in the Backlog for ") &&
		strings.HasPrefix(ev[1], "Yes keeps it") && strings.HasPrefix(ev[2], "No changes nothing now") &&
		ev[3] == "This task has also stood still for long; Yes and No change nothing about it:" &&
		strings.HasPrefix(ev[4], still+" (Stands still): in Waiting to start for 4 days.")
}

// S5: a look at notes alone that failed does not say it is asked again: the
// turn took the notes.
func TestS5AFailedLookAtNotesAloneIsNotAskedAgain(t *testing.T) {
	f := idleTeam(t)
	f.mu.Lock()
	f.st.NotesTold, f.st.NotesSince = []string{"A note ended."}, time.Now().Add(-8*dayLong).UTC().Format(time.RFC3339)
	f.mu.Unlock()
	f.watchAges()
	if _, said := endLook(t, f, leadResult{err: fmt.Errorf("No credit.")}, nil); said != "The Lead did not get through the weekly look at old tasks: No credit." {
		t.Fatalf("the owner reads %q", said)
	}
}

// S5: with a real Pi in the team the look comes as a turn of its own, and a
// restart does not bring it back.
func TestS5TheLookThroughTheLeadsPi(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: lookMatch, Reply: "T-1: keep: still right"})
	f := open(t, dir)
	later(t, f, "lead", "One", "Do one.")
	stood(f, "T-1", 60*dayLong)
	judged(f, "T-1", 40*dayLong)
	f.watchAges()
	waitFor(t, "T-1 kept again", func() bool { return item(t, f, "T-1").Kept.Why == "still right" && len(leadQueue(f)) == 0 })
	f.Close()
	f = open(t, dir)
	f.watchAges()
	time.Sleep(200 * time.Millisecond)
	prompts, _ := leadPrompts(t, log)
	n := 0
	for _, p := range prompts {
		if strings.Contains(p, lookMatch) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d looks, want 1", n)
	}
}

// wrote sets when a task was made, and mergedAgo when one was merged.
func wrote(f *Factory, id string, ago time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[id].Created = rfc(time.Now().Add(-ago))
}

func mergedAgo(f *Factory, title string, ago time.Duration) string {
	id := newTask(f, title)
	mergeTask(f, id)
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	if it.Result == nil {
		it.Result = &Result{}
	}
	it.Result.Ended = rfc(time.Now().Add(-ago))
	return id
}

// S7: the size and the brief turn name what was merged since the request
// was written or last changed, and say nothing when there is nothing.
func TestS7TheSizeTurnNamesWhatWasMergedSince(t *testing.T) {
	f := idleTeam(t)
	id := newTask(f, "Old request")
	wrote(f, id, 40*dayLong)
	asks := func() []string {
		f.mu.Lock()
		defer f.mu.Unlock()
		it := f.items[id]
		return []string{f.sizePrompt(it), f.briefPrompt(it)}
	}
	quiet := func(when string) {
		t.Helper()
		for _, p := range asks() {
			if strings.Contains(p, "Since this task was written") {
				t.Fatalf("%s:\n%s", when, p)
			}
		}
	}
	quiet("nothing was merged")
	mergedAgo(f, "Before it", 50*dayLong)
	stopped := newTask(f, "Stopped")
	hand(t, f, stopped, LaneStopped, HandMove{})
	quiet("only an older merge and a stopped task")
	a, b := mergedAgo(f, "First", 20*dayLong), mergedAgo(f, "Second", 10*dayLong)
	want := "Since this task was written, " + a + " (First), " + b + " (Second) were merged. Check that the request still fits the project as it is now."
	for _, p := range asks() {
		if !strings.Contains(p, want) {
			t.Fatalf("no %q in\n%s", want, p)
		}
	}
	// A new title is no new request; new words are.
	if _, err := f.EditTaskWith("lead", id, TaskEdit{Title: "A new title"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asks()[0], want) {
		t.Fatal("a new title counts as a new request")
	}
	if _, err := f.EditTaskWith("lead", id, TaskEdit{Add: "More."}); err != nil {
		t.Fatal(err)
	}
	quiet("the request was changed after the merges")
	for i := 0; i < 25; i++ {
		mergedAgo(f, fmt.Sprintf("Many %d", i), -time.Hour)
	}
	if p := asks()[0]; !strings.Contains(p, "Since this task was written, 25 tasks were merged, the last of them ") || strings.Count(p, "(Many ") != 20 {
		t.Fatalf("25 merges:\n%s", p)
	}
}

// S7: with no Lead the first stage's prompt has the line, a later one not.
func TestS7WithNoLeadTheFirstStageHasTheLine(t *testing.T) {
	f := idleTeam(t)
	id := newTask(f, "Old request")
	wrote(f, id, 40*dayLong)
	mergedAgo(f, "First", 20*dayLong)
	has := func() bool {
		s := stageOf(t, f, "understand")
		f.mu.Lock()
		defer f.mu.Unlock()
		it := f.items[id]
		return strings.Contains(f.stagePrompt(it, s, it), "Since this task was written, T-2 (First) was merged.")
	}
	if has() {
		t.Fatal("the stage repeats what the Lead was told")
	}
	noLead(f)
	if !has() {
		t.Fatal("no line in the first stage's prompt")
	}
	f.mu.Lock()
	f.items[id].Run.Log = append(f.items[id].Run.Log, StageRun{Stage: "understand"})
	f.mu.Unlock()
	if has() {
		t.Fatal("a later stage has the line")
	}
}

// S7: a Backlog card says when its request was written and how many merges
// came since; a task from before that was saved shows no wrong age.
func TestS7ABacklogCardShowsHowOldItsTextIs(t *testing.T) {
	f := idleTeam(t)
	id := later(t, f, "lead", "Idea", "Think.")
	wrote(f, id, 41*dayLong)
	mergedAgo(f, "First", 20*dayLong)
	mergedAgo(f, "Second", 10*dayLong)
	card := func(id string) *BoardCard {
		for _, c := range f.Board().Tasks {
			if c.ID == id {
				return c
			}
		}
		return nil
	}
	if c := card(id); c.Written != item(t, f, id).Created || c.Merges != 2 {
		t.Fatalf("written %q, %d merges", c.Written, c.Merges)
	}
	if c := card("T-2"); c.Written != "" || c.Merges != 0 {
		t.Fatalf("a card outside the Backlog: %+v", c)
	}
	f.mu.Lock()
	f.items[id].Created, f.items["T-2"].Result = "", nil
	f.mu.Unlock()
	if c := card(id); c.Written != "" || c.Merges != 0 {
		t.Fatalf("an old task: written %q, %d merges", c.Written, c.Merges)
	}
}

// S7: a merged task still counts, and is still named, once it is in the
// archive, also after a restart.
func TestS7AnArchivedMergeStillCounts(t *testing.T) {
	f, dir := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := later(t, f, "lead", "Idea", "Think.")
	wrote(f, id, 60*dayLong)
	mergedAgo(f, "First", 40*dayLong)
	mergedAgo(f, "Second", 10*dayLong)
	check := func(when string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if s := f.sinceWritten(f.items[id]); !strings.Contains(s, "T-2 (First), T-3 (Second) were merged") {
			t.Fatalf("%s: %q", when, s)
		}
	}
	check("before")
	f.mu.Lock()
	f.items["T-2"].Result.Merged = true // as finish sets it
	f.saveItem(f.items["T-2"])
	f.saveItem(f.items["T-3"])
	f.saveItem(f.items[id])
	err := f.archive("T-2")
	f.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	check("archived")
	f.Close()
	f = heldOpen(t, dir)
	check("after a restart")
}

// Notes for the Lead make no turn of their own: they wait at the head of
// its next turn, over a restart too, and only after a week come as the look.
func TestNotesRideOnTheLeadsNextTurn(t *testing.T) {
	f, dir := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	start := time.Now()
	atClock(t, start)
	f.mu.Lock()
	f.st.NotesTold = []string{"T-9 lost what it needs."}
	f.saveState()
	f.mu.Unlock()
	f.watchAges()
	atClock(t, start.Add(6*dayLong))
	f.watchAges()
	if n := len(leadQueue(f)); n != 0 {
		t.Fatalf("%d turns for a note", n)
	}
	f.Close()
	f = heldOpen(t, dir)
	if toldLead(f) != "T-9 lost what it needs." {
		t.Fatalf("after a restart: %q", toldLead(f))
	}
	atClock(t, start.Add(8*dayLong))
	f.watchAges()
	if turns(f, "look") != 1 {
		t.Fatal("no look for a note that waited a week")
	}
	if prompt, _ := endLook(t, f, leadResult{reply: "Read it."}, nil); !strings.Contains(prompt, "only the notes above") {
		t.Fatalf("prompt:\n%s", prompt)
	}
	if toldLead(f) != "" || f.st.NotesSince != "" {
		t.Fatal("the note is still there")
	}
}

// The note itself is at the head of the next turn the Lead takes.
func TestANoteIsAtTheHeadOfTheNextTurn(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "Hello", Reply: "Hi."})
	f := open(t, dir)
	f.mu.Lock()
	f.st.NotesTold = []string{"T-9 lost what it needs."}
	f.mu.Unlock()
	f.TellLead("Hello")
	waitFor(t, "the turn", func() bool { p, _ := leadPrompts(t, log); return len(p) == 1 })
	p, _ := leadPrompts(t, log)
	if i, j := strings.Index(p[0], "T-9 lost"), strings.Index(p[0], "Hello"); i < 0 || j < i {
		t.Fatalf("prompt:\n%s", p[0])
	}
}

package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

const backlogMatch = "you have not judged them yet"

// idle is a team with its loops held, auto mode on and nothing in line.
func idleTeam(t *testing.T) *Factory {
	t.Helper()
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	autoOn(t, f)
	return f
}

// later puts a task in the Backlog: by the Lead, or by the owner.
func later(t *testing.T, f *Factory, who, title, text string) string {
	t.Helper()
	before := len(f.Items())
	var err error
	if who == "owner" {
		_, err = f.SayForLater(title+"\n"+text, nil, nil)
	} else {
		_, err = f.CreateTaskIn("lead", title, text, "", LaneBacklog)
	}
	if err != nil || len(f.Items()) != before+1 {
		t.Fatal("not filed", err)
	}
	return f.Items()[0].ID
}

func backlogTurns(f *Factory) int {
	n := 0
	for _, q := range leadQueue(f) {
		if q.Kind == "backlog" {
			n++
		}
	}
	return n
}

// answerBacklog takes the Lead's turn by hand and gives it a reply; it
// returns what the owner reads in the Lead's chat.
func answerBacklog(t *testing.T, f *Factory, reply string) string {
	t.Helper()
	return endBacklog(t, f, leadResult{reply: reply}, nil)
}

func endBacklog(t *testing.T, f *Factory, res leadResult, during func()) string {
	t.Helper()
	f.backlogAsk()
	f.mu.Lock()
	turn := f.leadTurnOf("backlog")
	if turn == nil || !f.backlogTake(turn) {
		f.mu.Unlock()
		t.Fatal("no turn about the Backlog")
	}
	turn.Running = true
	f.mu.Unlock()
	if during != nil {
		during()
	}
	seen := len(f.Since(0))
	f.mu.Lock()
	f.removeTurn(turn.ID)
	after := f.backlogEnded(turn, res)
	f.saveState()
	f.mu.Unlock()
	after()
	var notes []string
	for _, e := range f.Since(0)[seen:] {
		if e.Kind == "note" || e.Kind == "error" {
			notes = append(notes, e.Text)
		}
	}
	return strings.Join(notes, "\n")
}

func backlogPrompts(t *testing.T, log string) []string {
	t.Helper()
	all, _ := leadPrompts(t, log)
	var out []string
	for _, p := range all {
		if strings.Contains(firstLine(p), "· backlog]") {
			out = append(out, p)
		}
	}
	return out
}

func keptWhy(t *testing.T, f *Factory, id string) string {
	t.Helper()
	it := item(t, f, id)
	if it.Kept == nil || it.Lane != LaneBacklog {
		t.Fatalf("%s is not kept: lane %s, kept %+v", id, it.Lane, it.Kept)
	}
	return it.Kept.Why
}

// The turn comes only in auto mode, with nothing in Waiting, room for a new
// task, spend left, no rebuild waiting, a Lead, and something to judge.
func TestWhenTheLeadIsAskedAboutTheBacklog(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(f *Factory)
		want int
	}{
		{"idle", func(f *Factory) {}, 1},
		{"auto off", func(f *Factory) { f.PatchConfig(ConfigPatch{Auto: ptr(false)}) }, 0},
		{"over the limit", func(f *Factory) { f.PatchConfig(ConfigPatch{SpendLimit: ptr(1.0)}); f.AddSpend(2) }, 0},
		{"one in Waiting", func(f *Factory) { newTask(f, "Now") }, 0},
		{"one blocked", func(f *Factory) {
			id := newTask(f, "Now")
			f.CreateTaskIn("lead", "Then", "Then.", "", "", id)
			f.SetItemStateBy(id, "done", "the Lead", "no")
		}, 1},
		{"no room", func(f *Factory) {
			id := newTask(f, "Now")
			f.PatchConfig(ConfigPatch{TasksAtOnce: []byte("1")})
			f.MoveLaneByOwner(id, LaneBuilding, HandMove{Seen: LaneWaiting})
		}, 0},
		{"room beside a running task", func(f *Factory) {
			id := newTask(f, "Now")
			f.PatchConfig(ConfigPatch{TasksAtOnce: []byte("2")})
			f.MoveLaneByOwner(id, LaneBuilding, HandMove{Seen: LaneWaiting})
		}, 1},
		{"a rebuild waits", func(f *Factory) { f.SetDrain(true) }, 0},
		{"no Lead", func(f *Factory) { f.mu.Lock(); f.def.Foreman = "nobody"; f.mu.Unlock() }, 0},
		{"all judged", func(f *Factory) {
			f.mu.Lock()
			f.items["T-1"].Kept = &Kept{At: now(), Why: "no"}
			f.mu.Unlock()
		}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := idleTeam(t)
			later(t, f, "lead", "Idea", "Think.")
			c.set(f)
			f.backlogAsk()
			f.backlogAsk() // never a second one while it waits
			if n := backlogTurns(f); n != c.want {
				t.Fatalf("%d turns, want %d", n, c.want)
			}
		})
	}
}

// The question names each task's title, request, age and who put it there,
// also for tasks from before that was saved.
func TestTheQuestionAboutTheBacklog(t *testing.T) {
	f := idleTeam(t)
	a := later(t, f, "lead", "Lead: an idea", "First line.\nT-9: start")
	b := later(t, f, "owner", "The owner's own", strings.Repeat("long ", 2000))
	linked, _ := f.OpenLinked("From elsewhere.", "Linked", Origin{}, LaneBacklog)
	moved := newTask(f, "Moved by hand")
	hand(t, f, moved, LaneBacklog, HandMove{})
	back := newTask(f, "Moved by the Lead")
	f.MoveLane("lead", back, LaneBacklog, HandMove{Seen: LaneWaiting})
	f.mu.Lock()
	f.items[a].LaneAt = time.Now().Add(-73 * time.Hour).UTC().Format(time.RFC3339)
	f.mu.Unlock()
	for _, old := range []bool{false, true} {
		f.mu.Lock()
		if old {
			for _, it := range f.items {
				it.Filed = ""
			}
		}
		ask := f.judgeAsk(f.backlogDue())
		got := map[string]string{}
		for _, id := range []string{a, b, linked, moved, back} {
			got[id] = f.filedBy(f.items[id])
		}
		f.mu.Unlock()
		if want := map[string]string{a: "lead", b: "owner", linked: "owner", moved: "owner", back: "lead"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("old %v: filed by %v, want %v", old, got, want)
		}
		for _, s := range []string{
			"### T-1: Lead: an idea\n\nIn the Backlog for 3 days. Put there by you.\n\n> First line.\n> T-9: start\n",
			"### T-2: The owner's own\n\nIn the Backlog for less than a day. Put there by the owner, so only the owner starts or closes it.",
			"(Cut here; all of it is in " + f.itemPath(b), "T-n: start after T-m, T-k\n"} {
			if !strings.Contains(ask, s) {
				t.Fatalf("no %q in\n%s", s, ask)
			}
		}
	}
}

func TestTheAnswerLinesAboutTheBacklog(t *testing.T) {
	for line, want := range map[string]*judgement{
		"T-1: start":                            {Do: "start"},
		"- **T-1**: Start.":                     {Do: "start"},
		"1. `T-1: start`":                       {Do: "start"},
		"T-1: start: it is agreed":              {Do: "start"},
		"T-1: start after T-2":                  {Do: "start", After: []string{"T-2"}},
		"t-1: start after t-2, T-3 and T-4.":    {Do: "start", After: []string{"T-2", "T-3", "T-4"}},
		"T-1: start after T-2: it builds on it": {Do: "start", After: []string{"T-2"}},
		"T-1: keep: no design yet.":             {Do: "keep", Why: "no design yet."},
		"T-1: keep - no design yet":             {Do: "keep", Why: "no design yet"},
		"T-1: keep":                             {Do: "keep"},
		"T-1: close: T-2 did it":                {Do: "close", Why: "T-2 did it"},
		"T-1: keep: a\nT-1: close: b":           {Do: "close", Why: "b"},
		"T-1: start\nT-1: keep in mind that":    {Do: "start"},
		"T-1: start when T-2 is merged":         nil,
		"T-1: start: once T-2 is merged":        nil,
		"T-1: start after the release":          nil,
		"T-1: start after T-2 or later":         nil,
		"T-1: started":                          nil,
		"I would let T-1: start":                nil,
		"T-1 looks good":                        nil,
		"":                                      nil,
	} {
		got, ok := parseJudgements(line)["T-1"]
		if ok != (want != nil) || ok && !reflect.DeepEqual(got, *want) {
			t.Errorf("%q: %+v %v, want %+v", line, got, ok, want)
		}
	}
}

// rig-roll carries out each line, refuses what is the owner's, keeps the
// rest with a reason, and tells the owner in one message.
func TestTheLeadsAnswerAboutTheBacklogIsCarriedOut(t *testing.T) {
	f := idleTeam(t)
	a, b := later(t, f, "lead", "One", "Do one."), later(t, f, "lead", "Two", "Do two.")
	c, d := later(t, f, "lead", "Three", "Do three."), later(t, f, "lead", "Four", "Do four.")
	silent, bad := later(t, f, "lead", "Five", "Do five."), later(t, f, "lead", "Six", "Do six.")
	mine, mine2 := later(t, f, "owner", "Seven", "Do seven."), later(t, f, "owner", "Eight", "Do eight.")
	noWhy := later(t, f, "lead", "Nine", "Do nine.")
	said := answerBacklog(t, f, "Here goes.\nT-1: start\nT-2: start after T-1\nT-3: keep: it needs a design first.\nT-4: close: nobody needs it\nT-5: hm\nT-6: start after T-99\nT-7: start\nT-8: close: old\nT-9: close")
	if l := laneOfTask(f, a); l != LaneWaiting {
		t.Fatalf("%s in %s", a, l)
	}
	if it := item(t, f, b); it.Lane != LaneBlocked || !reflect.DeepEqual(it.Needs, []string{a}) || it.Kept != nil {
		t.Fatalf("%s: %s, needs %v", b, it.Lane, it.Needs)
	}
	if it := item(t, f, d); it.Lane != LaneDone || it.Ended != EndClosed || !strings.Contains(it.Summary, "nobody needs it") {
		t.Fatalf("%s: %s %q", d, it.Lane, it.Summary)
	}
	for id, want := range map[string]string{
		c: "it needs a design first.", silent: "the Lead gave no readable answer for it.",
		bad:   "the Lead would start it, but that did not work: There is no task T-99 to wait for.",
		mine:  "the Lead would start it, but you put it here, so only you do that.",
		mine2: "the Lead would close it, but you put it here, so only you do that. Its reason: old",
		noWhy: "the Lead would close it, but gave no reason."} {
		if got := keptWhy(t, f, id); got != want {
			t.Errorf("%s kept for %q, want %q", id, got, want)
		}
	}
	if n := item(t, f, bad).Needs; len(n) != 0 {
		t.Errorf("%s needs %v", bad, n)
	}
	if !strings.HasPrefix(said, "The line was empty, so the Lead went through the Backlog. Started: T-1, T-2 (after T-1). Closed: T-4 (nobody needs it). Stayed: T-3 (it needs a design first), T-5 (") || strings.Contains(said, "\n") {
		t.Fatalf("the owner reads %q", said)
	}
	if told := toldLead(f); !strings.Contains(told, "T-7 was not started: the owner put it in the Backlog") || !strings.Contains(told, "T-8 was not closed: the owner") || !strings.Contains(told, "ask_owner") {
		t.Fatalf("the Lead is told %q", told)
	}
	// The board card and the list say why it stays.
	for _, card := range f.Board().Tasks {
		if card.ID == c && card.Why != "Kept in the Backlog: it needs a design first." {
			t.Fatalf("card %+v", card)
		}
	}
	for _, s := range f.Items() {
		if s.ID == c && s.Summary != "Kept in the Backlog: it needs a design first." {
			t.Fatalf("summary %q", s.Summary)
		}
	}
	// Nothing is judged twice; a new request is, a new title is not.
	hand(t, f, a, LaneStopped, HandMove{})
	f.backlogAsk()
	f.EditTaskWith("lead", silent, TaskEdit{Title: "Backlog: five again"})
	f.backlogAsk()
	if backlogTurns(f) != 0 {
		t.Fatal("asked again with nothing new")
	}
	f.EditTaskWith("lead", c, TaskEdit{Add: "The design is there."})
	if it := item(t, f, c); it.Kept != nil || it.Summary != backlogText {
		t.Fatalf("still judged after the edit: %+v %q", it.Kept, it.Summary)
	}
	f.mu.Lock()
	due := idsOf(f.backlogDue())
	f.mu.Unlock()
	if !reflect.DeepEqual(due, []string{c}) {
		t.Fatalf("due %v", due)
	}
	// Out of the Backlog the reason goes, and it does not come back with it.
	hand(t, f, noWhy, LaneWaiting, HandMove{})
	hand(t, f, noWhy, LaneBacklog, HandMove{})
	if it := item(t, f, noWhy); it.Kept != nil || it.Filed != "owner" {
		t.Fatalf("back in the Backlog: %+v, filed by %s", it.Kept, it.Filed)
	}
}

// While the Lead is on the turn, a task the owner edits or moves is left
// alone, and the Lead's tools do not start or close the owner's task.
func TestTheBacklogMayChangeDuringTheTurn(t *testing.T) {
	f := idleTeam(t)
	edited, moved := later(t, f, "lead", "One", "Do one."), later(t, f, "lead", "Two", "Do two.")
	own, mended := later(t, f, "owner", "Three", "Do three."), later(t, f, "lead", "Four", "Do four.")
	tries := func() (errs []error) {
		_, e1 := f.MoveLane("lead", own, LaneWaiting, HandMove{Seen: LaneBacklog})
		_, e2 := f.StopTask("lead", own, "old")
		return []error{e1, e2, f.SetItemStateBy(own, "done", "the Lead", "old")}
	}
	said := endBacklog(t, f, leadResult{reply: "T-1: start\nT-2: start\nT-3: keep: asked the owner\nT-4: start"}, func() {
		f.EditTaskByOwner(edited, "", "Do not do one.")
		hand(t, f, moved, LaneDone, HandMove{})
		f.EditTaskWith("lead", mended, TaskEdit{Add: "More."})
		for i, err := range tries() {
			if err == nil || !strings.Contains(err.Error(), "only the owner starts or closes it") {
				t.Errorf("try %d: %v", i, err)
			}
		}
		// It asks the owner instead.
		if _, err := f.AskOwner("lead", "Start T-3?", nil, own); err != nil {
			t.Error(err)
		}
	})
	if it := item(t, f, edited); it.Lane != LaneBacklog || it.Kept != nil {
		t.Fatalf("edited: %s %+v", it.Lane, it.Kept)
	}
	if l := laneOfTask(f, moved); l != LaneDone {
		t.Fatalf("moved: %s", l)
	}
	if l := laneOfTask(f, mended); l != LaneWaiting {
		t.Fatalf("mended by the Lead: %s", l)
	}
	if said != "The line was empty, so the Lead went through the Backlog. Started: T-4. Stayed: T-3 (asked the owner)." {
		t.Fatalf("the owner reads %q", said)
	}
	// The owner's Yes leaves it there with its reason; then the Lead may.
	if err := f.Answer(pending(item(t, f, own)).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if keptWhy(t, f, own) != "asked the owner" {
		t.Fatal("the reason is gone")
	}
	if s := item(t, f, own).Summary; s != "Kept in the Backlog: asked the owner" {
		t.Fatalf("its line in the list after the answer: %q", s)
	}
	for _, card := range f.Board().Tasks {
		if card.ID == own && card.Why != "Kept in the Backlog: asked the owner" {
			t.Fatalf("card %+v", card)
		}
	}
	if err := tries()[0]; err != nil {
		t.Fatal(err)
	}
}

// A turn that failed, was stopped or came back empty judges nothing and
// comes again after a while; one that ends with auto mode off moves nothing.
func TestAFailedTurnAboutTheBacklogComesAgainLater(t *testing.T) {
	for _, res := range []leadResult{{err: fmt.Errorf("No credit.")}, {aborted: true, reply: "T-1: start"}, {reply: " "}} {
		f := idleTeam(t)
		id := later(t, f, "lead", "One", "Do one.")
		if said := endBacklog(t, f, res, nil); !strings.HasPrefix(said, "The Lead did not get through the Backlog: ") {
			t.Fatalf("the owner reads %q", said)
		}
		if it := item(t, f, id); it.Lane != LaneBacklog || it.Kept != nil {
			t.Fatalf("%+v: %s %+v", res, it.Lane, it.Kept)
		}
		f.backlogAsk()
		if backlogTurns(f) != 0 {
			t.Fatal("asked again at once")
		}
		f.mu.Lock()
		f.backlogAgain = time.Now().Add(-time.Second)
		f.mu.Unlock()
		f.backlogAsk()
		if backlogTurns(f) != 1 {
			t.Fatal("not asked again")
		}
	}
	f := idleTeam(t)
	id := later(t, f, "lead", "One", "Do one.")
	endBacklog(t, f, leadResult{reply: "T-1: start"}, func() { f.PatchConfig(ConfigPatch{Auto: ptr(false)}) })
	if it := item(t, f, id); it.Lane != LaneBacklog || it.Kept != nil {
		t.Fatalf("auto off: %s %+v", it.Lane, it.Kept)
	}
}

// Switching auto mode on asks, and so does opening the team with it on.
func TestAutoModeOnAndTheStartAskAboutTheBacklog(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: backlogMatch, Reply: "T-1: keep: not decided"})
	f := open(t, dir)
	later(t, f, "lead", "One", "Do one.")
	time.Sleep(200 * time.Millisecond)
	if len(backlogPrompts(t, log)) != 0 {
		t.Fatal("asked with auto mode off")
	}
	autoOn(t, f)
	waitFor(t, "T-1 kept", func() bool { return item(t, f, "T-1").Kept != nil })
	f.mu.Lock()
	f.items["T-1"].Kept = nil
	f.saveItem(f.items["T-1"])
	f.mu.Unlock()
	f.Close()
	f = open(t, dir)
	waitFor(t, "T-1 kept after the start", func() bool { return item(t, f, "T-1").Kept != nil })
	if n := len(backlogPrompts(t, log)); n != 2 {
		t.Fatalf("%d turns, want 2", n)
	}
}

// A rebuild and the turn do not hold each other up: one that waits is
// dropped, counts as no stage, and comes after the rebuild was called off.
func TestTheBacklogTurnAndARebuild(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	rules, note := heldNote(t, pitest.Rule{Match: backlogMatch, Reply: "T-1: keep: not decided"})
	log := pitest.Use(t, rules...)
	f := open(t, dir)
	autoOn(t, f)
	f.TellLead("slow note")
	waitFor(t, "the Lead on the note", func() bool { q := leadQueue(f); return len(q) == 1 && q[0].Running })
	later(t, f, "lead", "One", "Do one.")
	waitFor(t, "the turn waiting", func() bool { return backlogTurns(f) == 1 })
	f.SetDrain(true)
	if n := f.DrainStages(); n != 0 {
		t.Fatalf("the rebuild waits for %d stages", n)
	}
	note.Open()
	waitFor(t, "an empty queue", func() bool { return len(leadQueue(f)) == 0 && len(f.Busy()) == 0 })
	if len(backlogPrompts(t, log)) != 0 || item(t, f, "T-1").Kept != nil {
		t.Fatal("the Lead was asked during the drain")
	}
	f.SetDrain(false)
	waitFor(t, "T-1 kept", func() bool { return item(t, f, "T-1").Kept != nil })
}

// The night of Dec 23: auto mode on, tasks in the Backlog, the last task
// merges. The agreed work starts and merges without the owner; what stays
// makes no second turn, also after a restart, until its request changes.
func TestANightWithTasksInTheBacklog(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:1")
	git(t, dir, "checkout", "-q", "-b", "dev")
	build := func(id, title string) pitest.Rule {
		return pitest.Rule{Match: "# " + id + ": " + title + "\n\nStage \"build\"", Reply: "Built it.", Write: &pitest.Write{Path: id + ".txt", Text: id + "\n"}}
	}
	log := pitest.Use(t,
		pitest.Rule{Match: backlogMatch, Reply: "T-1: start\nT-2: start after T-1\nT-3: keep: no design yet\nT-4: start"},
		build("T-1", "One"), build("T-2", "Two"), build("T-5", "Last of the day"))
	f := open(t, dir)
	later(t, f, "lead", "One", "Do one.")
	later(t, f, "lead", "Two", "Do two.")
	later(t, f, "lead", "Three", "Do three.")
	later(t, f, "owner", "Four", "Do four.")
	f.PatchConfig(ConfigPatch{Check: ptr("true")})
	f.Say("lead", "Last of the day", "")
	autoOn(t, f)
	waitFor(t, "the night's work merged", func() bool {
		return item(t, f, "T-1").Ended == EndMerged && item(t, f, "T-2").Ended == EndMerged && item(t, f, "T-2").Result != nil
	})
	for _, id := range []string{"T-1", "T-2", "T-5"} {
		if _, err := os.Stat(filepath.Join(dir, id+".txt")); err != nil {
			t.Fatal(err)
		}
	}
	keptWhy(t, f, "T-3")
	keptWhy(t, f, "T-4")
	quiet := func(when string) {
		t.Helper()
		f.backlogAsk()
		time.Sleep(300 * time.Millisecond)
		if n := len(backlogPrompts(t, log)); n != 1 || backlogTurns(f) != 0 {
			t.Fatalf("%s: %d turns, want 1", when, n)
		}
	}
	quiet("all kept")
	f.Close()
	f = open(t, dir)
	quiet("after the restart")
	if _, err := f.EditTaskByOwner("T-3", "", "Do three, as designed."); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second turn", func() bool { return len(backlogPrompts(t, log)) == 2 && item(t, f, "T-3").Kept != nil })
	if p := backlogPrompts(t, log)[1]; !strings.Contains(p, "### T-3:") || strings.Contains(p, "### T-4:") {
		t.Fatalf("the second turn lists\n%s", p)
	}
}

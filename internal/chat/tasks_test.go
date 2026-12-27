package chat_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram/standin"
)

// taskStub is the teams' side of the tasks: one task per ref, and the news
// that was not yet taken over.
type taskStub struct {
	tasks    []string // "team: text", once per ref
	taskRefs []string
	taskErr  error
	stands   map[string]chat.Standing
	news     []chat.News
	figures  map[string]chat.Stats // by team (stats_test.go)
	asked    []string              // "team period"
	resumed  []string              // teams (pause_test.go)
}

func (s *hubStub) AddTask(team, text, ref string, pictures [][]byte) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.taskErr != nil {
		return "", false, s.taskErr
	}
	i := slices.Index(s.taskRefs, ref)
	if i < 0 {
		i = len(s.taskRefs)
		s.taskRefs = append(s.taskRefs, ref)
		s.tasks = append(s.tasks, team+": "+text)
	}
	if len(pictures) > 0 {
		s.taken = append(s.taken, joined(pictures))
	}
	return "T-" + strconv.Itoa(i+1), s.blind && len(pictures) > 0, nil
}

func (s *hubStub) Standing(team string) (chat.Standing, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.stands[team]
	return st, ok
}

func (s *hubStub) News() []chat.News {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.news)
}

func (s *hubStub) NewsSent(team, item, card string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.news = slices.DeleteFunc(s.news, func(n chat.News) bool { return n.Team == team && n.Item == item && n.Card == card })
}

func (s *hubStub) tell(n ...chat.News) {
	s.mu.Lock()
	s.news = append(s.news, n...)
	s.mu.Unlock()
	s.Changed()
}

func (s *hubStub) untold() int { return len(s.News()) }

func (s *hubStub) madeTasks() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.tasks)
}

// say sends words from the paired phone and gives the n-th message back.
func (r *rig) say(text string) string {
	r.t.Helper()
	n := len(r.tg.Sent())
	r.tg.Say(standin.From{Text: text})
	return r.sent(n + 1)[n]
}

func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Fatalf("%q does not say %q", text, p)
		}
	}
}

func TestTaskFromThePhoneGoesToTheChosenTeam(t *testing.T) {
	r := newRig(t, "Alpha", "Beta")
	r.pair()
	has(t, r.say("/task Fix it"), "Which team?")
	r.say("/team 2")
	has(t, r.say("/task Fix the typo\nOn the start page."), "T-1", "Beta")
	has(t, r.say("/task@standin_bot More"), "T-2")
	if got := r.hub.madeTasks(); !slices.Equal(got, []string{"beta: Fix the typo\nOn the start page.", "beta: More"}) {
		t.Fatalf("tasks: %q", got)
	}
	has(t, r.say("/task"), "/task", "what")
	r.hub.mu.Lock()
	r.hub.taskErr = errors.New("The team is held.")
	r.hub.mu.Unlock()
	has(t, r.say("/task Later"), "not added", "The team is held.")
	if len(r.hub.got()) != 0 || len(r.hub.madeTasks()) != 2 {
		t.Fatalf("the Lead got %q, tasks %q", r.hub.got(), r.hub.madeTasks())
	}
}

func TestATaskReadTwiceIsOneTask(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.tg.Fail("sendMessage", 0)
	r.tg.Say(standin.From{Text: "/task Once"})
	r.sent(2)
	r.b.Close()
	r.start()
	r.read()
	if got := r.hub.madeTasks(); len(got) != 1 {
		t.Fatalf("tasks: %q", got)
	}
}

func TestStatusNamesEveryTeamThenTheChosenOne(t *testing.T) {
	r := newRig(t, "Alpha", "Beta")
	var many []string
	for i := range 14 {
		many = append(many, "T-"+strconv.Itoa(i+10)+" waits")
	}
	r.hub.stands = map[string]chat.Standing{
		"alpha": {Cards: []string{"T-1 — Ask: Which one?"}},
		"beta":  {Running: []string{"T-2 Build it — build, Builder"}, Waiting: many, Spent: 1.5, Limit: 10, Held: true},
	}
	r.pair()
	has(t, r.say("/status"), "Alpha: 0 tasks running, 1 card waits on you", "Beta: 1 task running, 0 cards wait on you", "/team")
	r.say("/team 2")
	got := r.say("/status")
	has(t, got, "Alpha: 0 tasks", "Beta: 1 task", "Running:\n- T-2 Build it — build, Builder", "Waiting in line:", "- T-19 waits\n- and 4 more", "Waiting on you: nothing", "$1.50 of $10.00", "held")
	if strings.Contains(got, "T-20 waits") {
		t.Fatalf("the list is not capped: %q", got)
	}
	if len(r.hub.got()) != 0 {
		t.Fatalf("the Lead got %q", r.hub.got())
	}
}

func TestTheBotListsItsCommands(t *testing.T) {
	r := newRig(t, "Alpha")
	r.tg.Fail("setMyCommands", 500)
	r.pair()
	// The first call failed: the next round of the reader tries again.
	waitFor(t, "the menu", func() bool {
		return slices.Equal(r.tg.Commands(), []string{"status", "stats", "task", "team", "unpin", "help"})
	})
	for _, text := range []string{"/nope", "/Nope@standin_bot now", "/help", "/start"} {
		has(t, r.say(text), "/status", "/task", "/team shows", "/help")
	}
	r.tg.Say(standin.From{Text: "/tmp/x is full"})
	// The answer is the Lead's: no list came, and the words reached him.
	waitFor(t, "the path to reach the Lead", func() bool { return len(r.hub.got()) == 1 })
}

func news(how string) chat.News {
	return chat.News{Team: "alpha", TeamName: "Alpha", Item: "T-3", Key: "at-" + how, Task: "T-3 Find offers", How: how, Report: "Found three.", Result: "1. A\n2. B\n3. C"}
}

func TestTheReportsSetting(t *testing.T) {
	r := newRig(t, "Alpha", "Beta")
	r.pair()
	mine, other := news("done"), news("done")
	mine.Phone, mine.Item, mine.Task = true, "T-4", "T-4 From the phone"
	round := func(setting string, n int) []string {
		t.Helper()
		if err := r.b.SetReports(setting); err != nil {
			t.Fatal(err)
		}
		if got := r.b.Status().Reports; got != setting {
			t.Fatalf("setting %q", got)
		}
		before := len(r.tg.Sent())
		a, b := other, mine
		a.Key, b.Key = setting, setting
		r.hub.tell(a, b)
		waitFor(t, "the news to be taken", func() bool { return r.hub.untold() == 0 })
		r.read()
		got := r.sent(before)[before:]
		if len(got) != n+1 { // and the answer to /help
			t.Fatalf("%s: %q", setting, got)
		}
		return got[:n]
	}
	if got := r.b.Status().Reports; got != "phone" {
		t.Fatalf("at first: %q", got)
	}
	has(t, round("phone", 1)[0], "Alpha · Done", "T-4 From the phone", "Found three.")
	round("all", 2)
	round("none", 0)
	if err := r.b.SetReports("some"); err == nil {
		t.Fatal("any word was taken")
	}
	// Kept over a new bot.
	if err := r.b.SetToken(context.Background(), token); err != nil || r.b.Status().Reports != "none" {
		t.Fatalf("after a new token: %q, %v", r.b.Status().Reports, err)
	}
}

func TestNewsIsSentOnceAfterARestartToo(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	n := news("done")
	n.Phone = true
	r.tg.Fail("sendMessage", 0)
	r.hub.tell(n)
	r.sent(2)
	r.b.Close()
	r.hub.tell(n) // the team did not hear that it was taken
	r.start()
	waitFor(t, "the news to be taken", func() bool { return r.hub.untold() == 0 })
	r.read()
	if got := r.sent(3); len(got) != 3 {
		t.Fatalf("sent: %q", got)
	}
}

func TestAScheduleSendsItsResultWhateverTeamIsChosen(t *testing.T) {
	r := newRig(t, "Alpha", "Beta")
	r.pair()
	r.say("/team 2")
	if err := r.b.SetReports("none"); err != nil {
		t.Fatal(err)
	}
	sched := func(how string) chat.News {
		n := news(how)
		n.Send, n.Schedule, n.When = true, "S-1", "Every day at 08:00"
		return n
	}
	long := sched("done")
	long.Result = strings.Repeat("a line of the result\n", 500)
	n := len(r.tg.Sent())
	r.hub.tell(long)
	got := r.sent(n + 3)[n:]
	has(t, got[0], "Alpha, schedule S-1 (Every day at 08:00)", "T-3 Find offers")
	if strings.Contains(got[0], "Found three.") || strings.Count(strings.Join(got, ""), "a line of the result") != 500 {
		t.Fatalf("the whole result: %d pieces", len(got))
	}
	for _, c := range []struct{ how, says string }{
		{"failed", "failed"}, {"stopped", "was stopped"}, {"closed", "closed"}, {"waiting", "waits for you"}, {"done (not merged)", "not merged"},
	} {
		x := sched(c.how)
		if c.how != "done (not merged)" {
			x.Result = ""
		}
		x.Report = "Why it is so."
		before := len(r.tg.Sent())
		r.hub.tell(x)
		text := r.sent(before + 1)[before]
		has(t, text, "Alpha, schedule S-1", c.says)
		if c.how == "done (not merged)" {
			has(t, text, "1. A")
		} else {
			has(t, text, "Why it is so.")
		}
	}
}

func TestNewsWithoutAPhoneIsDropped(t *testing.T) {
	r := newRig(t, "Alpha")
	n := news("done")
	n.Send = true
	r.hub.tell(n)
	waitFor(t, "the news to be taken", func() bool { return r.hub.untold() == 0 })
	r.pair()
	r.read()
	if got := r.sent(2); len(got) != 2 {
		t.Fatalf("sent: %q", got)
	}
}

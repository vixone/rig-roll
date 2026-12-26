package hub

import (
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// A crew's progress shows on the task that was handed to it, and both Leads
// hear of a standstill once (factory/goalprogress.go).

// linesOf counts the lines of a task's story that hold words.
func linesOf(t *testing.T, f *factory.Factory, id, words string) (n int) {
	t.Helper()
	for _, b := range item(t, f, id).Blocks {
		if b.Who == "rig-roll" && strings.Contains(b.Text, words) {
			n++
		}
	}
	return n
}

func TestAHandedTaskNamesWhyTheCrewWaits(t *testing.T) {
	for _, c := range []struct {
		goal       factory.GoalFar
		card, want string
	}{
		{factory.GoalFar{}, "", "1 of 4"},
		{factory.GoalFar{Why: "This team is held."}, "", "1 of 4. This team is held"},
		{factory.GoalFar{Card: true}, "", "1 of 4, a card there waits for an answer"},
		{factory.GoalFar{Card: true}, "a card there waits for your answer", "1 of 4, a card there waits for your answer"},
	} {
		c.goal.Words = "1 of 4"
		if got := goalWords(factory.Theirs{LaneName: "Blocked", Goal: &c.goal}, c.card); got != c.want {
			t.Errorf("%+v: %q, want %q", c.goal, got, c.want)
		}
	}
}

func TestACrewsProgressAndStandstillShowOnTheHandedTask(t *testing.T) {
	const still, answer = "This goal stands still", "I stopped them by hand, so nothing is wrong."
	split, build := pitest.NewGate(t), pitest.NewGate(t)
	lead := pitest.NewGate(t)
	lead.Open()
	log := pitest.Use(t, append([]pitest.Rule{
		{Match: still, Reply: answer},
		{Match: "a team you gave work to", Until: lead.File},
	}, swarmRules(split, build)...)...)
	home := t.TempDir()
	g := &givingTeam{t: t, split: split, build: build, lead: lead, log: log, h: startHub(t, swarmOptions(home))}
	if _, err := g.h.Create(CreateRequest{Name: "A", Project: repo(t), Template: "workers"}); err != nil {
		t.Fatal(err)
	}
	g.a = g.h.Factory("a")
	out, err := g.h.MakeCrew("a", CrewRequest{Name: "Crew", Template: "swarm", Prompt: "Build what you are given."})
	if err != nil {
		t.Fatal(err)
	}
	g.crew = g.h.Factory(out.ID)
	startsWith(t, g.crew, true)
	if _, err := g.h.Hand("a", "Crew", nil, "The whole thing", "Build the whole thing"); err != nil {
		t.Fatal(err)
	}
	g.id = "T-1"
	g.planned()
	g.says("With Crew as T-1: 0 of 4 pieces done, ")
	g.says(" at work")
	once := func(words string) {
		t.Helper()
		waitFor(t, "the line "+words, func() bool { return linesOf(t, g.a, g.id, words) > 0 })
		if n := linesOf(t, g.a, g.id, words); n != 1 {
			t.Errorf("%d lines %q", n, words)
		}
	}
	once("Crew T-1 was split into 4 pieces.")

	// Its pieces are stopped by hand: no one is at work on the goal.
	pieces := item(t, g.crew, "T-1").Goal.Pieces
	for _, p := range pieces[:3] {
		if err := g.crew.SetItemState(p.Task, "done"); err != nil {
			t.Fatal(err)
		}
	}
	g.piecesStopped()
	waitFor(t, "the standstill to be told", func() bool {
		g.crew.LookForStill(time.Now())
		g.crew.LookForStill(time.Now().Add(11 * time.Minute))
		return item(t, g.crew, "T-1").Goal.Still != nil
	})
	once("Crew T-1 stands still: no member, check or merge has been at work on it since ")
	once("Crew's Lead about the standstill: " + answer)
	g.says("stands still since ")
	if !strings.Contains(g.a.QueueList(), "0 of 4 pieces done") {
		t.Errorf("task_list:\n%s", g.a.QueueList())
	}
	told := func() (n int) {
		t.Helper()
		return len(slices.DeleteFunc(promptsWith(g.log, "Its Lead answered"), func(p string) bool { return !strings.Contains(p, answer) }))
	}
	waitFor(t, "A's Lead to hear of it", func() bool { return told() > 0 })

	// A restart tells nothing twice.
	g.h.Close()
	g.h = startHub(t, swarmOptions(home))
	g.a, g.crew = g.h.Factory("a"), g.h.Factory("crew")
	g.crew.LookForStill(time.Now())
	g.crew.LookForStill(time.Now().Add(2 * time.Hour))
	g.h.handRound()
	once("Crew T-1 was split into 4 pieces.")
	once("stands still: ")
	once("Lead about the standstill: ")
	if n := len(promptsWith(g.log, still)); n != 1 {
		t.Errorf("%d standstill turns", n)
	}
	if n := told(); n != 1 {
		t.Errorf("A's Lead was told %d times", n)
	}

	for _, p := range pieces[:3] {
		if err := g.crew.SetItemState(p.Task, "open"); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "it to go on", func() bool {
		g.crew.LookForStill(time.Now())
		return !item(t, g.crew, "T-1").Goal.Still.Active
	})
	once("Crew T-1 goes on again.")
	g.build.Open()
	g.merged()
	once("Crew T-1 is finished.")
	for _, words := range []string{"A quarter of the pieces", "Half of the pieces", "Three quarters of the pieces"} {
		if n := linesOf(t, g.a, g.id, words); n > 1 {
			t.Errorf("%d lines %q", n, words)
		}
	}
}

package factory

import (
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

const taskLine = "test-builder-T-1"

// A stage's turn in a chat close to the limit starts in a fresh one, with a
// handover note only while the model's cache holds the chat; after a
// restart too, while the member's Pi is not running. The fake reports 2,000
// tokens after the first turn.
func TestAStageStartsFreshInAnAlmostFullChat(t *testing.T) {
	for _, c := range []struct {
		name        string
		limit       int
		stage, cold bool
		fresh, note bool
	}{
		{name: "above the line", limit: 2300, stage: true, fresh: true, note: true},
		{name: "above the line, cache run out", limit: 2300, stage: true, cold: true, fresh: true},
		{name: "over the limit, cache run out", limit: 2000, stage: true, cold: true, fresh: true},
		{name: "below the line", limit: 3000, stage: true},
		{name: "no limit", limit: 0, stage: true},
		{name: "not a stage", limit: 2300},
	} {
		for _, restart := range []bool{false, true} {
			name := c.name
			if restart {
				name += ", after a restart"
			}
			t.Run(name, func(t *testing.T) {
				dir := project(t, buildOnly, "builder:implement")
				log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply})
				f := openUnswept(t, dir)
				setHandover(t, f, c.limit)
				turn := func(text string) {
					m := f.Member("builder-1")
					m.useSession(taskLine, "", "the test")
					stage := ""
					if c.stage {
						stage = "T-1"
					}
					if _, _, err := m.askWith(text, nil, stage); err != nil {
						t.Fatal(err)
					}
				}
				turn("first")
				waitFor(t, "the size is kept", func() bool {
					f.mu.Lock()
					defer f.mu.Unlock()
					s := f.st.Sessions[taskLine]
					return s.Tokens == 2000 && !s.Called.IsZero()
				})
				if c.cold {
					f.mu.Lock()
					f.st.Sessions[taskLine].Called = time.Now().Add(-asideKeep - time.Minute)
					f.saveState()
					f.mu.Unlock()
				}
				if restart {
					f.Close()
					f = openUnswept(t, dir)
				}
				turn("second")

				list, steered := promptsOn(t, log, taskLine)
				last := list[len(list)-1]
				want := taskLine
				if c.fresh {
					want += ".1"
				}
				if last.sess != want || last.text != "second" {
					t.Fatalf("the second turn ran on %s with %q, want %s", last.sess, last.text, want)
				}
				if n := handovers(list); n != 0 && !c.note || n != 1 && c.note {
					t.Fatalf("%d handover notes asked for, want one: %v", n, c.note)
				}
				if steered {
					t.Fatal("something was steered into a turn")
				}
				if said := hasNote(f, "builder", "cache has run out"); said != (c.fresh && !c.note) {
					t.Fatalf("the chat says the cache has run out: %v", said)
				}
			})
		}
	}
}

// The whole way: a build stage for a member whose chat for the task is full
// runs on a fresh session from its first request, with the full brief.
func TestABuildStageInAFullChatGetsItsBriefInAFreshOne(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t)
	f := openUnswept(t, dir)
	f.mu.Lock()
	f.st.Sessions[taskLine] = &SessionState{ID: taskLine, Tokens: DefaultHandoverAt * 9 / 10}
	f.saveState()
	f.mu.Unlock()
	f.Close()
	f = openUnswept(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the build stage", func() bool {
		list, _ := promptsOn(t, log, taskLine)
		return len(list) > 0
	})
	list, steered := promptsOn(t, log, taskLine)
	if list[0].sess != taskLine+".1" || !strings.Contains(list[0].text, `Stage "build"`) {
		t.Fatalf("the first request went to %s:\n%s", list[0].sess, list[0].text)
	}
	if steered || handovers(list) != 0 {
		t.Fatalf("steered %v, handover notes %d", steered, handovers(list))
	}
}

// The Lead's turns keep the whole limit.
func TestTheLeadsStageKeepsItsChatBelowTheLimit(t *testing.T) {
	log := pitest.Use(t)
	f := heldOpen(t, project(t, buildOnly, "builder:implement"))
	setHandover(t, f, 2300)
	for _, text := range []string{"first", "second"} {
		if _, _, err := f.Member("lead").askTurn(text, nil, "", "", "T-1", ""); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := promptsOn(t, log, "test-lead")
	if len(list) != 2 || list[1].sess != "test-lead" || handovers(list) != 0 {
		t.Fatalf("the Lead was given %v", list)
	}
}

// A fresh session with no handover note is not told to go on from one.
func TestTheBriefSentAgainNamesOnlyANoteThatThereIs(t *testing.T) {
	f := heldOpen(t, project(t, buildOnly, "builder:implement"))
	m := f.Member("builder-1")
	f.mu.Lock()
	f.items["T-9"] = &Item{ID: "T-9", Kind: "task", Run: &Run{Asking: true, Brief: "THE BRIEF"}}
	f.mu.Unlock()
	for _, note := range []string{"", "NOTE"} {
		f.mu.Lock()
		m.sess().Handover = note
		f.mu.Unlock()
		got := f.withBrief(m, "T-9", "x")
		if !strings.Contains(got, "THE BRIEF") || strings.Contains(got, "handover note") != (note != "") {
			t.Fatalf("with the note %q:\n%s", note, got)
		}
	}
}

package factory

// Words between the Leads of two linked teams (T-338, teamwords.go).

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func TestTheDayOfTeamWordsOpensAgain(t *testing.T) {
	f := openTeam(t, soloTeam(t, ""))
	t.Cleanup(f.Close)
	f.mu.Lock()
	f.items["T-9"] = &Item{ID: "T-9", Title: "A thing", Away: &Away{Key: "k", Team: "b", Name: "B"}}
	f.mu.Unlock()
	day := time.Date(2026, 12, 26, 12, 0, 0, 0, time.Local)
	teamNow = func() time.Time { return day }
	t.Cleanup(func() { teamNow = time.Now })
	for range TeamDayLimit {
		if ok, _ := f.CountTeamWord("T-9", "k"); !ok {
			t.Fatal("refused within the limit")
		}
	}
	for i, want := range []bool{true, false} {
		if ok, first := f.CountTeamWord("T-9", "k"); ok || first != want {
			t.Fatalf("refusal %d: %v %v", i+1, ok, first)
		}
	}
	day = day.Add(24 * time.Hour)
	if ok, _ := f.CountTeamWord("T-9", "k"); !ok {
		t.Fatal("still refused the next day")
	}
}

func TestALinkedAgentAloneKeepsMessageMember(t *testing.T) {
	dir := soloTeam(t, "")
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	for _, linked := range []bool{false, true, false} {
		f.SetLinked(linked)
		f.mu.Lock()
		drops := f.droppedAlone()
		f.mu.Unlock()
		if got := !slices.Contains(drops, "message_member"); got != linked {
			t.Fatalf("linked %v: message_member kept %v", linked, got)
		}
		t.Setenv("RIGROLL_SKIP", strings.Join(drops, ","))
		said := extRunAs(t, true, "", `const m = tools.message_member; console.log(m ? m.description + " | " + m.parameters.properties.to.description : "none");`)
		if !linked {
			if said != "none" {
				t.Errorf("registered alone: %s", said)
			}
			continue
		}
		for _, no := range []string{"member of your", "ask a member", "builder"} {
			if strings.Contains(said, no) {
				t.Errorf("alone and linked, it says %q: %s", no, said)
			}
		}
		if !strings.Contains(said, "A linked team's name") {
			t.Errorf("to says: %s", said)
		}
	}
}

// promptSent waits until the Lead's prompt is marked as sent: only then is a
// team message steered, and no hub here tries a second time (saymeet.go).
func promptSent(t *testing.T, f *Factory) {
	t.Helper()
	lead := f.Member("lead")
	waitFor(t, "the Lead's prompt marked as sent", func() bool {
		lead.mu.Lock()
		defer lead.mu.Unlock()
		return lead.sending == nil
	})
}

// A message steered in as the Lead's turn ends is one Pi takes and no run
// reads: it goes again in the same turn, and never as a turn of its own too.
func TestAMessageSteeredAsTheLeadsTurnEndsArrivesOnce(t *testing.T) {
	gate := pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: "Say when you are ready", Reply: "Ready.", SettleUntil: gate.File})
	f := open(t, project(t, buildOnly, "builder:implement"))
	f.mu.Lock()
	f.items["T-9"] = &Item{ID: "T-9", Title: "A thing", Lane: LaneBacklog}
	f.mu.Unlock()
	f.TellLead("Say when you are ready")
	waitFor(t, "the turn settling", gate.Reached)
	promptSent(t, f)
	for i, text := range []string{"Use tabs.", "Name the file."} {
		if err := f.TakeTeamWord("T-9", "T-1", text, true, TeamWord{Key: fmt.Sprint("k", i), From: "A", To: "B"}); err != nil {
			t.Fatal(err)
		}
		sentOnce(t, log, "steer", text)
	}
	gate.Open()
	waitFor(t, "the Lead to have read them", func() bool {
		return len(f.Summary().LeadQueue) == 0 && !f.Member("lead").Busy()
	})
	for _, text := range []string{"Use tabs.", "Name the file."} {
		if got := sentAs(log, "prompt", text); len(got) != 1 || !strings.Contains(got[0], "Use tabs.") || !strings.Contains(got[0], "Name the file.") {
			t.Fatalf("%q prompted %d times, want once, both in one: %v", text, len(got), got)
		}
	}
	noErrors(t, f)
}

func TestALateTeamMessageLeavesTheLeadsAnswer(t *testing.T) {
	for name, tools := range map[string][]map[string]any{
		"words only":  nil,
		"a tool call": {{"name": "note_add", "args": map[string]any{"text": "tabs"}}},
	} {
		t.Run(name, func(t *testing.T) {
			gate := pitest.NewGate(t)
			log := pitest.Use(t, pitest.Rule{Match: "Say when you are ready", Reply: "Ready.", SettleUntil: gate.File},
				pitest.Rule{Match: "Use tabs.", Reply: "Noted.", Tools: tools})
			f := open(t, project(t, buildOnly, "builder:implement"))
			f.mu.Lock()
			f.items["T-9"] = &Item{ID: "T-9", Kind: "conversation", Title: "A thing", Lane: LaneBacklog}
			f.mu.Unlock()
			if _, err := f.Say("lead", "Say when you are ready", "T-9"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the turn settling", gate.Reached)
			promptSent(t, f)
			if err := f.TakeTeamWord("T-9", "T-1", "Use tabs.", true, TeamWord{Key: "k", From: "A", To: "B"}); err != nil {
				t.Fatal(err)
			}
			sentOnce(t, log, "steer", "Use tabs.")
			gate.Open()
			lead := f.Member("lead")
			waitFor(t, "the Lead to have read it", func() bool {
				return len(sentAs(log, "prompt", "Use tabs.")) == 1 && !lead.Busy()
			})
			var said []string
			f.mu.Lock()
			for _, b := range f.items["T-9"].Blocks {
				if b.Who == "lead" {
					said = append(said, b.Text)
				}
			}
			f.mu.Unlock()
			lead.mu.Lock()
			answer := lead.lastText
			lead.mu.Unlock()
			if answer != "Ready." || !slices.Equal(said, []string{"Ready."}) {
				t.Fatalf("the run's answer %q, on the task %q", answer, said)
			}
		})
	}
}

func TestAGoalAtItsLimitStillTakesATeamsMessage(t *testing.T) {
	log := pitest.Use(t)
	f := open(t, project(t, buildOnly, "builder:implement"))
	f.mu.Lock()
	f.items["T-8"] = &Item{ID: "T-8", Title: "A goal", Lane: LaneBacklog, Goal: &Goal{}, RestUntil: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
	f.items["T-9"] = &Item{ID: "T-9", Title: "A piece", Lane: LaneBacklog, PartOf: "T-8"}
	cut := f.heldTurn(&leadTurn{Task: "T-9", Kind: "team", Limited: true})
	f.mu.Unlock()
	if !cut {
		t.Fatal("a message the account's limit cut off is sent again during the rest")
	}
	if err := f.TakeTeamWord("T-9", "T-1", "Use tabs.", true, TeamWord{Key: "k", From: "A", To: "B"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the Lead to have read it", func() bool {
		return len(sentAs(log, "prompt", "Use tabs.")) == 1 && len(f.Summary().LeadQueue) == 0
	})
}

// The turn that reads a late message goes past its context limit: the
// handover note asked for then is the note, not one more answer to the team.
func TestALateTeamMessageLeavesTheHandoverNote(t *testing.T) {
	settle, more := pitest.NewGate(t), pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: "you are in a fresh session now", Reply: "Still ready."},
		pitest.Rule{Match: midStageMark, Reply: "NOTE: use tabs."},
		pitest.Rule{Match: "Say when you are ready", Reply: "Ready.", SettleUntil: settle.File},
		pitest.Rule{Match: "Use tabs.", Reply: "Noted.", Context: defaultHandoverAt + 1, Until: more.File})
	dir := project(t, buildOnly, "builder:implement")
	f := open(t, dir)
	f.mu.Lock()
	f.items["T-9"] = &Item{ID: "T-9", Title: "A thing", Lane: LaneBacklog}
	f.mu.Unlock()
	f.TellLead("Say when you are ready")
	waitFor(t, "the turn settling", settle.Reached)
	promptSent(t, f)
	if err := f.TakeTeamWord("T-9", "T-1", "Use tabs.", true, TeamWord{Key: "k", From: "A", To: "B"}); err != nil {
		t.Fatal(err)
	}
	sentOnce(t, log, "steer", "Use tabs.")
	settle.Open()
	waitFor(t, "the note asked for", func() bool { return len(sentAs(log, "steer", midStageMark)) == 1 })
	more.Open()
	waitFor(t, "the note in the fresh session's prompt", func() bool {
		files, _ := filepath.Glob(filepath.Join(dir, ".rig-roll", "run", "lead*.prompt.md"))
		for _, file := range files {
			if b, _ := os.ReadFile(file); strings.Contains(string(b), "NOTE: use tabs.") {
				return true
			}
		}
		return false
	})
}

package factory

// Words between the Leads of two linked teams (T-338, teamwords.go).

import (
	"slices"
	"strings"
	"testing"
	"time"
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
		prompt := f.composePrompt(f.member("solo"), f.work)
		drops := f.droppedAlone()
		f.mu.Unlock()
		if got := !slices.Contains(drops, "message_member"); got != linked {
			t.Fatalf("linked %v: message_member kept %v", linked, got)
		}
		if got := strings.Contains(prompt, "- message_member: write to the Lead of a team you share handed work with"); got != linked {
			t.Errorf("linked %v: the prompt names it %v:\n%s", linked, got, prompt)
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

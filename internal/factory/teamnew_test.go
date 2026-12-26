package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The Lead of the team on rig-roll's own checkout is offered team_new; no
// other Lead or member is, and an agent alone is not.
func TestOnlyTheLeadOfRigRollIsOfferedTeamNew(t *testing.T) {
	for _, can := range []bool{true, false} {
		dir := project(t, linear, "analyst:spec", "builder:implement")
		os.WriteFile(filepath.Join(DefDir(dir), "workers", "lead", "worker.md"),
			[]byte("---\nworkerRole: foreman\nx-rig-roll:\n  tools: [read, grep, find, ls]\n---\n## Role\n\nYou lead.\n"), 0o644)
		pitest.Use(t)
		f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, CanRebuild: can, Env: func(string) []string { return nil }})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(f.Close)
		f.SayWith("lead", "hello", "", nil, false)
		var args string
		waitFor(t, "the Lead started", func() bool {
			b, err := os.ReadFile(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-lead.args.json"))
			args = string(b)
			return err == nil
		})
		if f.MakesTeams() != can || strings.Contains(args, "team_new") != can {
			t.Fatalf("can=%v: %v, args %s", can, f.MakesTeams(), args)
		}
		f.mu.Lock()
		lead, analyst := f.member("lead"), f.member("analyst")
		pl, pa := f.composePrompt(lead, f.work), f.composePrompt(analyst, f.work)
		el, ea := strings.Join(f.memberEnv(lead), " "), strings.Join(f.memberEnv(analyst), " ")
		f.mu.Unlock()
		if strings.Contains(pl, "- team_new:") != can || strings.Contains(pa, "team_new") {
			t.Fatalf("can=%v: prompt line wrong", can)
		}
		if strings.Contains(el, "RIGROLL_MAKES_TEAMS=1") != can || strings.Contains(ea, "RIGROLL_MAKES_TEAMS") {
			t.Fatalf("can=%v: env: lead %q analyst %q", can, el, ea)
		}
		if can && !strings.Contains(pl, "New factory window") {
			t.Fatal("the prompt does not say where a key goes")
		}
		t.Setenv("RIGROLL_MAKES_TEAMS", map[bool]string{true: "1"}[can])
		has := extRunAs(t, true, "", `console.log(Object.keys(tools).join(","));`)
		if strings.Contains(","+has+",", ",team_new,") != can {
			t.Fatalf("can=%v: registered %s", can, has)
		}
	}
}

func TestSoloOnRigRollIsNotOfferedTeamNew(t *testing.T) {
	fakeOwnerPi(t, false, false)
	f, err := Open(Options{ID: "test", Name: "Test", Project: soloTeam(t, ""), TeamTools: true, CanRebuild: true, Env: func(string) []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.mu.Lock()
	p := f.composePrompt(f.member("solo"), f.work)
	f.mu.Unlock()
	if f.MakesTeams() || strings.Contains(p, "team_new") {
		t.Fatalf("Solo makes teams: %v", f.MakesTeams())
	}
}

// Only a turn the owner's own message started counts, not one a card's
// answer, a task or a second session is on.
func TestOwnerTurnIsHisOwnMessage(t *testing.T) {
	f := openTeam(t, project(t, linear, "analyst:spec", "builder:implement"))
	t.Cleanup(f.Close)
	for _, c := range []struct {
		turn LeadTurn
		want bool
	}{
		{LeadTurn{Kind: "owner", Owner: true, Running: true}, true},
		{LeadTurn{Kind: "owner", Owner: true}, false},
		{LeadTurn{Kind: "note", Owner: true, Running: true}, false},
		{LeadTurn{Kind: "gate", Running: true}, false},
		{LeadTurn{Kind: "owner", Owner: true, Running: true, Aside: true}, false},
	} {
		f.mu.Lock()
		f.st.LeadQueue = []*LeadTurn{&c.turn}
		f.mu.Unlock()
		got := f.OwnerTurn()
		f.mu.Lock()
		f.st.LeadQueue = nil
		f.mu.Unlock()
		if got != c.want {
			t.Errorf("%+v: %v", c.turn, got)
		}
	}
}

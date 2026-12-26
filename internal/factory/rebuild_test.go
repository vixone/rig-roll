package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The Lead of the team on rig-roll's own checkout gets hub_rebuild; nobody
// else does.
func TestOnlyTheLeadOfRigRollGetsHubRebuild(t *testing.T) {
	for _, can := range []bool{true, false} {
		dir := project(t, linear, "analyst:spec", "builder:implement")
		os.WriteFile(filepath.Join(DefDir(dir), "workers", "lead", "worker.md"),
			[]byte("---\nworkerRole: foreman\nx-rig-roll:\n  tools: [read, grep, find, ls]\n---\n## Role\n\nYou lead.\n"), 0o644)
		os.WriteFile(filepath.Join(DefDir(dir), "workers", "analyst", "worker.md"),
			[]byte("---\nworkerRole: spec\nx-rig-roll:\n  tools: [read, grep, find, ls]\n---\n## Role\n\nYou plan.\n"), 0o644)
		pitest.Use(t)
		f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, CanRebuild: can, Env: func(string) []string { return nil }})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(f.Close)
		f.SayWith("lead", "hello", "", nil, false)
		f.Say("analyst", "hello", "")
		args := func(m string) string {
			var b []byte
			waitFor(t, m+" started", func() bool {
				b, err = os.ReadFile(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-"+m+".args.json"))
				return err == nil
			})
			return string(b)
		}
		if a := args("lead"); strings.Contains(a, "hub_rebuild") != can {
			t.Fatalf("can=%v lead args: %s", can, a)
		}
		if a := args("analyst"); strings.Contains(a, "hub_rebuild") {
			t.Fatalf("the analyst got it: %s", a)
		}
		f.mu.Lock()
		lead, analyst := f.member("lead"), f.member("analyst")
		pl, pa := f.composePrompt(lead, f.work), f.composePrompt(analyst, f.work)
		el, ea := strings.Join(f.memberEnv(lead), " "), strings.Join(f.memberEnv(analyst), " ")
		f.mu.Unlock()
		if strings.Contains(pl, "hub_rebuild") != can || strings.Contains(pa, "hub_rebuild") {
			t.Fatalf("can=%v prompt line wrong", can)
		}
		if strings.Contains(el, "RIGROLL_CAN_REBUILD=1") != can || strings.Contains(ea, "RIGROLL_CAN_REBUILD") {
			t.Fatalf("can=%v env: lead %q analyst %q", can, el, ea)
		}
		if !strings.Contains(pl, "never in the middle of a task") && can {
			t.Fatal("the prompt does not say when to use it")
		}
		if strings.Contains(pl, SelfUpdateSentence) != can {
			t.Fatalf("can=%v: the prompt does not say auto mode updates rig-roll", can)
		}
	}
}

func TestBusyNamesWhoIsWorking(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	slow := pitest.NewGate(t)
	pitest.Use(t, pitest.Rule{Match: "slow", Reply: "done", Until: slow.File})
	f := open(t, dir)
	if b := f.Busy(); len(b) != 0 {
		t.Fatalf("busy at start: %v", b)
	}
	f.SayWith("builder", "slow", "", nil, false)
	waitFor(t, "builder busy", func() bool {
		b := f.Busy()
		return len(b) == 1 && strings.Contains(b[0], "is working")
	})
	slow.Open()
	waitFor(t, "idle again", func() bool { return len(f.Busy()) == 0 })
}

func TestTellLeadReachesTheLeadAndShowsOnThePage(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	f.TellLead("rig-roll was rebuilt and restarted at 10:00, now at abc1234.")
	waitFor(t, "the Lead got it", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), "rig-roll was rebuilt and restarted at 10:00")
	})
	found := false
	for _, e := range f.Since(0) {
		if e.Kind == "note" && e.Member == "lead" && strings.Contains(e.Text, "now at abc1234") {
			found = true
		}
	}
	if !found {
		t.Fatal("the page does not show the line")
	}
}

func TestToolsExtensionGatesHubRebuild(t *testing.T) {
	s := string(toolsExtension)
	gate, tool := strings.Index(s, `process.env.RIGROLL_CAN_REBUILD === "1"`), strings.Index(s, `name: "hub_rebuild"`)
	if gate < 0 || tool < gate {
		t.Fatal("hub_rebuild is not behind RIGROLL_CAN_REBUILD")
	}
}

// T-125: the Lead file of the team on rig-roll itself says it too.
func TestTheLeadFileSaysAutoModeUpdatesRigRoll(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "factory", "workers", "lead", "worker.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), SelfUpdateSentence) {
		t.Fatal("factory/workers/lead/worker.md lacks the self-update sentence")
	}
}

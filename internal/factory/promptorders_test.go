package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The Lead reads one order about gates: with auto mode off it writes their
// questions, with auto mode on nothing speaks of them (T-350).
func TestTheLeadsPromptGivesOneOrderAboutGates(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, CanRebuild: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	prompt := func(auto bool) string {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.st.Config.Auto = auto
		return f.composePrompt(f.member("lead"), f.work)
	}
	on, off := prompt(true), prompt(false)
	t.Logf("auto on:\n%s\nauto off:\n%s", on, off)
	if strings.Contains(on, "gate") {
		t.Error("with auto mode on the Lead's prompt still speaks of gates")
	}
	if want := "write questions for the owner at the blueprint's gates"; !strings.Contains(off, want) {
		t.Errorf("with auto mode off the Lead's prompt lacks %q", want)
	}
	for _, p := range []string{on, off} {
		if strings.Contains(p, "when no stage is running") || !strings.Contains(p, "You may call it while stages run") {
			t.Error("the hub_rebuild line does not agree with the tool")
		}
	}
}

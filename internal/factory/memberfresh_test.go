package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// Each member has its own fresh-start number (T-281).

// freshAt sets one member's fresh-start number.
func freshAt(t *testing.T, f *Factory, member string, at int) {
	t.Helper()
	if err := f.PatchMember(member, MemberPatch{HandoverAt: &at}); err != nil {
		t.Fatal(err)
	}
}

func freshNumbers(f *Factory) map[string]int {
	out := map[string]int{}
	for _, m := range f.Members() {
		out[m.Name] = m.HandoverAt
	}
	return out
}

func TestEachMemberKeepsItsOwnFreshStart(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement:2:2")
	pitest.Use(t)
	f := open(t, dir)
	freshAt(t, f, "builder", 1000)
	freshAt(t, f, "lead", 0)
	want := func() {
		t.Helper()
		if n := freshNumbers(f); n["builder"] != 1000 || n["lead"] != 0 || n["analyst"] != DefaultHandoverAt {
			t.Fatalf("numbers: %v", n)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, name := range []string{"builder-1", "builder-2"} {
			if at := f.member(name).state().handoverAt(); at != 1000 {
				t.Fatalf("%s starts fresh at %d", name, at)
			}
		}
	}
	want()
	// A negative number is refused, and nothing else of the patch is kept.
	bad, other := -1, "Somebody"
	if err := f.PatchMember("builder", MemberPatch{HandoverAt: &bad, DisplayName: &other}); err == nil {
		t.Fatal("-1 was taken")
	}
	want()
	if name := f.Members()[2].DisplayName; name == other {
		t.Fatal("the refused patch renamed the member")
	}
	f.Close()
	f = open(t, dir)
	want()
}

// A team from before had one number: every member takes it over, and a
// member added later starts with the default.
func TestTheTeamsNumberIsCarriedOverToItsMembers(t *testing.T) {
	for _, old := range []int{0, 90000, DefaultHandoverAt} {
		dir := project(t, linear, "analyst:spec", "builder:implement")
		pitest.Use(t)
		f := open(t, dir)
		f.Close()
		path := filepath.Join(dir, ".rig-roll", "state.json")
		read := func() map[string]any {
			var st map[string]any
			b, _ := os.ReadFile(path)
			if err := json.Unmarshal(b, &st); err != nil {
				t.Fatal(err)
			}
			return st
		}
		st := read()
		st["config"].(map[string]any)["handoverTokens"] = old
		b, _ := json.Marshal(st)
		os.WriteFile(path, b, 0o600)

		f = open(t, dir)
		for name, n := range freshNumbers(f) {
			if n != old {
				t.Fatalf("team %d: %s starts fresh at %d", old, name, n)
			}
		}
		f.Close()
		// A member added later.
		os.MkdirAll(filepath.Join(DefDir(dir), "workers", "tester"), 0o755)
		os.WriteFile(filepath.Join(DefDir(dir), "workers", "tester", "worker.md"), []byte("---\nworkerRole: review\n---\n## Role\n\nYou test.\n"), 0o644)
		f = open(t, dir)
		if n := freshNumbers(f); n["tester"] != DefaultHandoverAt || n["builder"] != old {
			t.Fatalf("team %d: %v", old, n)
		}
		f.Close()
		if v, ok := read()["config"].(map[string]any)["handoverTokens"]; ok {
			t.Fatalf("the team's number is still saved: %v", v)
		}
	}
}

func TestEachMemberStartsFreshAtItsOwnNumberAfterATurn(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: "NOTE: nothing open."})
	f := heldOpen(t, dir)
	freshAt(t, f, "analyst", 2300) // the fake reports 1,000 more tokens per turn
	for _, name := range []string{"analyst", "builder"} {
		for _, text := range []string{"first", "second", "third"} {
			if _, _, err := f.Member(name).ask(text); err != nil {
				t.Fatal(err)
			}
		}
	}
	if list, _ := promptsOn(t, log, "test-analyst"); handovers(list) == 0 {
		t.Fatalf("analyst never started fresh: %v", list)
	}
	if list, _ := promptsOn(t, log, "test-builder"); handovers(list) != 0 {
		t.Fatalf("builder started fresh on the analyst's number: %v", list)
	}
}

func TestEachMemberStartsFreshAtItsOwnNumberBeforeAStage(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := openUnswept(t, dir)
	freshAt(t, f, "analyst", 100000)
	freshAt(t, f, "builder", 200000)
	f.mu.Lock()
	for _, line := range []string{"test-analyst-T-1", taskLine} {
		f.st.Sessions[line] = &SessionState{ID: line, Tokens: 90000} // 90% and 45%
	}
	f.saveState()
	f.mu.Unlock()
	f.Close()
	f = openUnswept(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the build stage", func() bool {
		list, _ := promptsOn(t, log, taskLine)
		return len(list) > 0
	})
	if list, _ := promptsOn(t, log, "test-analyst-T-1"); len(list) == 0 || list[0].sess != "test-analyst-T-1.1" {
		t.Fatalf("analyst's first request: %v", list)
	}
	if list, _ := promptsOn(t, log, taskLine); list[0].sess != taskLine {
		t.Fatalf("builder's first request went to %s", list[0].sess)
	}
}

func TestEachMemberStartsFreshAtItsOwnNumberInTheMiddleOfAStage(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	plan := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: "you are in a fresh session now", Reply: "Planned it."},
		pitest.Rule{Match: midStageMark, Reply: "NOTE: half of it is planned."},
		pitest.Rule{Match: `Stage "understand"`, Reply: "An answer from before the note.", Context: 100000, Until: plan.File},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Context: 100000, DelayMs: 400})
	f := open(t, dir)
	freshAt(t, f, "analyst", 50000)
	freshAt(t, f, "builder", 150000)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the analyst asked for a note", func() bool {
		_, steered := promptsOn(t, log, "test-analyst-T-1")
		return steered
	})
	plan.Open()
	waitFor(t, "the build's hand-over", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		it := f.items["T-1"]
		return it != nil && it.Run != nil && strings.Contains(it.Run.Handover, "Built it.")
	})
	if _, steered := promptsOn(t, log, "test-analyst-T-1"); !steered {
		t.Fatal("the analyst, past its number, was not asked for a note")
	}
	if _, steered := promptsOn(t, log, taskLine); steered {
		t.Fatal("the builder, under its number, was asked for a note")
	}
}

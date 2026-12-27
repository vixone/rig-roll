package factory

import (
	"encoding/json"
	"slices"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// startArgs is what the fake Pi of a member was last started with.
func startArgs(t *testing.T, dir, member string) []string {
	t.Helper()
	var a struct{ Args []string }
	json.Unmarshal([]byte(piArgs(t, dir, member)), &a)
	return a.Args
}

func hasPair(args []string, k, v string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == k && args[i+1] == v {
			return true
		}
	}
	return false
}

func TestThinkingLevelsFollowTheModel(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, DefaultModel: "anthropic/claude-haiku-4-5"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	if _, err := f.LiveModel("analyst"); err != nil {
		t.Fatal(err)
	}
	if lv := roleInfo(t, f, "analyst").ThinkingLevels; len(lv) == 0 || slices.Contains(lv, "xhigh") {
		t.Fatalf("haiku levels %v", lv)
	}
	sonnet := "anthropic/claude-sonnet-4-5"
	if err := f.PatchMember("analyst", MemberPatch{Model: &sonnet}); err != nil {
		t.Fatal(err)
	}
	if lv := roleInfo(t, f, "analyst").ThinkingLevels; !slices.Contains(lv, "xhigh") {
		t.Fatalf("sonnet levels %v", lv)
	}
	x := "xhigh"
	if err := f.PatchMember("analyst", MemberPatch{Thinking: &x}); err != nil {
		t.Fatal(err)
	}
	if got := roleInfo(t, f, "analyst").Thinking; got != "xhigh" {
		t.Fatalf("thinking %q", got)
	}
	// Back on a model without xhigh: Pi lowers the level and so does rig-roll.
	haiku := "anthropic/claude-haiku-4-5"
	if err := f.PatchMember("analyst", MemberPatch{Model: &haiku}); err != nil {
		t.Fatal(err)
	}
	in := roleInfo(t, f, "analyst")
	if slices.Contains(in.ThinkingLevels, "xhigh") || in.Thinking != "high" {
		t.Fatalf("after haiku: levels %v thinking %q", in.ThinkingLevels, in.Thinking)
	}
	bad := "fast"
	if err := f.PatchMember("analyst", MemberPatch{Thinking: &bad}); err == nil {
		t.Fatal("an unknown level was taken")
	}
}

func TestThinkingSurvivesRestart(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, DefaultModel: "anthropic/claude-sonnet-4-5"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.LiveModel("analyst"); err != nil {
		t.Fatal(err)
	}
	x := "xhigh"
	if err := f.PatchMember("analyst", MemberPatch{Thinking: &x}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	f = open(t, dir)
	if got := roleInfo(t, f, "analyst").Thinking; got != "xhigh" {
		t.Fatalf("thinking after restart %q", got)
	}
	if _, err := f.LiveModel("analyst"); err != nil {
		t.Fatal(err)
	}
	if a := startArgs(t, dir, "analyst"); !hasPair(a, "--thinking", "xhigh") {
		t.Fatalf("start args %v", a)
	}
	in := roleInfo(t, f, "analyst")
	if in.Thinking != "xhigh" || !slices.Contains(in.ThinkingLevels, "xhigh") {
		t.Fatalf("after start: %q %v", in.Thinking, in.ThinkingLevels)
	}
}

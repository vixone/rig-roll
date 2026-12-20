package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func infoOf(t *testing.T, f *Factory, name string) MemberInfo {
	t.Helper()
	for _, m := range f.Members() {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("no member %s", name)
	return MemberInfo{}
}

// startArgs is what the fake Pi of a member was last started with.
func startArgs(t *testing.T, dir, member string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-"+member+".args.json"))
	if err != nil {
		t.Fatalf("no start of %s: %v", member, err)
	}
	var a struct{ Args []string }
	json.Unmarshal(b, &a)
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
	if lv := infoOf(t, f, "analyst").ThinkingLevels; len(lv) == 0 || slices.Contains(lv, "xhigh") {
		t.Fatalf("haiku levels %v", lv)
	}
	sonnet := "anthropic/claude-sonnet-4-5"
	if err := f.PatchMember("analyst", MemberPatch{Model: &sonnet}); err != nil {
		t.Fatal(err)
	}
	if lv := infoOf(t, f, "analyst").ThinkingLevels; !slices.Contains(lv, "xhigh") {
		t.Fatalf("sonnet levels %v", lv)
	}
	x := "xhigh"
	if err := f.PatchMember("analyst", MemberPatch{Thinking: &x}); err != nil {
		t.Fatal(err)
	}
	if got := infoOf(t, f, "analyst").Thinking; got != "xhigh" {
		t.Fatalf("thinking %q", got)
	}
	// Back on a model without xhigh: Pi lowers the level and so does rig-roll.
	haiku := "anthropic/claude-haiku-4-5"
	if err := f.PatchMember("analyst", MemberPatch{Model: &haiku}); err != nil {
		t.Fatal(err)
	}
	in := infoOf(t, f, "analyst")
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
	if got := infoOf(t, f, "analyst").Thinking; got != "xhigh" {
		t.Fatalf("thinking after restart %q", got)
	}
	if _, err := f.LiveModel("analyst"); err != nil {
		t.Fatal(err)
	}
	if a := startArgs(t, dir, "analyst"); !hasPair(a, "--thinking", "xhigh") {
		t.Fatalf("start args %v", a)
	}
	in := infoOf(t, f, "analyst")
	if in.Thinking != "xhigh" || !slices.Contains(in.ThinkingLevels, "xhigh") {
		t.Fatalf("after start: %q %v", in.Thinking, in.ThinkingLevels)
	}
}

// An older state.json has a model and one of the four old levels, and no
// levels; it loads as it is.
func TestOldMemberStateLoads(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	f.Close()
	p := filepath.Join(dir, ".rig-roll", "state.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]any
	json.Unmarshal(b, &st)
	st["members"].(map[string]any)["analyst"] = map[string]any{"worker": "analyst", "displayName": "Analyst",
		"model": map[string]any{"provider": "anthropic", "id": "claude-haiku-4-5"}, "thinking": "low", "sessionId": "test-analyst", "cost": 0}
	b, _ = json.Marshal(st)
	os.WriteFile(p, b, 0o644)
	f = open(t, dir)
	in := infoOf(t, f, "analyst")
	if in.Thinking != "low" || in.Model != "anthropic/claude-haiku-4-5" {
		t.Fatalf("loaded %q %q", in.Thinking, in.Model)
	}
	if len(in.ThinkingLevels) != 0 {
		t.Fatalf("levels before Pi has started %v", in.ThinkingLevels)
	}
	if _, err := f.LiveModel("analyst"); err != nil {
		t.Fatal(err)
	}
	if a := startArgs(t, dir, "analyst"); !hasPair(a, "--thinking", "low") {
		t.Fatalf("start args %v", a)
	}
}

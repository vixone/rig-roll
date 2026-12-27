package factory

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/skills"
	"rigroll/internal/store"
)

// slopSkill is what Pi gets with --skill for slop-check.
func slopSkill(dir string) string {
	return filepath.Join(dir, ".rig-roll", "run", "skills", "slop-check")
}

// hasSlop starts a member's Pi afresh and says whether it got slop-check.
func hasSlop(t *testing.T, f *Factory, dir, member string) bool {
	t.Helper()
	argsNow(t, f, dir, member) // leaves slop-check out of what it gives
	return strings.Contains(piArgs(t, dir, member), `"--skill","`+slopSkill(dir)+`"`)
}

// Every member of a team made before rig-roll carried slop-check has it, with
// no line in the team's files, and its files are written beside each other.
// Switched off for one member it stays off after a restart, for that one only.
func TestEveryMemberGetsSlopCheck(t *testing.T) {
	dir := webTeam(t)
	if err := store.WriteJSON(filepath.Join(dir, ".rig-roll", "state.json"), map[string]any{"format": FileFormat, "switchesInFolder": true,
		"members": map[string]any{"analyst": map[string]any{"worker": "analyst", "toolsOff": []string{"grep"}}}}); err != nil {
		t.Fatal(err)
	}
	pitest.Use(t)
	f := openTeam(t, dir)
	for _, m := range []string{"lead", "analyst", "builder"} {
		if !hasSlop(t, f, dir, m) {
			t.Fatalf("%s did not get slop-check: %s", m, piArgs(t, dir, m))
		}
		info := memberOf(f, m)
		if !slices.Contains(info.Skills, "slop-check") || !strings.Contains(info.BuiltinSkills["slop-check"], "junk") {
			t.Fatalf("Settings shows %s %v, built in %v", m, info.Skills, info.BuiltinSkills)
		}
	}
	files := skills.BuiltinFiles("slop-check")
	if len(files) < 2 {
		t.Fatalf("%d files", len(files))
	}
	for name, want := range files {
		if got, err := os.ReadFile(filepath.Join(slopSkill(dir), name)); err != nil || string(got) != string(want) {
			t.Fatalf("%s as written: %v", name, err)
		}
	}
	off := []string{"skill:slop-check"}
	if err := f.PatchMember("builder", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	g := openTeam(t, dir)
	t.Cleanup(g.Close)
	if hasSlop(t, g, dir, "builder") {
		t.Fatalf("slop-check came back after a restart: %s", piArgs(t, dir, "builder"))
	}
	if !hasSlop(t, g, dir, "lead") {
		t.Fatal("the Lead lost slop-check")
	}
}

func TestATeamOfOneGetsSlopCheck(t *testing.T) {
	fakeOwnerPi(t, false, false)
	dir := soloTeam(t, "")
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	if !hasSlop(t, f, dir, "solo") {
		t.Fatalf("no slop-check: %s", piArgs(t, dir, "solo"))
	}
}

// A team whose work ends in a report has no code to clean.
func TestAReportTeamGetsNoSlopCheck(t *testing.T) {
	dir := webTeam(t)
	file := filepath.Join(DefDir(dir), "factory.yaml")
	def, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(file, append(def, "x-rig-roll:\n  ends: report\n"...), 0o644)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	if !f.def.Report {
		t.Fatal("the team does not end in a report")
	}
	if hasSlop(t, f, dir, "builder") || slices.Contains(memberOf(f, "builder").Skills, "slop-check") {
		t.Fatalf("a report team got slop-check: %s", piArgs(t, dir, "builder"))
	}
}

// A slop-check the owner added himself is loaded in place of rig-roll's: Pi
// loads only one skill of a name.
func TestAnAddedSlopCheckStandsInForTheBuiltIn(t *testing.T) {
	dir, home := webTeam(t), t.TempDir()
	pitest.Use(t)
	f := openWithHome(t, dir, home)
	// Added before rig-roll carried one, which it now refuses.
	f.mu.Lock()
	f.st.AddedSkills = []*addedSkill{{SkillRow: SkillRow{Name: "slop-check"}, Folder: "own", Roles: []string{"builder"}}}
	f.mu.Unlock()
	if m := memberOf(f, "builder"); slices.Contains(m.Skills, "slop-check") || len(m.AddedSkills) != 1 {
		t.Fatalf("the builder: built in %v, added %v", m.Skills, m.AddedSkills)
	}
	_, err := f.ReadSkill(context.Background(), skills.Request{From: skillText("slop-check")}, "lead")
	if err == nil || !strings.Contains(err.Error(), "already has a skill called slop-check") {
		t.Fatalf("adding one beside the built-in: %v", err)
	}
}

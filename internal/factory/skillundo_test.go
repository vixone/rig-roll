package factory

import (
	"context"
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/skills"
)

// Undo puts back the files and the commit a Remove took, with its switch as it
// was, and fetches nothing.
func TestARemovedSkillCanBePutBack(t *testing.T) {
	repo := skillRepo(t, map[string]string{"skills/tidy/SKILL.md": skillText("tidy")})
	dir, home := project(t, linear, "analyst:spec", "builder:implement"), t.TempDir()
	pitest.Use(t)
	f := openWithHome(t, dir, home)
	add := func(members ...string) skills.Request {
		t.Helper()
		r := look(t, f, "ann/tools/tidy", members[0])
		if _, err := f.AddSkill(context.Background(), r, members); err != nil {
			t.Fatal(err)
		}
		return r
	}
	refused := func(member, want string) {
		t.Helper()
		if err := f.UndoSkill(member, "tidy"); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%v, want %q", err, want)
		}
	}
	refused("builder", "nothing to undo")
	r := add("builder", "analyst")
	before := memberOf(f, "builder").AddedSkills[0]
	// The repository is gone: nothing can be fetched again.
	if err := os.RemoveAll(repo); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"analyst", "builder"} {
		if err := f.RemoveSkill(m, "tidy"); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []string{"builder", "analyst"} {
		if err := f.UndoSkill(m, "tidy"); err != nil {
			t.Fatal(err)
		}
	}
	if after := memberOf(f, "builder").AddedSkills; len(after) != 1 || after[0] != before || after[0].Commit != r.Commit {
		t.Fatalf("put back: %+v, was %+v", after, before)
	}
	main := skills.Main(home, "github.com/ann/tools/skills/tidy@"+r.Commit)
	for _, m := range []string{"builder", "analyst"} {
		if got := strings.Join(argsNow(t, f, dir, m), " "); got != main {
			t.Fatalf("%s: %q", m, got)
		}
	}
	refused("builder", "nothing to undo")
	// Switched off stays off.
	off := []string{"skill:tidy"}
	if err := f.PatchMember("builder", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	if err := f.RemoveSkill("builder", "tidy"); err != nil {
		t.Fatal(err)
	}
	if err := f.UndoSkill("builder", "tidy"); err != nil {
		t.Fatal(err)
	}
	if got := argsNow(t, f, dir, "builder"); len(got) != 0 {
		t.Fatalf("it was off: %v", got)
	}
	// Another of the name is in its place.
	if err := f.RemoveSkill("builder", "tidy"); err != nil {
		t.Fatal(err)
	}
	other := skills.Request{From: skillText("tidy")}
	s, err := f.ReadSkill(context.Background(), other, "builder")
	if err != nil {
		t.Fatal(err)
	}
	other.Hash = s.Hash
	if _, err := f.AddSkill(context.Background(), other, []string{"builder"}); err != nil {
		t.Fatal(err)
	}
	refused("builder", "Builder has a skill called tidy again")
	// Until rig-roll stops.
	if err := f.RemoveSkill("analyst", "tidy"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	f = openWithHome(t, dir, home)
	refused("analyst", "only until it stops")
}

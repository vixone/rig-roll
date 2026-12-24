package factory

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// argsNoModel is restarted without the model: a member's later starts name the
// one its first turn reported, whenever that turn ended.
func argsNoModel(t *testing.T, f *Factory, dir, m string) string {
	t.Helper()
	return regexp.MustCompile(`"--(model|thinking)","[^"]*",`).ReplaceAllString(restarted(t, f, dir, m), "")
}

// switchExtras sets what a member has switched off.
func switchExtras(t *testing.T, f *Factory, member string, off ...string) {
	t.Helper()
	if err := f.PatchMember(member, MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
}

func promptOf(f *Factory, member string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.composePrompt(f.member(member), f.work)
}

// Web search switched off for one member: its Pi starts without the package
// and its tools, the others do not change, and switching it on brings all
// back, with a single tool that was off still off.
func TestAPackageSwitchedOffLeavesTheMembersPi(t *testing.T) {
	_, pkg := fakeOwnerPi(t, false, true)
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	// The builder has all of Pi's tools, the Lead a --tools allowlist.
	before := map[string]string{}
	for _, m := range []string{"builder", "lead"} {
		switchExtras(t, f, m, "source_check")
		before[m] = argsNoModel(t, f, dir, m)
		if !strings.Contains(before[m], `"-e","`+pkg+`"`) || !strings.Contains(before[m], `"--exclude-tools","source_check"`) {
			t.Fatalf("%s before: %s", m, before[m])
		}
	}
	for _, m := range []string{"builder", "lead"} {
		switchExtras(t, f, m, "source_check", "extra:web")
		a := argsNoModel(t, f, dir, m)
		if strings.Contains(a, "pi-web-access") || strings.Contains(a, "extra:") {
			t.Fatalf("%s off: %s", m, a)
		}
		if want := `"--exclude-tools","source_check,web_search,fetch_content,get_search_content,web_enable"`; !strings.Contains(a, want) {
			t.Fatalf("%s off, excluded: %s", m, a)
		}
		if i := strings.Index(a, `"--tools","`); i >= 0 {
			allow, _, _ := strings.Cut(a[i+len(`"--tools","`):], `"`)
			for _, n := range WebToolNames {
				if slices.Contains(strings.Split(allow, ","), n) {
					t.Fatalf("%s off, allowed: %s", m, a)
				}
			}
		}
		if p := promptOf(f, m); strings.Contains(p, "web_search") {
			t.Fatalf("%s's prompt speaks of web: %s", m, p)
		}
		if m == "builder" {
			if a := argsNoModel(t, f, dir, "lead"); a != before["lead"] {
				t.Fatalf("the Lead changed with the builder's switch:\n%s\n%s", before["lead"], a)
			}
		}
		if r := rowOf(f, m, "web"); !r.Ready || r.From != "pi-web-access · from your Pi" || !slices.Equal(r.Tools, WebToolNames) {
			t.Fatalf("the row while off: %+v", r)
		}
		switchExtras(t, f, m, "source_check")
		if a := argsNoModel(t, f, dir, m); a != before[m] {
			t.Fatalf("%s on again:\n%s\n%s", m, before[m], a)
		}
	}
}

// Mock pages switched off: no impeccable skill, no design tool, and design
// answers no call.
func TestMockPagesSwitchedOffTakeTheSkillAndTheTool(t *testing.T) {
	skill := fakeImpeccable(t)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	before := argsNoModel(t, f, dir, "lead")
	switchExtras(t, f, "lead", "extra:design")
	a := argsNoModel(t, f, dir, "lead")
	if strings.Contains(a, skill) || strings.Contains(a, "extra:") || strings.Contains(a, ",design") || !strings.Contains(a, `"--exclude-tools","design"`) {
		t.Fatalf("off: %s", a)
	}
	if p := promptOf(f, "lead"); strings.Contains(p, "Mocks for the owner") {
		t.Fatal("the prompt still speaks of mocks")
	}
	if _, err := f.Design("lead", "status", "", "", nil); err == nil || !strings.Contains(err.Error(), "does not have the tool design") {
		t.Fatalf("design answered while switched off: %v", err)
	}
	switchExtras(t, f, "lead")
	if a := argsNoModel(t, f, dir, "lead"); a != before {
		t.Fatalf("on again:\n%s\n%s", before, a)
	}
}

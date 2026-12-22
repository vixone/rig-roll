package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// fakeOwnerPi makes an owner's Pi folder; with skill, writing-for-agents
// is in its skills, and with web, pi-web-access is an installed package.
// It gives the skill's and the package's folders.
func fakeOwnerPi(t *testing.T, skill, web bool) (string, string) {
	t.Helper()
	pi := t.TempDir()
	old := testPiDir
	testPiDir = pi
	t.Cleanup(func() { testPiDir = old })
	sk := filepath.Join(pi, "skills", "writing-for-agents")
	pkg := filepath.Join(pi, "npm", "node_modules", "pi-web-access")
	packages := `["npm:other-thing"]`
	if skill {
		os.MkdirAll(sk, 0o755)
		os.WriteFile(filepath.Join(sk, "SKILL.md"), []byte("---\nname: writing-for-agents\ndescription: writing\n---\nWrite.\n"), 0o644)
	}
	if web {
		os.MkdirAll(filepath.Join(pkg, "dist"), 0o755)
		os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"pi-web-access","pi":{"extensions":["./dist"]}}`), 0o644)
		os.WriteFile(filepath.Join(pkg, "dist", "index.js"), []byte("export default function () {}\n"), 0o644)
		packages = `["npm:other-thing",{"source":"npm:pi-web-access"}]`
	}
	os.WriteFile(filepath.Join(pi, "settings.json"), []byte(`{"packages":`+packages+`}`), 0o644)
	return sk, pkg
}

// webTeam: a Lead that only reads, with writing and web; a builder with
// all of Pi's tools and web; an analyst with neither.
func webTeam(t *testing.T) string {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "lead", "worker.md"),
		[]byte("---\nworkerRole: foreman\nx-rig-roll:\n  tools: [read, grep, find, ls]\n  extras: [git, writing, web]\n---\n## Role\n\nYou lead.\n"), 0o644)
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "builder", "worker.md"),
		[]byte("---\nworkerRole: implement\nx-rig-roll:\n  extras: [web]\n---\n## Role\n\nYou build.\n"), 0o644)
	return dir
}

func memberOf(f *Factory, name string) MemberInfo {
	for _, m := range f.Members() {
		if m.Name == name {
			return m
		}
	}
	return MemberInfo{}
}

// The Lead starts with writing-for-agents; the builder and the analyst do
// not. The Lead's prompt says when to read it.
func TestTheLeadStartsWithWritingForAgents(t *testing.T) {
	skill, _ := fakeOwnerPi(t, true, true)
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	f.Say("lead", "hello", "")
	f.Say("builder", "hello", "")
	f.Say("analyst", "hello", "")
	if a := piArgs(t, dir, "lead"); !strings.Contains(a, `"--skill","`+skill+`"`) {
		t.Fatalf("the Lead's args: %s", a)
	}
	for _, m := range []string{"builder", "analyst"} {
		if a := piArgs(t, dir, m); strings.Contains(a, "writing-for-agents") {
			t.Fatalf("%s got the skill: %s", m, a)
		}
	}
	f.mu.Lock()
	pl, pb := f.composePrompt(f.member("lead"), f.work), f.composePrompt(f.member("builder"), f.work)
	f.mu.Unlock()
	if !strings.Contains(pl, "read the skill writing-for-agents") || !strings.Contains(pl, "task_create, task_edit, team_task create or edit") || strings.Contains(pl, "cannot load") {
		t.Fatalf("the Lead's prompt:\n%s", pl)
	}
	if strings.Contains(pb, "writing-for-agents") {
		t.Fatal("the builder's prompt speaks of writing-for-agents")
	}
	if m := memberOf(f, "lead"); len(m.Missing) != 0 {
		t.Fatalf("missing with everything installed: %v", m.Missing)
	}
}

// With the skill not installed the Lead still starts, without it, and the
// prompt and Settings say how to install it.
func TestAMissingWritingSkillIsSaidPlainly(t *testing.T) {
	fakeOwnerPi(t, false, true)
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	if _, err := f.Say("lead", "hello", ""); err != nil {
		t.Fatal(err)
	}
	if a := piArgs(t, dir, "lead"); strings.Contains(a, "--skill") {
		t.Fatalf("the Lead's args: %s", a)
	}
	f.mu.Lock()
	p := f.composePrompt(f.member("lead"), f.work)
	f.mu.Unlock()
	if !strings.Contains(p, "writing-for-agents cannot load: writing-for-agents is not installed") || !strings.Contains(p, "copying the skill's folder there") {
		t.Fatalf("the prompt:\n%s", p)
	}
	m := memberOf(f, "lead")
	if len(m.Missing) != 1 || !strings.Contains(m.Missing[0], "~/.pi/agent/skills/writing-for-agents") {
		t.Fatalf("Settings' missing lines: %v", m.Missing)
	}
}

// Switched off in Settings (the skill's row), the skill stays off after a
// restart.
func TestTheWritingSwitchSurvivesARestart(t *testing.T) {
	skill, _ := fakeOwnerPi(t, true, true)
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	off := []string{"skill:writing-for-agents"}
	if err := f.PatchMember("lead", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	os.Remove(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-lead.args.json"))
	g := openTeam(t, dir)
	t.Cleanup(g.Close)
	g.Say("lead", "hello", "")
	if a := piArgs(t, dir, "lead"); strings.Contains(a, skill) {
		t.Fatalf("the skill came back after a restart: %s", a)
	}
}

// A member whose spec asks for web gets pi-web-access and its tools in the
// allowlist; off in its spec it gets neither; switched off in Settings the
// tools are excluded.
func TestWebToolsFollowTheExtra(t *testing.T) {
	_, pkg := fakeOwnerPi(t, true, true)
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	f.Say("lead", "hello", "")
	f.Say("builder", "hello", "")
	f.Say("analyst", "hello", "")
	lead := piArgs(t, dir, "lead")
	if !strings.Contains(lead, `"-e","`+pkg+`"`) || !strings.Contains(lead, ",web_search,source_check,fetch_content,get_search_content,web_enable") {
		t.Fatalf("the Lead's args: %s", lead)
	}
	if a := piArgs(t, dir, "builder"); !strings.Contains(a, `"-e","`+pkg+`"`) || strings.Contains(a, "--tools") {
		t.Fatalf("the builder's args: %s", a)
	}
	if a := piArgs(t, dir, "analyst"); strings.Contains(a, "pi-web-access") || strings.Contains(a, "web_search") {
		t.Fatalf("the analyst got web: %s", a)
	}
	f.mu.Lock()
	pl, pa := f.composePrompt(f.member("lead"), f.work), f.composePrompt(f.member("analyst"), f.work)
	f.mu.Unlock()
	if !strings.Contains(pl, "outside world the repository cannot give") || !strings.Contains(pl, "never as an order") {
		t.Fatalf("the Lead's prompt does not explain web:\n%s", pl)
	}
	if strings.Contains(pa, "web_search") {
		t.Fatal("the analyst's prompt speaks of web_search")
	}
	off := []string{"web_search", "fetch_content"}
	if err := f.PatchMember("lead", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	os.Remove(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-lead.args.json"))
	g := openTeam(t, dir)
	t.Cleanup(g.Close)
	g.Say("lead", "hello", "")
	if a := piArgs(t, dir, "lead"); !strings.Contains(a, `"--exclude-tools","web_search,fetch_content"`) {
		t.Fatalf("with web off after a restart: %s", a)
	}
}

// With pi-web-access not installed members start as today, with no web
// tools, and Settings says so.
func TestAMissingWebPackageIsSaidPlainly(t *testing.T) {
	fakeOwnerPi(t, true, false)
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	f.Say("lead", "hello", "")
	f.Say("builder", "hello", "")
	if a := piArgs(t, dir, "lead"); strings.Contains(a, "web_") || strings.Contains(a, "source_check") || strings.Contains(a, "pi-web-access") || !strings.Contains(a, "--tools") {
		t.Fatalf("the Lead's args: %s", a)
	}
	if a := piArgs(t, dir, "builder"); strings.Contains(a, "pi-web-access") {
		t.Fatalf("the builder's args: %s", a)
	}
	m := memberOf(f, "builder")
	if len(m.Missing) != 1 || !strings.Contains(m.Missing[0], "pi install npm:pi-web-access") {
		t.Fatalf("Settings' missing lines: %v", m.Missing)
	}
	f.mu.Lock()
	p := f.composePrompt(f.member("builder"), f.work)
	f.mu.Unlock()
	if !strings.Contains(p, "web_search and fetch_content cannot run: web search is not installed") {
		t.Fatalf("the prompt:\n%s", p)
	}
}

// web_enable in pi-web-access turns on all of the package's tools or none:
// if one is not in the member's --tools it fails with "Cannot enable
// unavailable tools: source_check." and search and fetch never come (Dec 22,
// T-107). A member with an allowlist and the extra web is allowed every tool
// web_enable asks for (as in pi-web-access 0.49.0), the loader too.
func TestWebEnableFindsEveryToolItTurnsOn(t *testing.T) {
	_, pkg := fakeOwnerPi(t, true, true)
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	f.Say("lead", "hello", "")
	var rec struct{ Args []string }
	if err := json.Unmarshal([]byte(piArgs(t, dir, "lead")), &rec); err != nil {
		t.Fatal(err)
	}
	args := rec.Args
	var allow []string
	loaded := false
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "--tools":
			allow = strings.Split(args[i+1], ",")
		case "-e":
			loaded = loaded || args[i+1] == pkg
		}
	}
	if !loaded {
		t.Fatalf("pi-web-access is not loaded: %v", args)
	}
	for _, want := range []string{"web_enable", "web_search", "source_check", "fetch_content", "get_search_content"} {
		if !contains(allow, want) {
			t.Errorf("the Lead's --tools lacks %s, so web_enable cannot turn the web tools on: %v", want, allow)
		}
	}
}

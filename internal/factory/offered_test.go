package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/offered"
	"rigroll/internal/pirun/pitest"
)

// offeredTeam opens webTeam (web for the Lead and the builder, not the
// analyst) with rig-roll's own store in a folder of its own, as the hub does.
func offeredTeam(t *testing.T, rules ...pitest.Rule) (*Factory, *offered.Store, string, string) {
	t.Helper()
	dir := webTeam(t)
	pitest.Use(t, rules...)
	home := t.TempDir()
	var f *Factory
	s := offered.NewStore(home, func(id string, files bool) { f.OfferedChanged(id, files) })
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, Offered: s, Env: func(string) []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(); f.Close() })
	return f, s, dir, filepath.Join(home, "offered")
}

// restarted says hello and gives the args the member's Pi then started with.
// The member's last turn has to be over first: words to a member at work
// join that turn, and its Pi does not start again.
func restarted(t *testing.T, f *Factory, dir, m string) string {
	t.Helper()
	waitFor(t, m+" idle", func() bool { return memberOf(f, m).Status == "idle" })
	os.Remove(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-"+m+".args.json"))
	hello(t, f, m)
	return piArgs(t, dir, m)
}

func rowOf(f *Factory, member, extra string) OfferedRow {
	for _, r := range memberOf(f, member).Offered {
		if r.Extra == extra {
			return r
		}
	}
	return OfferedRow{}
}

// An install reaches a running member at its next start, and Remove takes it
// away again.
func TestAnInstalledPackageReachesTheMembersNextStart(t *testing.T) {
	fakeOwnerPi(t, false, false)
	f, s, dir, root := offeredTeam(t)
	hello(t, f, "lead", "builder", "analyst")
	if a := piArgs(t, dir, "builder"); strings.Contains(a, "pi-web-access") {
		t.Fatalf("before: %s", a)
	}
	if r := rowOf(f, "builder", "web"); r.State != "none" || r.Ready || r.From != "pi-web-access 0.49.0 · not installed" || !strings.Contains(r.Text, "pi-web-access 0.49.0 by Nico Bailon, MIT") {
		t.Fatalf("the row: %+v", r)
	}
	if m := memberOf(f, "analyst"); len(m.Offered) != 0 {
		t.Fatalf("a member without the extra has a row: %+v", m.Offered)
	}
	if err := s.Install("web"); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(root, "web", "npm", "node_modules", "pi-web-access")
	if a := restarted(t, f, dir, "builder"); !strings.Contains(a, `"-e","`+pkg+`"`) {
		t.Fatalf("the builder's args after the install: %s", a)
	}
	if a := restarted(t, f, dir, "lead"); !strings.Contains(a, `"-e","`+pkg+`"`) || !strings.Contains(a, "web_search") {
		t.Fatalf("the Lead's args after the install: %s", a)
	}
	m := memberOf(f, "builder")
	if r := rowOf(f, "builder", "web"); r.State != "installed" || !r.Ready || r.From != "pi-web-access 0.49.0 · installed by rig-roll" || len(m.Missing) != 0 {
		t.Fatalf("installed: %+v %v", r, m.Missing)
	}
	if err := s.Remove("web"); err != nil {
		t.Fatal(err)
	}
	if a := restarted(t, f, dir, "builder"); strings.Contains(a, "pi-web-access") {
		t.Fatalf("after Remove: %s", a)
	}
	if m := memberOf(f, "builder"); len(m.Missing) != 1 || !strings.Contains(m.Missing[0], "extra_install (extra web)") || rowOf(f, "builder", "web").State != "none" {
		t.Fatalf("after Remove: %+v", m)
	}
}

// Mock pages: the Lead's Pi gets the skill from rig-roll's folder.
func TestAnInstalledImpeccableIsTheLeadsSkill(t *testing.T) {
	fakeOwnerPi(t, false, false)
	dir := designTeam(t)
	pitest.Use(t)
	home := t.TempDir()
	s := offered.NewStore(home, nil)
	t.Cleanup(s.Close)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, Offered: s, Env: func(string) []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	if err := s.Install("design"); err != nil {
		t.Fatal(err)
	}
	hello(t, f, "lead")
	skill := filepath.Join(home, "offered", "design", "npm", "node_modules", "@herbertgao", "pi-impeccable", "skills", "impeccable")
	if a := piArgs(t, dir, "lead"); !strings.Contains(a, `"--skill","`+skill+`"`) {
		t.Fatalf("the Lead's args: %s", a)
	}
	if r := rowOf(f, "lead", "design"); r.State != "installed" || r.From != "pi-impeccable 0.8.0 · installed by rig-roll" || len(r.Tools) != 1 {
		t.Fatalf("the row: %+v", r)
	}
}

// A member at work is not cut by an install: it takes it at its next start.
func TestAnInstallDoesNotCutAWorkingMember(t *testing.T) {
	fakeOwnerPi(t, false, false)
	slow := pitest.NewGate(t)
	f, s, dir, _ := offeredTeam(t, pitest.Rule{Match: "slow one", Reply: "done", Until: slow.File})
	if _, err := f.SayWith("builder", "slow one", "", nil, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the builder at work", func() bool { return memberOf(f, "builder").Status == "working" })
	before := piArgs(t, dir, "builder")
	if err := s.Install("web"); err != nil {
		t.Fatal(err)
	}
	if m := memberOf(f, "builder"); m.Status != "working" || piArgs(t, dir, "builder") != before {
		t.Fatalf("the working member was cut: %s", m.Status)
	}
	slow.Open()
	waitFor(t, "the turn's end", func() bool { return memberOf(f, "builder").Status == "idle" })
	if a := restarted(t, f, dir, "builder"); !strings.Contains(a, "pi-web-access") {
		t.Fatalf("its next start: %s", a)
	}
}

// The owner's own copy works without a click and is never changed; rig-roll's
// copy wins while it is there.
func TestTheOwnersOwnCopy(t *testing.T) {
	_, own := fakeOwnerPi(t, false, true)
	settings := filepath.Join(testPiDir, "settings.json")
	before, _ := os.ReadFile(settings)
	f, s, dir, root := offeredTeam(t)
	if a := restarted(t, f, dir, "builder"); !strings.Contains(a, `"-e","`+own+`"`) {
		t.Fatalf("the owner's copy: %s", a)
	}
	if r := rowOf(f, "builder", "web"); r.State != "own" || !r.Ready || !strings.HasSuffix(r.From, " · from your Pi") {
		t.Fatalf("the row: %+v", r)
	}
	if err := s.Install("web"); err != nil {
		t.Fatal(err)
	}
	if a := restarted(t, f, dir, "builder"); !strings.Contains(a, filepath.Join(root, "web")) {
		t.Fatalf("rig-roll's copy does not win: %s", a)
	}
	if r := rowOf(f, "builder", "web"); r.State != "installed" {
		t.Fatalf("the row: %+v", r)
	}
	if err := s.Remove("web"); err != nil {
		t.Fatal(err)
	}
	if a := restarted(t, f, dir, "builder"); !strings.Contains(a, `"-e","`+own+`"`) || rowOf(f, "builder", "web").State != "own" {
		t.Fatalf("after Remove: %s", a)
	}
	if after, _ := os.ReadFile(settings); string(after) != string(before) || !isFile(filepath.Join(own, "package.json")) {
		t.Fatal("the owner's Pi was changed")
	}
}

func TestTheRowOfAFailedInstall(t *testing.T) {
	fakeOwnerPi(t, false, false)
	f, s, _, _ := offeredTeam(t)
	t.Setenv("FAKEPI_INSTALL_FAIL", "Error: no network.")
	if err := s.Install("web"); err == nil {
		t.Fatal("no error")
	}
	r := rowOf(f, "builder", "web")
	if r.State != "failed" || r.From != "pi-web-access 0.49.0 · not installed" || r.Text != "The install failed: Error: no network. Check that this computer is online, then try again." {
		t.Fatalf("the row: %+v", r)
	}
}

// The page reads the team again on its own events: an install that begins or
// ends, well or not, is one, or the row would stay as it was.
func TestThePageHearsOfEachStepOfAnInstall(t *testing.T) {
	fakeOwnerPi(t, false, false)
	f, s, _, _ := offeredTeam(t)
	var seen []string // the row's state at each event
	var seq int64
	for _, e := range f.Since(0) {
		seq = e.Seq
	}
	step := func() {
		for _, e := range f.Since(seq) {
			if seq = e.Seq; e.Kind == "member" {
				seen = append(seen, rowOf(f, "builder", "web").State)
			}
		}
	}
	t.Setenv("FAKEPI_INSTALL_DELAY_MS", "300")
	if err := s.Start("web"); err != nil {
		t.Fatal(err)
	}
	step()
	waitFor(t, "the event of the end", func() bool { step(); return len(seen) > 1 && seen[len(seen)-1] == "installed" })
	if seen[0] != "installing" {
		t.Fatalf("the states the page heard of: %v", seen)
	}
}

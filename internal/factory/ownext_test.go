package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/offered"
	"rigroll/internal/pirun/pitest"
)

// ownerExts makes an owner's Pi folder with these files of testdata/ownext in
// its extensions folder, and gives their ids.
func ownerExts(t *testing.T, names ...string) []string {
	t.Helper()
	pi := t.TempDir()
	old := testPiDir
	testPiDir = pi
	t.Cleanup(func() { testPiDir = old })
	os.MkdirAll(filepath.Join(pi, "extensions"), 0o755)
	var ids []string
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join("testdata", "ownext", name+".ts"))
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(pi, "extensions", name+".ts")
		os.WriteFile(p, raw, 0o644)
		ids = append(ids, p)
	}
	return ids
}

func switchOn(t *testing.T, f *Factory, member string, ids ...string) {
	t.Helper()
	if err := f.PatchMember(member, MemberPatch{Extensions: &ids}); err != nil {
		t.Fatal(err)
	}
}

func ownRow(t *testing.T, f *Factory, member, name string) OwnRow {
	t.Helper()
	for _, r := range memberOf(f, member).Own {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("%s has no row %s: %+v", member, name, memberOf(f, member).Own)
	return OwnRow{}
}

// allowed is the member's --tools list, or nil.
func allowed(args []string) []string {
	if i := slices.Index(args, "--tools"); i >= 0 {
		return strings.Split(args[i+1], ",")
	}
	return nil
}

// A switched-on extension is loaded for that member only, and a member with a
// fixed list of tools gets its tool in the list.
func TestASwitchedOnExtensionGivesThatMemberItsTools(t *testing.T) {
	ids := ownerExts(t, "works")
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	if r := ownRow(t, f, "lead", "works"); r.On || r.From != "your Pi's extensions folder" {
		t.Fatalf("at first: %+v", r)
	}
	switchOn(t, f, "lead", ids...)
	hello(t, f, "lead", "analyst")
	lead := startArgs(t, dir, "lead")
	if !hasPair(lead, "-e", ids[0]) || !slices.Contains(allowed(lead), "owner_greet") {
		t.Fatalf("the Lead's args: %v", lead)
	}
	if a := startArgs(t, dir, "analyst"); hasPair(a, "-e", ids[0]) || slices.Contains(allowed(a), "owner_greet") {
		t.Fatalf("the analyst got it: %v", a)
	}
	if r := ownRow(t, f, "lead", "works"); !r.On || r.Fault != "" || !slices.Equal(r.Tools, []string{"owner_greet"}) {
		t.Fatalf("the row: %+v", r)
	}
	if r := ownRow(t, f, "analyst", "works"); r.On || len(r.Tools) != 0 {
		t.Fatalf("the analyst's row: %+v", r)
	}

	// Its tool has its own switch; ext:<id> switches the extension off and
	// keeps what else is off.
	off := []string{"owner_greet"}
	if err := f.PatchMember("lead", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	hello(t, f, "lead")
	if a := startArgs(t, dir, "lead"); !hasPair(a, "--exclude-tools", "owner_greet") {
		t.Fatalf("with the tool off: %v", a)
	}
	ext := []string{"ext:" + ids[0]}
	if err := f.PatchMember("lead", MemberPatch{ToolsOff: &ext}); err != nil {
		t.Fatal(err)
	}
	hello(t, f, "lead")
	if a := startArgs(t, dir, "lead"); hasPair(a, "-e", ids[0]) || !hasPair(a, "--exclude-tools", "owner_greet") {
		t.Fatalf("switched off: %v", a)
	}
	if r := ownRow(t, f, "lead", "works"); r.On {
		t.Fatalf("still on: %+v", r)
	}
	none := []string{"/nowhere/x.ts"}
	if err := f.PatchMember("lead", MemberPatch{Extensions: &none}); err == nil {
		t.Fatal("one that is not here was switched on")
	}
}

// One that does not load, at once or only in the member's own Pi, and one
// that is not on this computer: the member works without it and its row says
// why.
func TestABrokenOrMissingExtensionDoesNotStopTheWork(t *testing.T) {
	ids := ownerExts(t, "works", "broken")
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	switchOn(t, f, "builder", ids...)
	hello(t, f, "builder")
	if a := startArgs(t, dir, "builder"); !hasPair(a, "-e", ids[0]) || hasPair(a, "-e", ids[1]) {
		t.Fatalf("args: %v", a)
	}
	if r := ownRow(t, f, "builder", "broken"); !r.On || !strings.Contains(r.Fault, "It did not load. Pi said: ") || !strings.Contains(r.Fault, "broken on purpose") {
		t.Fatalf("broken: %+v", r)
	}
	if r := ownRow(t, f, "builder", "works"); r.Fault != "" {
		t.Fatalf("works: %+v", r)
	}

	os.Remove(ids[0])
	if r := ownRow(t, f, "builder", "works"); r.Fault != "Not on this computer; Builder works without it." {
		t.Fatalf("missing: %+v", r)
	}
	off := []string{}
	if err := f.PatchMember("builder", MemberPatch{ToolsOff: &off}); err != nil { // a restart
		t.Fatal(err)
	}
	hello(t, f, "builder")
	if a := startArgs(t, dir, "builder"); hasPair(a, "-e", ids[0]) {
		t.Fatalf("a missing one was loaded: %v", a)
	}

	// This one starts in the probe and not in the member's Pi.
	os.WriteFile(ids[1], []byte("// fakepi: broken-with-session\n"), 0o644)
	switchOn(t, f, "analyst", ids[1])
	hello(t, f, "analyst")
	if a := startArgs(t, dir, "analyst"); hasPair(a, "-e", ids[1]) {
		t.Fatalf("the analyst's args: %v", a)
	}
	if r := ownRow(t, f, "analyst", "broken"); !r.On || !strings.Contains(r.Fault, "broken on purpose") {
		t.Fatalf("the analyst's row: %+v", r)
	}
}

// pirun turns a question down, so the turn ends.
func TestAQuestionFromAnExtensionIsTurnedDown(t *testing.T) {
	ids := ownerExts(t, "confirm")
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	switchOn(t, f, "builder", ids...)
	hello(t, f, "builder") // waits for the turn to end
}

// A summary an extension makes by itself switches it off; the member keeps
// its session and is asked to go on. The owner's Compact does not.
func TestAnExtensionThatShortensTheSessionIsSwitchedOff(t *testing.T) {
	ids := ownerExts(t, "compacts")
	dir := webTeam(t)
	log := pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	// A turn first: Pi compacts nothing in a new session.
	if _, err := f.SayWith("builder", "hi", "", nil, false); err != nil {
		t.Fatal(err)
	}
	turnsOver(t, f, "builder")
	switchOn(t, f, "builder", ids...)
	if _, err := f.LiveModel("builder"); err != nil { // its Pi starts again, no turn
		t.Fatal(err)
	}
	if err := f.Compact("builder", ""); err != nil {
		t.Fatal(err)
	}
	if r := ownRow(t, f, "builder", "compacts"); !r.On || r.Fault != "" {
		t.Fatalf("after the owner's Compact: %+v", r)
	}
	before := startArgs(t, dir, "builder")
	if _, err := f.SayWith("builder", "hello", "", nil, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the message given again", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), ownGoOn)
	})
	turnsOver(t, f, "builder")
	r := ownRow(t, f, "builder", "compacts")
	if r.On || r.Fault != "Switched off for Builder: it shortened the session by itself, which rig-roll does itself." {
		t.Fatalf("the row: %+v", r)
	}
	after := startArgs(t, dir, "builder")
	id := func(args []string) string { return args[slices.Index(args, "--session-id")+1] }
	if hasPair(after, "-e", ids[0]) || id(after) != id(before) {
		t.Fatalf("args before %v\nafter %v", before, after)
	}
}

// The same in a stage's turn, which rig-roll waits for.
func TestAStageGoesOnAfterAnExtensionCutItOff(t *testing.T) {
	ids := ownerExts(t, "compacts")
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	switchOn(t, f, "analyst", ids...)
	conversation(t, f)
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), ownGoOn) {
		t.Fatal("the stage was not asked to go on")
	}
	if r := ownRow(t, f, "analyst", "compacts"); r.On || r.Fault == "" {
		t.Fatalf("the row: %+v", r)
	}
}

// A Pi that dies naming an extension takes it off; an error it reports while
// running is shown on its row.
func TestAnExtensionThatBreaksWhileRunning(t *testing.T) {
	ids := ownerExts(t, "works", "broken")
	os.WriteFile(ids[1], []byte("// fakepi: errors\n"), 0o644)
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	switchOn(t, f, "builder", ids...)
	hello(t, f, "builder")
	if r := ownRow(t, f, "builder", "broken"); !r.On || r.Fault != "It failed while running: boom on purpose" {
		t.Fatalf("after an error: %+v", r)
	}
	os.WriteFile(ids[1], []byte("// fakepi: dies\n"), 0o644)
	switchOn(t, f, "analyst", ids...)
	f.SayWith("analyst", "hello", "", nil, false)
	waitFor(t, "switched off", func() bool { return !ownRow(t, f, "analyst", "broken").On })
	if r := ownRow(t, f, "analyst", "broken"); r.Fault != "Switched off for Analyst: its Pi ended unexpectedly and named this extension." {
		t.Fatalf("the row: %+v", r)
	}
	if r := ownRow(t, f, "analyst", "works"); !r.On || r.Fault != "" {
		t.Fatalf("the other one: %+v", r)
	}
}

// rig-roll's guard keeps the session when an extension starts a new one.
func TestAnExtensionCannotStartANewSession(t *testing.T) {
	ext, err := os.ReadFile(filepath.Join("testdata", "ownext", "newsession.ts"))
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "newsession.ts")
	os.WriteFile(src, ext, 0o644)
	quoted, _ := json.Marshal(src)
	body := `const fs = await import("node:fs");
fs.copyFileSync(` + string(quoted) + `, "newsession.ts");
const guards = [], commands = {}, settled = [];
mod.default({ registerTool() {}, on(e, fn) { if (e === "session_before_switch") guards.push(fn); } });
let session = "kept";
const ctx = { ui: { notify() {} }, async newSession() {
  for (const g of guards) if ((await g({ reason: "new" }, ctx))?.cancel) return { cancelled: true };
  session = "replaced";
  return { cancelled: false };
} };
let asked = Promise.resolve();
(await import("./newsession.ts")).default({
  registerCommand(name, c) { commands["/" + name] = c; },
  on(e, fn) { if (e === "agent_settled") settled.push(fn); },
  sendUserMessage(text) { asked = commands[text].handler("", ctx); },
});
for (const fn of settled) await fn({}, ctx);
await asked;
console.log(session);`
	t.Setenv("RIGROLL_OWN_EXTENSIONS", "")
	if got := extRunAs(t, false, "", body); got != "replaced" {
		t.Fatalf("without the guard: %q", got)
	}
	t.Setenv("RIGROLL_OWN_EXTENSIONS", "1")
	if got := extRunAs(t, false, "", body); got != "kept" {
		t.Fatalf("with the guard: %q", got)
	}
}

// The tools rig-roll's own file registers are reported as its own, so the
// page lists them under Team and leaves From Pi extensions to the others.
func TestRigRollNamesItsOwnTools(t *testing.T) {
	body := `const all = [], starts = [];
let sent;
globalThis.fetch = async (url, o) => { if (String(url).endsWith("/tools")) sent = JSON.parse(o.body).tools; return { ok: true, status: 200, text: async () => "{}", json: async () => ({}) }; };
mod.default({ registerTool(t) { all.push(t); }, on(e, fn) { if (e === "session_start") starts.push(fn); },
  getAllTools: () => all.map((t) => ({ name: t.name, sourceInfo: { source: "cli", path: "/x/run/rigroll-tools.ts" } })).concat([{ name: "greet", sourceInfo: { source: "cli", path: "/x/greet.ts" } }]) });
for (const fn of starts) await fn({}, {});
const by = Object.fromEntries(sent.map((t) => [t.name, t.source]));
console.log(by.log_search, by.message_member, by.greet);`
	if got := extRunAs(t, true, "", body); got != "rigroll rigroll cli" {
		t.Fatalf("sources: %q", got)
	}
}

// A switch-off names the member while the owner may be changing its name:
// both sides go through the factory's lock (go test -race).
func TestASwitchOffReadsTheNameUnderTheFactoryLock(t *testing.T) {
	ids := ownerExts(t, "works")
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	m := f.Member("lead")
	exts := []offered.OwnExt{{ID: ids[0], Name: "works", Files: ids}}
	for _, off := range []func(){
		func() { m.ownCrashed("Error in " + ids[0]) },
		m.ownCompacted,
	} {
		m.mu.Lock()
		m.own = exts
		m.mu.Unlock()
		name, done := "Boss", make(chan error)
		go func() { done <- f.PatchMember("lead", MemberPatch{DisplayName: &name}) }()
		off()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

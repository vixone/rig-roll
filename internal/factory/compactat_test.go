package factory

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun"
	"rigroll/internal/pirun/pitest"
)

// A member whose chat is full compacts it instead of starting fresh
// (compactat.go).

func fullAs(f *Factory, name string) (string, int) {
	m, _ := memberInfo(f, name)
	return m.WhenFull, m.HandoverAt
}

func memberInfo(f *Factory, name string) (MemberInfo, bool) {
	for _, m := range f.Summary().Members {
		if m.Name == name {
			return m, true
		}
	}
	return MemberInfo{}, false
}

func TestTheChoiceOfWhatComesIsKept(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	if when, at := fullAs(f, "builder"); when != "fresh" || at != 175000 {
		t.Fatalf("a new member: %s %d", when, at)
	}
	patch := func(when string, at int) error {
		p := MemberPatch{}
		if when != "" {
			p.WhenFull = &when
		}
		if at >= 0 {
			p.HandoverAt = &at
		}
		return f.PatchMember("builder", p)
	}
	if err := patch("compact", -1); err != nil {
		t.Fatal(err)
	}
	if when, at := fullAs(f, "builder"); when != "compact" || at != 175000 {
		t.Fatalf("switched over: %s %d", when, at)
	}
	if err := patch("", 49999); err == nil || !strings.Contains(err.Error(), "50,000") {
		t.Fatalf("too small a number: %v", err)
	}
	if err := patch("shrink", -1); err == nil {
		t.Fatal("an unknown choice was taken")
	}
	// A small fresh-start number stays allowed, but not as a compaction.
	if err := patch("fresh", 1000); err != nil {
		t.Fatal(err)
	}
	if err := patch("compact", -1); err == nil {
		t.Fatal("compaction at 1,000 was taken")
	}
	if when, at := fullAs(f, "builder"); when != "fresh" || at != 1000 {
		t.Fatalf("after the refusals: %s %d", when, at)
	}
	if err := patch("compact", 0); err != nil {
		t.Fatal(err)
	}
	if err := patch("", 367000); err != nil {
		t.Fatal(err)
	}
	f.Close()
	f = open(t, dir)
	if when, at := fullAs(f, "builder"); when != "compact" || at != 367000 {
		t.Fatalf("after a restart: %s %d", when, at)
	}
	if when, at := fullAs(f, "lead"); when != "fresh" || at != 175000 {
		t.Fatalf("the Lead: %s %d", when, at)
	}
}

func TestEachMembersPiIsToldWhereItCompacts(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	t.Setenv("RIGROLL_COMPACT_AT", "123") // from a member's own shell
	f := open(t, dir)
	told := func(name string) string {
		m := f.Member(name)
		f.mu.Lock()
		defer f.mu.Unlock()
		var last string
		for _, e := range f.memberEnv(m) {
			if v, ok := strings.CutPrefix(e, "RIGROLL_COMPACT_AT="); ok {
				last = v
			}
		}
		return last
	}
	restarts := func(name string) bool {
		m := f.Member(name)
		m.mu.Lock()
		defer m.mu.Unlock()
		was := m.needRestart
		m.needRestart = false
		return was
	}
	if got := told("builder"); got != "0" {
		t.Fatalf("a member that starts fresh is told %q", got)
	}
	compact, at := "compact", 367000
	if err := f.PatchMember("builder", MemberPatch{WhenFull: &compact, HandoverAt: &at}); err != nil {
		t.Fatal(err)
	}
	if got := told("builder"); got != "367000" {
		t.Fatalf("the compacting member is told %q", got)
	}
	if got := told("lead"); got != "0" {
		t.Fatalf("the Lead is told %q", got)
	}
	if !restarts("builder") || restarts("lead") {
		t.Fatal("the changed member alone restarts")
	}
	// Nothing changes where it compacts: no restart.
	if err := f.PatchMember("builder", MemberPatch{HandoverAt: &at}); err != nil || restarts("builder") {
		t.Fatalf("restarted for nothing: %v", err)
	}
}

// A member that compacts goes on with its stage in the same session: rig-roll
// asks for no note, sends nothing twice and starts nothing fresh.
func TestACompactingMemberPastItsNumberIsNotStartedFresh(t *testing.T) {
	dir := project(t, soloStage)
	g := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Context: 100000, Until: g.File})
	f := open(t, dir)
	compact, at := "compact", 60000
	if err := f.PatchMember("lead", MemberPatch{WhenFull: &compact, HandoverAt: &at}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the call's size", func() bool {
		m, _ := memberInfo(f, "lead")
		return m.Context.Tokens == 100000
	})
	g.Open()
	handedOver(t, f, "Built it.")
	settled(t, f, "lead")
	if got := sentAs(log, "steer", midStageMark); len(got) != 0 {
		t.Fatalf("a note was asked for: %v", got)
	}
	if got := sentAs(log, "prompt", `Stage \"build\"`); !on(got, "test-lead") {
		t.Fatalf("the request: %v", got)
	}
	// A fresh session's turns would be on test-lead.1.
	if got := sentAs(log, "prompt", ""); slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, "test-lead.") }) {
		t.Fatalf("a fresh session: %v", got)
	}
	noErrors(t, f)
}

func TestAPiThatDoesNotTakeTheNumberIsSaid(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	f.chatMember("builder").onEvent(pirun.Event{Type: "extension_ui_request", Line: []byte(`{"method":"notify","message":"` + compactFaultWords + `: no such setting."}`)})
	if !slices.ContainsFunc(f.Since(0), func(e Event) bool { return e.Kind == "error" && strings.Contains(e.Text, "no such setting") }) {
		t.Fatal("no error was shown")
	}
}

// compactRun loads rigroll-tools.ts beside a stand-in for Pi's package and
// runs body, with pi's handlers in on and its notices in said.
func compactRun(t *testing.T, at, body string) string {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	sdk := filepath.Join(dir, "node_modules", "@earendil-works", "pi-coding-agent")
	os.MkdirAll(sdk, 0o755)
	os.WriteFile(filepath.Join(sdk, "package.json"), []byte(`{"type":"module","main":"index.js"}`), 0o644)
	os.WriteFile(filepath.Join(sdk, "index.js"), []byte(`export class SettingsManager {
  getCompactionReserveTokens() { return 16384; }
}`), 0o644)
	os.WriteFile(filepath.Join(dir, "rigroll-tools.ts"), toolsExtension, 0o644)
	os.WriteFile(filepath.Join(dir, "run.mjs"), []byte(`const handlers = {}; const said = [];
const pi = { registerTool() {}, registerCommand() {}, on(e, h) { (handlers[e] ??= []).push(h); } };
const ctx = { ui: { notify: (m) => said.push(m) } };
const { SettingsManager } = await import("@earendil-works/pi-coding-agent");
(await import("./rigroll-tools.ts")).default(pi);
const run = async (e, event = {}) => { for (const h of handlers[e] ?? []) await h(event, ctx); };
await run("session_start");
const reserve = (window) => new SettingsManager().getCompactionReserveTokens({ contextWindow: window });
`+body), 0o644)
	cmd := exec.Command("node", "run.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "RIGROLL_LEAD=", "RIGROLL_EXTRAS=", "RIGROLL_OWN_EXTENSIONS=",
		"RIGROLL_URL=", "RIGROLL_COMPACT_AT="+at)
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			if strings.Contains(string(ee.Stderr), "Unknown file extension") {
				t.Skip("this node cannot load TypeScript")
			}
			t.Fatalf("%v\n%s", err, ee.Stderr)
		}
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestTheExtensionMovesPisCompactionToTheNumber(t *testing.T) {
	sizes := `console.log(reserve(1000000), reserve(400000), reserve(200000), reserve(0));`
	// A window that holds the number compacts at it; a smaller one, or an
	// unknown one, keeps Pi's own reserve.
	if got := compactRun(t, "367000", sizes); got != "633000 33000 16384 16384" {
		t.Errorf("at 367,000: %s", got)
	}
	if got := compactRun(t, "0", sizes); got != "16384 16384 16384 16384" {
		t.Errorf("switched off: %s", got)
	}
}

func TestTheExtensionSaysWhenPiNeverAsks(t *testing.T) {
	settle := `await run("agent_settled", { aborted: true }); await run("agent_settled"); await run("agent_settled");
console.log(said.length, said[0] ?? "");`
	if got := compactRun(t, "367000", settle); !strings.HasPrefix(got, "1 "+compactFaultWords) {
		t.Errorf("Pi never asked: %s", got)
	}
	if got := compactRun(t, "367000", "reserve(1000000);\n"+settle); got != "0" {
		t.Errorf("Pi asked: %s", got)
	}
	if got := compactRun(t, "0", settle); got != "0" {
		t.Errorf("switched off: %s", got)
	}
}

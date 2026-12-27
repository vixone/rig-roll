package factory

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The tools a Lead rarely uses load when needed (later.go).

// lazyPi loads rigroll-tools.ts in node with a stand-in for Pi 1.12 as far
// as loading tools goes, and answers what the model is declared after
// session_start.
type lazyPi struct {
	Env    []string // the member's environment, from memberEnv
	Tools  []string // Pi's --tools; nil is a member without a list
	Off    []string // Pi's --exclude-tools
	Web    []string // the web tools pi-web-access registers
	Had    []string // declared earlier in the session, for a resumed one
	Gone   []string // of those, taken back again
	Old    bool     // a Pi that does not know "deferred"
	NoFind bool     // a Pi without tool_search
}

type lazyAnswer struct {
	Active, Findable, Later []string // Findable: tool_search can load it
}

const lazyScript = `
const p = JSON.parse(process.env.LAZY);
const tools = new Map(), handlers = [];
let active = [], report = [];
const allowed = (n) => (!p.Tools || p.Tools.includes(n)) && !(p.Off ?? []).includes(n);
const declarable = (t) => p.Old || !["deferred", "codemode"].includes(t.exposure);
const register = (t) => {
  if (!allowed(t.name)) return;
  tools.set(t.name, t);
  // Pi activates a new tool, and with a list every allowed one again.
  const names = p.Tools ? [...tools.values()] : [t];
  for (const x of names) if (declarable(x) && !x.off && !active.includes(x.name)) active.push(x.name);
};
const pi = {
  registerTool: register,
  on: (event, fn) => { if (event === "session_start") handlers.push(fn); },
  getAllTools: () => [...tools.values()].map((t) => ({ name: t.name, description: t.description ?? "", parameters: {},
    ...(p.Old ? {} : { exposure: t.exposure ?? "direct" }), sourceInfo: { source: t.builtin ? "builtin" : "x", path: "" } })),
  getActiveTools: () => [...active],
  setActiveTools: (names) => { active = names.filter((n) => tools.has(n)); },
};
globalThis.fetch = async (url, o) => {
  if (url.endsWith("/tools")) report = JSON.parse(o.body).tools;
  return { ok: true, json: async () => ({ result: "ok" }) };
};
for (const name of ["read", "bash", "edit", "write"]) register({ name, builtin: true });
if (!p.NoFind) register({ name: "tool_search", exposure: "model-only", off: true });
for (const name of p.Web ?? []) register({ name });
// pi-web-access leaves the web tools out until web_enable.
const web = (p.Web ?? []).filter((n) => n !== "web_enable");
if (web.length) handlers.push(() => pi.setActiveTools(active.filter((n) => !web.includes(n) || (p.Had ?? []).includes(n))));
(await import("./rigroll-tools.ts")).default(pi);
// With --tools every name of the list is active at the start.
if (p.Tools) active = [...tools.keys()];
const sys = (m) => ({ type: "message", message: { role: "system", ...m } });
const named = (l) => (l ?? []).map((name) => ({ name }));
const branch = [sys({ toolsAdded: named(p.Had) }), sys({ toolsRemoved: named(p.Gone) })];
const ctx = { cwd: ".", isProjectTrusted: () => true, sessionManager: { getBranch: () => branch } };
for (const fn of handlers) await fn({}, ctx);
const findable = active.includes("tool_search") ? [...tools.values()].filter((t) => t.exposure === "deferred" && !active.includes(t.name)).map((t) => t.name) : [];
console.log(JSON.stringify({ Active: active, Findable: findable, Later: report.filter((t) => t.later).map((t) => t.name) }));
`

func (p lazyPi) run(t *testing.T) lazyAnswer {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	sdk := filepath.Join(dir, "node_modules", "@earendil-works", "pi-coding-agent")
	os.MkdirAll(sdk, 0o755)
	os.WriteFile(filepath.Join(sdk, "package.json"), []byte(`{"name":"@earendil-works/pi-coding-agent","type":"module","main":"index.js"}`), 0o644)
	os.WriteFile(filepath.Join(sdk, "index.js"), []byte(`export const SettingsManager = { create: () => ({ getShellCommandPrefix() {}, getShellPath() {} }) };
export const getAgentDir = () => ".";
export const createBashToolDefinition = () => ({ name: "bash", builtin: true, async execute() {} });
`), 0o644)
	os.WriteFile(filepath.Join(dir, "rigroll-tools.ts"), toolsExtension, 0o644)
	os.WriteFile(filepath.Join(dir, "run.mjs"), []byte(lazyScript), 0o644)
	spec, _ := json.Marshal(p)
	cmd := exec.Command("node", "run.mjs")
	cmd.Dir = dir
	// A run from a member's own shell has that member's variables.
	cmd.Env = append(os.Environ(), "RIGROLL_LEAD=", "RIGROLL_LATER=", "RIGROLL_SKIP=", "RIGROLL_EXTRAS=", "RIGROLL_JUNK=",
		"RIGROLL_GOALS=", "RIGROLL_CAN_REBUILD=", "RIGROLL_MAKES_TEAMS=")
	cmd.Env = append(cmd.Env, p.Env...)
	cmd.Env = append(cmd.Env, "RIGROLL_URL=http://127.0.0.1:1", "RIGROLL_TOKEN=t", "LAZY="+string(spec))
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
	var a lazyAnswer
	if err := json.Unmarshal(out, &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return a
}

// piStarted is what a member's Pi was started with: its --tools and
// --exclude-tools, its environment and its prompt.
func piStarted(t *testing.T, f *Factory, dir, name string) (p lazyPi, later []string, prompt string) {
	t.Helper()
	var pi struct {
		Args []string
		Skip string // RIGROLL_SKIP, set after the environment below (member.go)
	}
	if err := json.Unmarshal([]byte(piArgs(t, dir, name)), &pi); err != nil {
		t.Fatal(err)
	}
	args := pi.Args
	if pi.Skip != "" {
		p.Env = []string{"RIGROLL_SKIP=" + pi.Skip}
	}
	for i, a := range args {
		switch a {
		case "--tools":
			p.Tools = strings.Split(args[i+1], ",")
		case "--exclude-tools":
			p.Off = strings.Split(args[i+1], ",")
		case "-e":
			if strings.Contains(args[i+1], "pi-web-access") {
				p.Web = webToolNames
			}
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.member(name)
	for _, e := range f.memberEnv(m) {
		if v, ok := strings.CutPrefix(e, "RIGROLL_LATER="); ok {
			later = strings.Split(v, ",")
		}
		if strings.HasPrefix(e, "RIGROLL_") {
			p.Env = append(p.Env, e)
		}
	}
	return p, later, f.composePrompt(m, f.work)
}

// passage is the part of a prompt that names the tools that load when needed.
func passage(prompt string) string {
	_, s, ok := strings.Cut(prompt, "\n## Tools that load when needed\n")
	if !ok {
		return ""
	}
	s, _, _ = strings.Cut(s, "\n## ")
	return s
}

// shellWebTeam is webTeam with a Lead that has a shell, as the Lead of this
// repository: bash registered again is what loaded its web tools.
func shellWebTeam(t *testing.T) string {
	dir := webTeam(t)
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "lead", "worker.md"),
		[]byte("---\nworkerRole: foreman\nx-rig-roll:\n  tools: [read, grep, find, ls]\n  extras: [git, writing, web, shell]\n---\n## Role\n\nYou lead.\n"), 0o644)
	return dir
}

// reaches fails when the member cannot reach, loaded or through tool_search
// or web_enable, a tool it had when every one was loaded, and answers what
// was declared to it.
func reaches(t *testing.T, p lazyPi) lazyAnswer {
	t.Helper()
	before := p
	before.Env = slices.DeleteFunc(slices.Clone(p.Env), func(e string) bool { return strings.HasPrefix(e, "RIGROLL_LATER=") })
	before.Web, before.NoFind = nil, true
	had := before.run(t).Active
	got := p.run(t)
	for _, n := range had {
		if !slices.Contains(got.Active, n) && !slices.Contains(got.Findable, n) {
			t.Errorf("out of reach: %s", n)
		}
	}
	return got
}

func checkLazy(t *testing.T, p lazyPi, later []string, prompt string) {
	t.Helper()
	got := reaches(t, p)
	if !sameSet(got.Findable, later) {
		t.Errorf("tool_search finds %v, rig-roll says %v", got.Findable, later)
	}
	for _, n := range []string{"ask_owner", "wake_me", "tool_search"} {
		if !slices.Contains(got.Active, n) {
			t.Errorf("not loaded at the start: %s", n)
		}
	}
	said := passage(prompt)
	for _, n := range append([]string{"tool_search", "whole name", "limit", "I can't"}, later...) {
		if !strings.Contains(said, n) {
			t.Errorf("the passage does not say %q:\n%s", n, said)
		}
	}
}

// A Lead with a list of tools, one with all of Pi's and an agent alone in its
// team reach every tool they had, and the other members' Pis are as before.
func TestALeadReachesEveryToolItHad(t *testing.T) {
	fakeOwnerPi(t, true, true)
	t.Run("with a list", func(t *testing.T) {
		dir := shellWebTeam(t)
		pitest.Use(t)
		f := openTeam(t, dir)
		t.Cleanup(f.Close)
		hello(t, f, "lead", "builder", "analyst")
		p, later, prompt := piStarted(t, f, dir, "lead")
		if !slices.Contains(p.Tools, "tool_search") || !slices.Contains(later, "git_view") || !slices.Contains(later, "team_seat") {
			t.Fatalf("tools %v, later %v", p.Tools, later)
		}
		checkLazy(t, p, later, prompt)
		for _, n := range []string{"web_enable", "web_search", "source_check", "fetch_content", "get_search_content"} {
			if !strings.Contains(passage(prompt), n) {
				t.Errorf("the passage does not say %s", n)
			}
		}
		if got := p.run(t); slices.Contains(got.Active, "web_search") || !slices.Contains(got.Active, "web_enable") || !slices.Contains(got.Later, "web_search") || !slices.Contains(got.Later, "git_view") {
			t.Errorf("web at the start: %+v", got)
		}
		for _, name := range []string{"builder", "analyst"} {
			q, later, prompt := piStarted(t, f, dir, name)
			if later != nil || slices.Contains(q.Tools, "tool_search") || passage(prompt) != "" {
				t.Errorf("%s changed: tools %v, later %v", name, q.Tools, later)
			}
		}
	})
	t.Run("without a list", func(t *testing.T) {
		dir := project(t, linear, "analyst:spec", "builder:implement")
		pitest.Use(t)
		f := openTeam(t, dir)
		t.Cleanup(f.Close)
		hello(t, f, "lead")
		p, later, prompt := piStarted(t, f, dir, "lead")
		if p.Tools != nil || !slices.Contains(later, "team_seat") {
			t.Fatalf("tools %v, later %v", p.Tools, later)
		}
		checkLazy(t, p, later, prompt)
	})
	t.Run("alone", func(t *testing.T) {
		dir := soloTeam(t, "")
		pitest.Use(t)
		f := openTeam(t, dir)
		t.Cleanup(f.Close)
		hello(t, f, "solo")
		p, later, prompt := piStarted(t, f, dir, "solo")
		if slices.Contains(later, "team_seat") || !slices.Contains(later, "task_stop") {
			t.Fatalf("later %v", later)
		}
		checkLazy(t, p, later, prompt)
	})
}

// A tool switched off in Settings is not registered at all, so tool_search
// cannot load it, and the passage does not offer it.
func TestAToolSwitchedOffCannotBeLoaded(t *testing.T) {
	fakeOwnerPi(t, true, true)
	dir := shellWebTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	hello(t, f, "lead")
	off := []string{"team_seat", "source_check"}
	if err := f.PatchMember("lead", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	os.Remove(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-lead.args.json"))
	g := openTeam(t, dir)
	t.Cleanup(g.Close)
	hello(t, g, "lead")
	p, later, prompt := piStarted(t, g, dir, "lead")
	if !slices.Contains(p.Off, "team_seat") || slices.Contains(later, "team_seat") || strings.Contains(passage(prompt), "team_seat") || strings.Contains(passage(prompt), "web_enable") {
		t.Fatalf("off %v, later %v:\n%s", p.Off, later, passage(prompt))
	}
	got := p.run(t)
	if slices.Contains(got.Active, "team_seat") || slices.Contains(got.Findable, "team_seat") {
		t.Errorf("team_seat can be reached: %+v", got)
	}
	// web_enable turns on all of its tools or none, so with one off the
	// others stay loaded.
	if !slices.Contains(got.Active, "web_search") {
		t.Errorf("web_search is out of reach: %+v", got)
	}

	off = []string{"tool_search"}
	if err := g.PatchMember("lead", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if got := g.laterTools(g.member("lead")); got != nil {
		t.Errorf("with tool_search off: %v", got)
	}
}

// What the session loaded stays loaded when it resumes; a Pi that does not
// know "deferred" or has no tool_search keeps every tool.
func TestLoadedToolsStayAndAnOldPiKeepsAll(t *testing.T) {
	p := lazyPi{Env: []string{"RIGROLL_LEAD=1", "RIGROLL_LATER=team_seat,team_links,task_stop"}}
	all := []string{"team_seat", "team_links", "task_stop"}
	for name, c := range map[string]struct {
		change func(*lazyPi)
		loaded []string
	}{
		"new":         {func(*lazyPi) {}, nil},
		"resumed":     {func(p *lazyPi) { p.Had, p.Gone = []string{"team_seat", "task_stop"}, []string{"task_stop"} }, []string{"team_seat"}},
		"old pi":      {func(p *lazyPi) { p.Old = true }, all},
		"no search":   {func(p *lazyPi) { p.NoFind = true }, all},
		"not a lead":  {func(p *lazyPi) { p.Env = []string{"RIGROLL_LATER=team_seat"} }, nil},
		"with a list": {func(p *lazyPi) { p.Tools = []string{"team_seat", "team_links", "task_stop", "tool_search"} }, nil},
	} {
		q := p
		c.change(&q)
		got := q.run(t)
		for _, n := range all {
			// Not the Lead, they are not even registered.
			if slices.Contains(got.Active, n) != slices.Contains(c.loaded, n) {
				t.Errorf("%s: %s loaded %v: %v", name, n, !slices.Contains(c.loaded, n), got.Active)
			}
		}
		if (name == "new" || name == "resumed" || name == "with a list") && (!slices.Contains(got.Active, "tool_search") || !sameSet(got.Later, all)) {
			t.Errorf("%s: active %v, marked %v", name, got.Active, got.Later)
		}
		if (name == "old pi" || name == "no search") && len(got.Later) != 0 {
			t.Errorf("%s: marked %v", name, got.Later)
		}
	}
}

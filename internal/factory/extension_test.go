package factory

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// extRun loads rigroll-tools.ts in node with a stand-in for Pi and runs
// the script body against it; it skips when node cannot load TypeScript.
func extRun(t *testing.T, extras, body string) string {
	t.Helper()
	return extRunAs(t, true, extras, body)
}

// extRunAs is extRun as the Lead or as another member.
func extRunAs(t *testing.T, lead bool, extras, body string) string {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "rigroll-tools.ts"), toolsExtension, 0o644)
	script := `const tools = {}; const calls = [];
const pi = { registerTool: (t) => { tools[t.name] = t; }, on() {},
  exec: async (cmd, args) => { calls.push([cmd, ...args].join(" ")); return { code: 0, stdout: "ok", stderr: "" }; } };
const mod = await import("./rigroll-tools.ts");
mod.default(pi);
` + body
	os.WriteFile(filepath.Join(dir, "run.mjs"), []byte(script), 0o644)
	cmd := exec.Command("node", "run.mjs")
	cmd.Dir = dir
	// A run from a member's own shell has that member's RIGROLL_LEAD and
	// RIGROLL_CAN_REBUILD; the case decides here, not the shell.
	cmd.Env = append(os.Environ(), "RIGROLL_LEAD=", "RIGROLL_CAN_REBUILD=", "RIGROLL_EXTRAS="+extras,
		"RIGROLL_URL=http://127.0.0.1:1", "RIGROLL_TOKEN=t") // calls reach a stubbed fetch only
	if lead {
		cmd.Env = append(cmd.Env, "RIGROLL_LEAD=1")
	}
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && strings.Contains(string(ee.Stderr), "Unknown file extension") {
			t.Skip("this node cannot load TypeScript")
		}
		t.Fatalf("%v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// The extension registers the extra tools only when RIGROLL_EXTRAS asks.
func TestTheExtensionRegistersOnlyTheExtrasAsked(t *testing.T) {
	list := `console.log(Object.keys(tools).join(","));`
	none := extRun(t, "", list)
	for _, x := range []string{"testhub", "browser", "git_view", "run_checks", "design"} {
		if strings.Contains(none, x) {
			t.Errorf("%s registered with no extras: %s", x, none)
		}
	}
	if got := extRun(t, "git", list); !strings.HasSuffix(got, ",git_view") {
		t.Errorf("git only: %s", got)
	}
	if got := extRun(t, "browser,checks,git", list); !strings.HasSuffix(got, ",testhub,browser,git_view,run_checks") {
		t.Errorf("all: %s", got)
	}
	if got := extRun(t, "git,design", list); !strings.HasSuffix(got, ",git_view,design") {
		t.Errorf("git and design: %s", got)
	}
}

// A member that is not the Lead carries none of the Lead's tools: their
// definitions would be sent with each of its requests for nothing. The gate
// in the extension (a description that starts "Lead only.") and the list of
// names for --tools agree.
func TestOnlyTheLeadCarriesTheLeadsTools(t *testing.T) {
	t.Setenv("RIGROLL_MAKES_TEAMS", "") // a Lead's shell has them
	t.Setenv("RIGROLL_GOALS", "")
	list := `console.log(Object.keys(tools).join(",") + "\n" + Object.values(tools).filter((t) => t.description.startsWith("Lead only.")).map((t) => t.name).join(","));`
	if got := extRunAs(t, false, "", list); got != strings.Join(TeamToolNames, ",") {
		t.Errorf("a member that is not the Lead got %s", got)
	}
	got := strings.Split(extRunAs(t, true, "", list), "\n")
	if len(got) != 2 || got[0] != strings.Join(append(append([]string{}, TeamToolNames...), LeadToolNames...), ",") && !sameNames(got[0], append(append([]string{}, TeamToolNames...), LeadToolNames...)) {
		t.Errorf("the Lead got %s", got)
	}
	if !sameNames(got[len(got)-1], LeadToolNames) {
		t.Errorf("marked Lead only: %s\nLeadToolNames:    %s", got[len(got)-1], strings.Join(LeadToolNames, ","))
	}
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	f.mu.Lock()
	defer f.mu.Unlock()
	if el, eb := strings.Join(f.memberEnv(f.member("lead")), " "), strings.Join(f.memberEnv(f.member("builder")), " "); !strings.Contains(el, "RIGROLL_LEAD=1") || strings.Contains(eb, "RIGROLL_LEAD") {
		t.Errorf("env: lead %q builder %q", el, eb)
	}
}

// sameNames says whether a comma list holds exactly these names.
func sameNames(list string, names []string) bool {
	got := strings.Split(list, ",")
	if len(got) != len(names) {
		return false
	}
	for _, n := range names {
		if !contains(got, n) {
			return false
		}
	}
	return true
}

// run_checks runs only go vet and go test, with a package inside the folder.
func TestRunChecksRunsOnlyFixedCommands(t *testing.T) {
	log := fakeGo(t, `echo "go $*" >> "$0.log"`)
	got := extRun(t, "checks", `
const rc = tools.run_checks;
await rc.execute("1", { which: "all" });
await rc.execute("2", { which: "test", package: "./internal/web/...", run: "TestThePage" });
for (const bad of [{ which: "test", package: "../other" }, { which: "test", package: "-exec=rm" }, { which: "test", run: "-exec" }, { which: "rm" }]) {
  try { await rc.execute("3", bad); console.log("let through " + JSON.stringify(bad)); } catch {}
}`)
	calls, _ := os.ReadFile(log)
	if got != "" || string(calls) != "go vet ./...\ngo test ./...\ngo test ./internal/web/... -run TestThePage\n" {
		t.Fatalf("%s\ncalls:\n%s", got, calls)
	}
}

// A screenshot comes back to the member as a picture in the same answer;
// one that cannot be read comes back as an order to open it with read.
func TestAScreenshotAnswerCarriesThePicture(t *testing.T) {
	png := filepath.Join(t.TempDir(), "settings.png")
	pic := []byte("\x89PNG\r\n\x1a\nnot-a-real-picture")
	os.WriteFile(png, pic, 0o644)
	body := func(path, action string) string {
		return `globalThis.fetch = async () => ({ ok: true, json: async () => ({ result: "Saved the screenshot as " + ` + strconv.Quote(path) + ` + ". List it in your hand-over with what it shows." }) });
const r = await tools.browser.execute("1", { action: ` + strconv.Quote(action) + ` });
console.log(JSON.stringify(r.content));`
	}
	var got []map[string]string
	if err := json.Unmarshal([]byte(extRun(t, "browser", body(png, "screenshot"))), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1]["type"] != "image" || got[1]["mimeType"] != "image/png" ||
		got[1]["data"] != base64.StdEncoding.EncodeToString(pic) || !strings.Contains(got[0]["text"], png) {
		t.Fatalf("screenshot answer: %v", got)
	}
	gone := filepath.Join(t.TempDir(), "gone.png")
	if err := json.Unmarshal([]byte(extRun(t, "browser", body(gone, "screenshot"))), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["type"] != "text" || !strings.Contains(got[0]["text"], "open "+gone+" with read") {
		t.Fatalf("missing file: %v", got)
	}
	// Any other action is text as before, even if its answer names a file.
	if err := json.Unmarshal([]byte(extRun(t, "browser", body(png, "snapshot"))), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["type"] != "text" {
		t.Fatalf("snapshot: %v", got)
	}
}

// team_read's schema offers the two detail parameters, each with a line.
func TestTeamReadOffersMemberAndLimit(t *testing.T) {
	got := extRun(t, "", `const p = tools.team_read.parameters.properties;
console.log(Object.keys(p).join(",") + "|" + p.member.description + "|" + p.limit.description + "|" + p.limit.type);`)
	if got != "what,team,member,limit,period|team: one seat or copy in full, e.g. builder: its prompt sections, tools and notes count|scale: how many Scaling lines (10)|number" {
		t.Fatalf("team_read parameters: %s", got)
	}
}

// The Lead's tools offer the Backlog: the lane of a new task and of a move,
// and task_list's backlog and archive; the prompt says when to use the lane.
func TestTheLeadsToolsAndPromptKnowTheBacklog(t *testing.T) {
	got := extRun(t, "", `const p = (n) => tools[n].parameters.properties;
console.log([p("task_create").lane.enum, p("team_task").lane.enum, p("task_move").lane.description.includes("backlog"), p("task_list").backlog.type, p("task_list").archived.type, p("task_list").words.type, p("team_links").into.enum].join("|"));`)
	if got != "waiting,backlog|waiting,backlog|true|boolean|boolean|string|waiting,backlog" {
		t.Fatalf("schemas: %s", got)
	}
	got = extRun(t, "", `console.log(tools.task_create.description + "|" + tools.task_move.description);`)
	for i, want := range []string{"Agreed work goes to waiting (the default), or waits for the tasks it needs", "The Backlog is only for ideas still to be decided: agreed work goes to waiting"} {
		if !strings.Contains(strings.Split(got, "|")[i], want) {
			t.Fatalf("no %q in %s", want, got)
		}
	}
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: project(t, buildOnly, "builder:implement"), TeamTools: true, Env: func(string) []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	const line = "The Backlog: the lane for ideas still to be decided, and nothing else. Work that is agreed never sits there"
	if !strings.Contains(f.composePrompt(f.member("lead"), f.work), line) || strings.Contains(f.composePrompt(f.member("builder"), f.work), line) {
		t.Fatal("the Lead's prompt alone must say when to use the Backlog")
	}
}

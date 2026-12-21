package factory

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// extRun loads rigroll-tools.ts in node with a stand-in for Pi and runs
// the script body against it; it skips when node cannot load TypeScript.
func extRun(t *testing.T, extras, body string) string {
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
	cmd.Env = append(os.Environ(), "RIGROLL_EXTRAS="+extras, "RIGROLL_MX=") // not the mx tools of the member running the tests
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

// run_checks runs only go vet and go test, with a package inside the folder.
func TestRunChecksRunsOnlyFixedCommands(t *testing.T) {
	got := extRun(t, "checks", `
const rc = tools.run_checks;
await rc.execute("1", { which: "all" });
await rc.execute("2", { which: "test", package: "./internal/web/...", run: "TestThePage" });
for (const bad of [{ which: "test", package: "../other" }, { which: "test", package: "-exec=rm" }, { which: "test", run: "-exec" }, { which: "rm" }]) {
  try { await rc.execute("3", bad); calls.push("let through " + JSON.stringify(bad)); } catch {}
}
console.log(calls.join("|"));`)
	if got != "go vet ./...|go test ./...|go test ./internal/web/... -run TestThePage" {
		t.Fatalf("calls: %s", got)
	}
}

package factory

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// longTool is a tool call that runs until its gate opens or it is ended.
func longTool(t *testing.T, tool, command string) (map[string]any, pitest.Gate) {
	gate := pitest.NewGate(t)
	return map[string]any{"name": tool, "args": map[string]any{"command": command}, "until": gate.File}, gate
}

// atLongRun opens a team whose Builder runs the tool calls in its own chat.
func atLongRun(t *testing.T, tools ...map[string]any) (*Factory, string) {
	t.Helper()
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "Start the long run", Reply: "Ran.", Tools: tools, Parallel: true})
	f := open(t, dir)
	if _, err := f.Say("builder", "Start the long run", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the calls", func() bool { return len(toolEvents(f, "tool")) == len(tools) })
	return f, log
}

func toolEvents(f *Factory, kind string) (out []Event) {
	for _, e := range f.Since(0) {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

// deliveredOnce waits for the member's answer to the message, then checks it
// was given once, as a steer into the turn under way, which nothing aborted.
func deliveredOnce(t *testing.T, f *Factory, log string) {
	t.Helper()
	waitFor(t, "the answer to the message", func() bool {
		for _, e := range f.Since(0) {
			if e.Kind == "text" && strings.HasPrefix(e.Text, "Done: From Lead (lead)") {
				return true
			}
		}
		return false
	})
	b, _ := os.ReadFile(log)
	given := 0
	for line := range strings.Lines(string(b)) {
		if strings.Contains(line, "Stop waiting") {
			given++
			if !strings.Contains(line, `"type":"steer"`) {
				t.Errorf("not steered: %s", line)
			}
		}
	}
	if given != 1 || strings.Contains(string(b), `"type":"abort"`) {
		t.Errorf("given %d times:\n%s", given, b)
	}
}

func TestTheLeadsMessageEndsEveryRunningCommand(t *testing.T) {
	a, _ := longTool(t, "bash", "sleep 1500")
	b, _ := longTool(t, "powershell", "Start-Sleep 1500")
	f, log := atLongRun(t, a, b)
	out, err := f.MessageMember("lead", "builder", "Stop waiting", "", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Delivered to Builder.", "Ended `sleep 1500`, which had run ", "Ended `Start-Sleep 1500`, which had run "} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in %q", want, out)
		}
	}
	deliveredOnce(t, f, log)
}

func TestACommandThatEndsByItselfStillLeavesTheMessageOnce(t *testing.T) {
	a, _ := longTool(t, "bash", "go test ./...")
	a["finishes"] = true
	f, log := atLongRun(t, a)
	out, err := f.MessageMember("lead", "builder", "Stop waiting", "", true)
	if err != nil || !strings.Contains(out, "`go test ./...` finished by itself after ") {
		t.Fatalf("%q %v", out, err)
	}
	deliveredOnce(t, f, log)
}

func TestAnEditIsLeftToFinishAndTheMessageComesAfter(t *testing.T) {
	sleep, _ := longTool(t, "bash", "sleep 1500")
	edit, editing := longTool(t, "edit", "")
	f, log := atLongRun(t, sleep, edit)
	out, err := f.MessageMember("lead", "builder", "Stop waiting", "", true)
	if err != nil || !strings.Contains(out, "Ended `sleep 1500`") || strings.Contains(out, "edit") {
		t.Fatalf("%q %v", out, err)
	}
	if n := len(toolEvents(f, "tool_end")); n != 1 {
		t.Fatalf("%d calls ended, want the command only", n)
	}
	editing.Open()
	waitFor(t, "the edit's end", func() bool { return len(toolEvents(f, "tool_end")) == 2 })
	deliveredOnce(t, f, log)
}

func TestWithoutTheChoiceAMessageWaitsForTheCommand(t *testing.T) {
	a, gate := longTool(t, "bash", "sleep 1500")
	f, log := atLongRun(t, a)
	if _, err := f.MessageMember("analyst", "builder", "Stop waiting", "", true); err == nil || !strings.HasPrefix(err.Error(), "Only the Lead") {
		t.Fatalf("a member that is not the Lead: %v", err)
	}
	if b, _ := os.ReadFile(log); strings.Contains(string(b), "Stop waiting") {
		t.Fatalf("the refused message was sent:\n%s", b)
	}
	out, err := f.MessageMember("lead", "builder", "Stop waiting", "", false)
	if err != nil || out != "Delivered to Builder." {
		t.Fatalf("%q %v", out, err)
	}
	if b, _ := os.ReadFile(log); strings.Contains(string(b), "rigroll-end") {
		t.Fatalf("a command was ended:\n%s", b)
	}
	if n := len(toolEvents(f, "tool_end")); n != 0 {
		t.Fatalf("%d calls ended", n)
	}
	gate.Open()
	deliveredOnce(t, f, log)
}

func TestWithNoCommandRunningTheLeadIsTold(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	out, err := f.MessageMember("lead", "builder", "Stop waiting", "", true)
	if err != nil || out != "Delivered to Builder. No command was running; the message went as usual." {
		t.Fatalf("%q %v", out, err)
	}
	waitFor(t, "delivery", func() bool { b, _ := os.ReadFile(log); return strings.Contains(string(b), "Stop waiting") })
}

// The extension ends only the calls it is told to, also one Pi has not begun
// to run, and says so in a result that is no failure; a Stop of the turn and
// a command's own end stay as they are. Only the Lead's tool has the choice.
func TestTheExtensionEndsACommandByItsOwnSignal(t *testing.T) {
	got := extRunAs(t, true, "", `const ends = mod.ender();
const def = ends.wrap({ name: "bash", execute: (id, p, signal) => new Promise((ok, fail) => {
  const cut = () => fail(new Error("half\n\nCommand aborted"));
  if (signal.aborted) return cut();
  signal.addEventListener("abort", cut);
  if (p.quick) ok("its own result");
}) });
const turn = new AbortController();
const show = (name, p) => p.then((r) => console.log(name, JSON.stringify(r.content?.[0].text ?? r), r.isError ?? false), (e) => console.log(name, "threw", JSON.stringify(e.message)));
const a = show("ended", def.execute("a", {}, turn.signal));
ends.end(["a", "early"]);
await a;
await show("early", def.execute("early", {}, turn.signal));
await show("quick", def.execute("b", { quick: true }, turn.signal));
const c = show("stopped", def.execute("c", {}, turn.signal));
turn.abort();
await c;
const p = tools.message_member.parameters;
console.log(p.properties.end_command.type, p.required.join(","), /half done/.test(p.properties.end_command.description));`)
	ended := `"half\n\n` + endedMark + ` 0 s. It did not fail on its own; it may have left work half done." false`
	want := "ended " + ended + "\nearly " + ended + "\nquick \"its own result\" false\nstopped threw \"half\\n\\nCommand aborted\"\nboolean to,text true"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	got = extRunAs(t, false, "", `console.log(Object.keys(tools.message_member.parameters.properties).join(","));`)
	if got != "to,text,about" {
		t.Errorf("a member's parameters: %s", got)
	}
}

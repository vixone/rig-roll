package factory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/testhub"
)

// browserFake gives the builder a browser on a test hub with no process, and
// a fake playwright-cli that writes down every call: run returns them, the
// settle wait shown as SETTLE. A call with "gone" in it fails; a press takes
// a while and writes its start and end.
func browserFake(t *testing.T) (f *Factory, run func() []string) {
	t.Helper()
	dir := project(t, linear, "analyst:spec", "builder:implement")
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "builder", "worker.md"),
		[]byte("---\nworkerRole: implement\nx-rig-roll:\n  extras: [browser]\n---\n## Role\n\nYou build.\n"), 0o644)
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	m, work, err := f.toolMember("builder", "browser")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(testhub.LayoutOf(work).Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f.tests.mu.Lock()
	f.tests.hubs[m.Copy] = testhub.Fake("http://127.0.0.1:1")
	f.tests.mu.Unlock()

	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	script := filepath.Join(bin, "playwright-cli")
	os.WriteFile(script, []byte(`#!/bin/sh
all=$(printf '%s ' "$@" | tr '\n' ' ')
case "$all" in *MutationObserver*) echo "SETTLE" >>'`+log+`'; exit 0;; esac
echo "$all" >>'`+log+`'
for a in "$@"; do case "$a" in --filename=*) echo png >"${a#--filename=}";; esac; done
case "$all" in
*gone*) echo "No element gone on the page."; exit 1;;
*" press "*) sleep 0.2; echo "end $all" >>'`+log+`';;
*document.title*) echo '"rig-roll"';;
*" snapshot "*) printf -- '- button "Go" [ref=e15]\n- link "Home" [ref=e16]\n';;
*) echo ran;;
esac
`), 0o755)
	old := testhub.Command
	testhub.Command = script
	t.Cleanup(func() { testhub.Command = old })
	return f, func() []string {
		b, _ := os.ReadFile(log)
		os.Remove(log)
		var out []string
		session := "-s=" + f.session(m) + " "
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if l != "" {
				out = append(out, strings.TrimSpace(strings.Replace(l, session, "", 1)))
			}
		}
		return out
	}
}

func steps(f *Factory, s ...testhub.Call) (string, error) {
	return f.Browser("builder", testhub.Call{Action: "steps", Steps: s})
}

// The steps run in order in one call; the answer has a line for each, with
// what eval and snapshot gave back and the path of each screenshot. Every
// screenshot waits for the page first.
func TestBrowserStepsRunInOrderAndAnswer(t *testing.T) {
	f, ran := browserFake(t)
	out, err := steps(f,
		testhub.Call{Action: "open"},
		testhub.Call{Action: "resize", Width: 1440, Height: 900},
		testhub.Call{Action: "screenshot", Name: "wide"},
		testhub.Call{Action: "click", Target: "e15"},
		testhub.Call{Action: "eval", Code: "() => document.title"},
		testhub.Call{Action: "snapshot"},
		testhub.Call{Action: "screenshot"},
		testhub.Call{Action: "screenshot", Full: true},
	)
	if err != nil {
		t.Fatal(err)
	}
	paths := regexp.MustCompile(`screenshot: (\S+\.png)`).FindAllStringSubmatch(out, -1)
	if len(paths) != 3 || filepath.Base(paths[0][1]) != "wide.png" || paths[1][1] == paths[2][1] {
		t.Fatalf("paths %v in:\n%s", paths, out)
	}
	for _, p := range paths {
		if _, err := os.Stat(p[1]); err != nil {
			t.Error(err)
		}
	}
	want := fmt.Sprintf("1. open: done\n2. resize 1440×900: done\n3. screenshot: %s\n4. click e15: done\n5. eval: \"rig-roll\"\n6. snapshot:\n- button \"Go\" [ref=e15]\n- link \"Home\" [ref=e16]\n7. screenshot: %s\n8. screenshot: %s", paths[0][1], paths[1][1], paths[2][1])
	if out != want {
		t.Fatalf("answer:\n%s\nwant:\n%s", out, want)
	}
	log := ran()
	for i, w := range []string{"close", "open http://127.0.0.1:1/", "resize 1440 900", "SETTLE", "screenshot --filename=" + paths[0][1], "click e15", "--raw eval () => document.title", "--raw snapshot", "SETTLE", "screenshot", "SETTLE", "screenshot"} {
		if i >= len(log) || !strings.HasPrefix(log[i], w) {
			t.Fatalf("call %d is not %q: %q", i, w, log)
		}
	}
	if len(log) != 12 {
		t.Fatalf("calls: %q", log)
	}
}

// A screenshot asked for alone waits for the page too, and answers as before.
func TestAScreenshotAloneWaitsForThePage(t *testing.T) {
	f, ran := browserFake(t)
	out, err := f.Browser("builder", testhub.Call{Action: "screenshot", Name: "one"})
	if err != nil || !strings.HasPrefix(out, "Saved the screenshot as ") || !strings.Contains(out, "one.png. List it") {
		t.Fatalf("%q %v", out, err)
	}
	if log := ran(); len(log) != 2 || log[0] != "SETTLE" || !strings.HasPrefix(log[1], "screenshot ") {
		t.Fatalf("calls: %q", log)
	}
	if out, err := f.Browser("builder", testhub.Call{Action: "eval", Code: "() => document.title"}); err != nil || out != `"rig-roll"` {
		t.Fatalf("eval alone: %q %v", out, err)
	}
	if log := ran(); len(log) != 1 || strings.Contains(log[0], "--raw") {
		t.Fatalf("calls: %q", log)
	}
}

func TestBrowserStepsRefusedBeforeAnyRuns(t *testing.T) {
	f, ran := browserFake(t)
	reload := testhub.Call{Action: "reload"}
	many := make([]testhub.Call, testhub.MaxSteps+1)
	for i := range many {
		many[i] = reload
	}
	for want, s := range map[string][]testhub.Call{
		"at most 30 steps": many,
		"Step 2 is steps":  {reload, {Action: "steps", Steps: []testhub.Call{reload}}},
		"Give the steps":   nil,
	} {
		if out, err := steps(f, s...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q: %q %v", want, out, err)
		}
	}
	if log := ran(); log != nil {
		t.Fatalf("ran: %q", log)
	}
	if out, err := steps(f, many[:testhub.MaxSteps]...); err != nil || !strings.HasSuffix(out, "30. reload: done") {
		t.Fatalf("30 steps: %q %v", out, err)
	}
}

// A step that is forbidden, or fails, ends the run: the answer names it, the
// error and the steps not run, and keeps what was done before.
func TestAFailedBrowserStepEndsTheRun(t *testing.T) {
	f, ran := browserFake(t)
	for want, bad := range map[string]testhub.Call{
		"only opens pages on this computer": {Action: "goto", URL: "https://example.com/"},
		"is not allowed":                    {Action: "goto", URL: "http://127.0.0.1:2/"},
		"eval may only read the page":       {Action: "eval", Code: "() => location.reload()"},
		"is not a plain file name":          {Action: "screenshot", Name: "../out"},
		"No element gone on the page.":      {Action: "click", Target: "gone"},
		`no action "run-code"`:              {Action: "run-code"},
	} {
		out, err := steps(f, testhub.Call{Action: "reload"}, bad, testhub.Call{Action: "press", Key: "Enter"}, testhub.Call{Action: "screenshot", Name: "after"})
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []string{"Stopped at step 2 of 4", "1. reload: done", "2. " + bad.Action, "failed: ", want, "Not run: 3. press Enter, 4. screenshot"} {
			if !strings.Contains(out, w) {
				t.Errorf("no %q in:\n%s", w, out)
			}
		}
		log := ran()
		if len(log) < 1 || log[0] != "reload" || strings.Contains(strings.Join(log, "|"), "press") || len(log) > 2 {
			t.Errorf("%s: ran %q", want, log)
		}
	}
}

// A long run of long answers keeps every step's line and cuts the rest.
func TestBrowserStepsAnswerIsCapped(t *testing.T) {
	f, _ := browserFake(t)
	long := testhub.Call{Action: "eval", Code: "() => document.title + '" + strings.Repeat("x", 10) + "'"}
	s := make([]testhub.Call, testhub.MaxSteps)
	for i := range s {
		s[i] = long
	}
	old := stepsMost
	stepsMost = 40
	t.Cleanup(func() { stepsMost = old })
	out, err := steps(f, s...)
	if err != nil || strings.Count(out, `"rig-roll"`) != 4 || !strings.Contains(out, "30. eval: (left out") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// Two calls to one copy's browser run one after another, never mixed.
func TestBrowserCallsOfOneCopyRunOneAfterAnother(t *testing.T) {
	f, ran := browserFake(t)
	var wg sync.WaitGroup
	for _, keys := range [][]string{{"a", "b"}, {"c", "d"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := steps(f, testhub.Call{Action: "press", Key: keys[0]}, testhub.Call{Action: "press", Key: keys[1]}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var got string
	for _, l := range ran() {
		got += l[len(l)-1:]
	}
	if got != "aabbccdd" && got != "ccddaabb" {
		t.Fatalf("the calls mixed: %s", got)
	}
}

// The tool offers steps with an example of two sizes and two states, runs a
// block of calls in the order sent, and hands back no picture for steps.
func TestTheBrowserToolOffersSteps(t *testing.T) {
	png := filepath.Join(t.TempDir(), "a.png")
	os.WriteFile(png, []byte("png"), 0o644)
	got := extRun(t, "browser", `globalThis.fetch = async () => ({ ok: true, json: async () => ({ result: "1. screenshot: `+png+`" }) });
const b = tools.browser, s = b.parameters.properties.steps;
const r = await b.execute("1", { action: "steps", steps: [{ action: "screenshot" }] });
console.log(JSON.stringify({ mode: b.executionMode, type: s.type, item: Object.keys(s.items.properties).join(","), max: s.maxItems ?? null, content: r.content.map((c) => c.type), description: b.description }));`)
	var v struct {
		Mode, Type, Item, Description string
		Max                           *int
		Content                       []string
	}
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Fatal(err, got)
	}
	if v.Mode != "sequential" || v.Type != "array" || v.Item != "action,url,target,text,key,name,code,width,height,full" || v.Max != nil || strings.Join(v.Content, ",") != "text" {
		t.Fatalf("%+v", v)
	}
	// The example is a call the tool takes: two sizes, two states.
	i := strings.Index(v.Description, `{"action":"steps"`)
	if i < 0 || !strings.Contains(v.Description, "For a set of screenshots use steps") {
		t.Fatal(v.Description)
	}
	var ex testhub.Call
	if err := json.Unmarshal([]byte(v.Description[i:]), &ex); err != nil {
		t.Fatal(err)
	}
	var widths, shots, clicks int
	seen := map[int]bool{}
	for _, c := range ex.Steps {
		switch c.Action {
		case "resize":
			if !seen[c.Width] {
				seen[c.Width], widths = true, widths+1
			}
		case "screenshot":
			shots++
		case "click":
			clicks++
		}
	}
	if widths != 2 || shots != 4 || clicks != 1 {
		t.Fatalf("example: %d widths, %d screenshots, %d clicks", widths, shots, clicks)
	}
}

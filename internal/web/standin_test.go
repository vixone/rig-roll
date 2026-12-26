package web

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// standIns writes a file for node to load before a test's script: every
// top-level function of the page is a global that does nothing, so a cut-out
// function may call one the test did not supply. What the script declares or
// assigns wins, and a name the page does not define is still not defined. A
// failed test names the stand-ins that were called.
func standIns(t *testing.T, dir string) string {
	t.Helper()
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^(?:async )?function ([\w$]+)\(`).FindAllStringSubmatch(pageScript(t), -1) {
		names = append(names, m[1])
	}
	log, preload := filepath.Join(dir, "standins.log"), filepath.Join(dir, "standins.js")
	list, _ := json.Marshal(names)
	// In a block of its own, so it declares no name the script might use.
	js := `(() => {
  const fs = require('fs');
  for (const name of ` + string(list) + `) {
    let called = false;
    globalThis[name] = function () { if (!called) { called = true; fs.appendFileSync(` + jsString(log) + `, name + ' '); } };
  }
})();
`
	if err := os.WriteFile(preload, []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if b, err := os.ReadFile(log); err == nil && t.Failed() {
			t.Logf("stand-ins called (page.html functions the test did not supply; they did nothing): %s", strings.Join(strings.Fields(string(b)), ", "))
		}
	})
	return preload
}

func TestPageStandIns(t *testing.T) {
	// The cases that must fail, or say nothing, run in a copy of this program.
	switch os.Getenv("RIGROLL_STANDIN_CASE") {
	case "typo":
		node(t, "rendr()")
		return
	case "throw":
		node(t, "render(); render(); throw new Error('boom')")
		return
	case "gofail":
		node(t, "toast('x')")
		t.Fatal("the Go check failed")
	case "pass":
		node(t, "toast('x')")
		return
	}

	got := node(t, "function f() { render(); return toast('x') }\nconsole.log(f(), typeof forgetServer)")
	if got != "undefined function" {
		t.Errorf("a page function the test did not supply: %q", got)
	}
	got = node(t, `function render() { return 'function' }
const toast = () => 'const'
let lead = () => 'let'
money = () => 'assigned'
console.log(render(), toast(), lead(), money())`)
	if got != "function const let assigned" {
		t.Errorf("what the test supplies is not used: %q", got)
	}

	for _, c := range []struct {
		name  string
		fails bool
		says  []string
	}{
		{"typo", true, []string{"rendr is not defined"}},
		{"throw", true, []string{"boom", "they did nothing): render\n"}},
		{"gofail", true, []string{"the Go check failed", "they did nothing): toast\n"}},
		{"pass", false, nil},
	} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPageStandIns$", "-test.v")
		cmd.Env = append(os.Environ(), "RIGROLL_STANDIN_CASE="+c.name)
		out, err := cmd.CombinedOutput()
		if (err != nil) != c.fails {
			t.Errorf("%s: %v\n%s", c.name, err, out)
		}
		for _, want := range c.says {
			if !strings.Contains(string(out), want) {
				t.Errorf("%s: the output does not say %q\n%s", c.name, want, out)
			}
		}
		if !c.fails && strings.Contains(string(out), "stand-ins") {
			t.Errorf("%s: a passing test names stand-ins\n%s", c.name, out)
		}
	}
}

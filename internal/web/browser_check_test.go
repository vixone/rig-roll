package web

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/testhub"
)

// The page is drawn in a real browser, on the test hub's team with the stand-in Pi,
// and three layout rules hold in every view and window: nothing scrolls
// sideways, nothing is drawn over an open window, and the headings in a row
// are equally high. Each width is split in two, so no test takes too long.

//go:embed testdata/rules.js
var layoutRules string

// longTitle is the seeded task with a very long word (testhub/seed.go).
const longTitle = "Fix TestAMessageToARoleReachesTheCopyOnTheTaskAndNotBeside"

func TestLayoutOfPagesAt1600(t *testing.T)   { checkLayout(t, 1600, "pages") }
func TestLayoutOfPagesAt1280(t *testing.T)   { checkLayout(t, 1280, "pages") }
func TestLayoutOfPagesAt1000(t *testing.T)   { checkLayout(t, 1000, "pages") }
func TestLayoutOfWindowsAt1600(t *testing.T) { checkLayout(t, 1600, "windows") }
func TestLayoutOfWindowsAt1280(t *testing.T) { checkLayout(t, 1280, "windows") }
func TestLayoutOfWindowsAt1000(t *testing.T) { checkLayout(t, 1000, "windows") }

// A layoutFault is one broken rule.
type layoutFault struct {
	View, Rule, Element, Detail string
}

// A layoutException is a fault left for later. It hides that element in that
// view at that width, and nothing else.
type layoutException struct {
	view    string
	width   int
	element string
	reason  string
}

var layoutExceptions []layoutException

func excepted(list []layoutException, width int, f layoutFault) bool {
	for _, x := range list {
		if x.view == f.View && x.width == width && x.element == f.Element {
			return true
		}
	}
	return false
}

func TestLayoutExceptionHidesOnlyItsOwnFault(t *testing.T) {
	list := []layoutException{{view: "Board", width: 1000, element: "aside.tm", reason: "a test"}}
	f := layoutFault{View: "Board", Element: "aside.tm"}
	if !excepted(list, 1000, f) {
		t.Error("the exception does not hide its own fault")
	}
	if excepted(list, 1280, f) {
		t.Error("the exception hides the fault at another width")
	}
	if excepted(list, 1000, layoutFault{View: "Chat", Element: "aside.tm"}) {
		t.Error("the exception hides the fault in another view")
	}
	if excepted(list, 1000, layoutFault{View: "Board", Element: "body"}) {
		t.Error("the exception hides another element")
	}
}

func checkLayout(t *testing.T, width int, part string) {
	if _, err := exec.LookPath(testhub.Command); err != nil {
		t.Skipf("skipped: %s is not installed, so the page was not drawn in a browser", testhub.Command)
	}
	e := testHubTeam(t)
	dir := t.TempDir()
	config := filepath.Join(dir, "browser.json")
	if err := testhub.WriteConfig(config, dir, []string{e.origin()}); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{"url": e.origin(), "team": "test-team", "long": longTitle, "width": width, "part": part})
	script := filepath.Join(dir, "rules-run.js")
	if err := os.WriteFile(script, fmt.Appendf(nil, "async page => (%s)(page, %s)", layoutRules, args), 0o644); err != nil {
		t.Fatal(err)
	}
	session := fmt.Sprintf("layout-%d-%d-%s", os.Getpid(), width, part)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	browser := func(ctx context.Context, args ...string) []byte {
		cmd := exec.CommandContext(ctx, testhub.Command, append([]string{"-s=" + session, "--raw"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v\n%s", testhub.Command, args[0], err, out)
		}
		return out
	}
	t.Cleanup(func() { browser(context.Background(), "close") })
	browser(ctx, "open", "--config="+config)
	out := browser(ctx, "run-code", "--filename="+script)
	var found struct {
		Faults  []layoutFault
		Missing []string
	}
	if err := json.Unmarshal(out, &found); err != nil || found.Faults == nil {
		t.Fatalf("the rules did not run: %v\n%s", err, out)
	}
	for _, m := range found.Missing {
		t.Errorf("at %d px: %s", width, m)
	}
	for _, f := range found.Faults {
		if !excepted(layoutExceptions, width, f) {
			t.Errorf("at %d px, %s: %s %s (%s)", width, f.View, f.Element, f.Rule, f.Detail)
		}
	}
}

// testHubTeam serves the test hub's team, with its seed tasks and the
// stand-in Pi, from this test program: the page under test is the one built
// into it, and no second rig-roll has to be built first.
func testHubTeam(t *testing.T) *env {
	t.Helper()
	e := startTemplate(t, "starter", "../../templates/starter")
	var rules []pitest.Rule
	if err := json.Unmarshal(testhub.Script(), &rules); err != nil {
		t.Fatal(err)
	}
	pitest.Use(t, rules...)
	project := e.project()
	if err := testhub.WriteNotes(project); err != nil {
		t.Fatal(err)
	}
	if resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": "Test team", "project": project, "template": "starter"}, nil); resp.StatusCode != 200 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	if err := testhub.Seed(e.origin()); err != nil {
		t.Fatal(err)
	}
	return e
}

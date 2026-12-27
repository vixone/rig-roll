package web

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/testhub"
)

// The page is drawn in a real browser, on the test hub's team with the stand-in Pi,
// and five layout rules hold in every view and window: nothing scrolls
// sideways, nothing is drawn over an open window, the headings in a row are
// equally high, a message box stays inside what holds it, and the bar under a
// team's page is one centred column, a chat's as wide as its conversation.
// Each width is split into parts, so no test takes too long.
// A window covers the page, which the pages' and the chat's tests draw at three
// widths and more, so the windows take only the widest and the narrowest.

//go:embed testdata/rules.js
var layoutRules string

func TestLayoutOfPagesAt1280(t *testing.T)   { checkLayout(t, 1280, "pages") }
func TestLayoutOfPagesAt1024(t *testing.T)   { checkLayout(t, 1024, "pages") }
func TestLayoutOfPagesAt800(t *testing.T)    { checkLayout(t, 800, "pages") }
func TestLayoutOfWindowsAt1280(t *testing.T) { checkLayout(t, 1280, "windows") }
func TestLayoutOfWindowsAt800(t *testing.T)  { checkLayout(t, 800, "windows") }

// Chat and Analytics, and the Settings pages. Analytics has a layout of its own
// above 1520px.
func TestLayoutOfChatAndAnalyticsAt1600(t *testing.T) { checkLayout(t, 1600, "chat") }
func TestLayoutOfChatAndAnalyticsAt1280(t *testing.T) { checkLayout(t, 1280, "chat") }
func TestLayoutOfChatAndAnalyticsAt1024(t *testing.T) { checkLayout(t, 1024, "chat") }
func TestLayoutOfChatAndAnalyticsAt800(t *testing.T)  { checkLayout(t, 800, "chat") }
func TestLayoutOfSettingsAt1280(t *testing.T)         { checkLayout(t, 1280, "settings") }
func TestLayoutOfSettingsAt800(t *testing.T)          { checkLayout(t, 800, "settings") }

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
	args, _ := json.Marshal(map[string]any{"url": e.origin(), "team": "test-team", "long": testhub.LongTask, "width": width, "part": part})
	script := filepath.Join(dir, "rules-run.js")
	if err := os.WriteFile(script, fmt.Appendf(nil, "async page => (%s)(page, %s)", layoutRules, args), 0o644); err != nil {
		t.Fatal(err)
	}
	// Chrome's profile lands in TMPDIR and stays there when the browser is
	// killed, so it gets a folder of its own, short enough for a socket's path.
	tmp, err := os.MkdirTemp("/tmp", "layout")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	session := fmt.Sprintf("layout-%d-%d-%s", os.Getpid(), width, part)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	browser := func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, testhub.Command, append([]string{"-s=" + session, "--raw"}, args...)...)
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "TMPDIR="+tmp)
		out, err := cmd.CombinedOutput()
		if err != nil {
			err = fmt.Errorf("%s %s: %w\n%s", testhub.Command, args[0], err, out)
		}
		return out, err
	}
	var found struct {
		Browser int // the browser's process
		Faults  []layoutFault
		Missing []string
	}
	t.Cleanup(func() {
		// `close` waits for Chrome to shut down, long seconds on a busy
		// computer. Nothing in it is kept, so it is killed, with its helpers:
		// the browser leads a process group of its own.
		if found.Browser > 1 && syscall.Kill(-found.Browser, syscall.SIGKILL) == nil {
			// They die a moment later and write the profile until then.
			for end := time.Now().Add(5 * time.Second); syscall.Kill(-found.Browser, 0) == nil && time.Now().Before(end); {
				time.Sleep(10 * time.Millisecond)
			}
			return
		}
		browser(context.Background(), "close")
	})
	// The browser starts while the team is seeded: each takes seconds.
	opened := make(chan error, 1)
	go func() {
		_, err := browser(ctx, "open", "--config="+config)
		opened <- err
	}()
	seeded := testhub.Seed(e.origin(), testhub.LongTask, "Add a search box to the model list")
	if err := errors.Join(<-opened, seeded); err != nil {
		t.Fatal(err)
	}
	writeSessionLog(t, e)
	out, err := browser(ctx, "run-code", "--filename="+script)
	if err != nil {
		t.Fatal(err)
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

// testHubTeam serves a new team of the test hub, with its stand-in Pi and
// notes, from this test program: the page under test is the one built into it,
// and no second rig-roll has to be built first. testhub.Seed gives it its
// tasks.
func testHubTeam(t *testing.T) *env {
	t.Helper()
	e := startTemplate(t, "starter", "../../templates/starter")
	connectPhone(e) // the Phone window opens only with a phone bridge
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
	return e
}

// writeSessionLog gives the team one conversation, of the first seed task: the
// stand-in writes none, and without one Analytics draws no chart and a seat's
// page is empty. The task must be there, or rig-roll tidies the log away.
func writeSessionLog(t *testing.T, e *env) {
	t.Helper()
	logs := filepath.Join(e.hub.Factory("test-team").Dir(), "sessions")
	log := fmt.Sprintf(`{"type":"message","id":"u","timestamp":%[1]q,"message":{"role":"user","content":[{"type":"text","text":"# T-1: %[2]s"}]}}
{"type":"message","id":"a","timestamp":%[1]q,"message":{"role":"assistant","content":[{"type":"text","text":"Done"}],"usage":{"input":90000,"cacheRead":10000,"output":5000,"cost":{"total":1234.56}}}}
`, time.Now().UTC().Format(time.RFC3339), testhub.LongTask)
	if err := errors.Join(os.MkdirAll(logs, 0o755), os.WriteFile(filepath.Join(logs, "2026-12-01T00-00-00-000Z_test-team-builder-T-1.jsonl"), []byte(log), 0o644)); err != nil {
		t.Fatal(err)
	}
}

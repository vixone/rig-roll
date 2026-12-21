package factory

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// No test reads the owner's own Pi folder or opens his browser.
var (
	testPiDir = "/nonexistent/rig-roll-test/pi-agent"
	openedMu  sync.Mutex
	opened    []string
)

func init() {
	ownerPiDir = func() string { return testPiDir }
	openInBrowser = func(u string) error {
		openedMu.Lock()
		opened = append(opened, u)
		openedMu.Unlock()
		return nil
	}
}

// fakeLauncher stands in for impeccable's launcher: it logs its arguments
// in calls.log of the folder it runs in; live starts a helper (a sleep)
// and names it in .impeccable/live/server.json as the real one does.
const fakeLauncher = `#!/bin/sh
echo "$@" >> calls.log
case "$1" in
live)
  mkdir -p .impeccable/live
  sleep 60 >/dev/null 2>&1 &
  echo "{\"pid\":$!,\"port\":8400}" > .impeccable/live/server.json
  echo "{\"ok\":true,\"pageUrls\":[\"file://$PWD/index.html\"],\"_instructions\":\"open file://$PWD/index.html then run $0 live-poll\"}"
  ;;
live-poll) echo '{"type":"accept","id":"5c809c42","variantId":"2"}' ;;
live-server)
  if [ -f .impeccable/live/server.json ]; then
    kill $(sed 's/.*"pid":\([0-9]*\).*/\1/' .impeccable/live/server.json) 2>/dev/null
    rm -f .impeccable/live/server.json
  fi
  echo "Stopped live server on port 8400."
  ;;
*) echo "ok $1" ;;
esac
`

// fakeImpeccable makes an owner's Pi folder with impeccable installed as
// the npm package, and gives the skill's folder.
func fakeImpeccable(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake launcher is a shell script")
	}
	pi := t.TempDir()
	old := testPiDir
	testPiDir = pi
	t.Cleanup(func() { testPiDir = old })
	os.WriteFile(filepath.Join(pi, "settings.json"), []byte(`{"packages":["npm:other-thing",{"source":"npm:@herbertgao/pi-impeccable@0.7.7"}]}`), 0o644)
	pkg := filepath.Join(pi, "npm", "node_modules", "@herbertgao", "pi-impeccable")
	skill := filepath.Join(pkg, "skills", "impeccable")
	os.MkdirAll(filepath.Join(skill, "scripts"), 0o755)
	os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"@herbertgao/pi-impeccable","pi":{"skills":["./skills"]}}`), 0o644)
	os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: impeccable\ndescription: design\n---\nDesign.\n"), 0o644)
	os.WriteFile(filepath.Join(skill, "scripts", "impeccable"), []byte(fakeLauncher), 0o755)
	return skill
}

// designTeam is a team whose Lead only reads and has the extras git and
// design; the builder has none.
func designTeam(t *testing.T) string {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "lead", "worker.md"),
		[]byte("---\nworkerRole: foreman\nx-rig-roll:\n  tools: [read, grep, find, ls]\n  extras: [git, design]\n---\n## Role\n\nYou lead.\n"), 0o644)
	return dir
}

func openTeam(t *testing.T, dir string) *Factory {
	t.Helper()
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, Env: func(string) []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// piArgs waits for a member's Pi to start and gives its arguments.
func piArgs(t *testing.T, dir, m string) string {
	t.Helper()
	p := filepath.Join(dir, ".rig-roll", "sessions", "fake_test-"+m+".args.json")
	var b []byte
	waitFor(t, m+" started", func() bool {
		var err error
		b, err = os.ReadFile(p)
		return err == nil
	})
	return string(b)
}

// The Lead, whose spec asks for design, gets the owner's impeccable skill
// and the tool design; the other members get neither.
func TestDesignGoesOnlyToTheRoleThatAsksForIt(t *testing.T) {
	skill := fakeImpeccable(t)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	f.Say("lead", "hello", "")
	f.Say("builder", "hello", "")
	f.Say("analyst", "hello", "")
	lead := piArgs(t, dir, "lead")
	if !strings.Contains(lead, `"--skill","`+skill+`"`) || !strings.Contains(lead, ",git_view,design") {
		t.Fatalf("the Lead's args: %s", lead)
	}
	for _, m := range []string{"builder", "analyst"} {
		if a := piArgs(t, dir, m); strings.Contains(a, "impeccable") || strings.Contains(a, "design") {
			t.Fatalf("%s got design: %s", m, a)
		}
	}
	f.mu.Lock()
	env := strings.Join(f.memberEnv(f.member("lead")), " ")
	pl, pb := f.composePrompt(f.member("lead"), f.work), f.composePrompt(f.member("builder"), f.work)
	f.mu.Unlock()
	if !strings.Contains(env, "RIGROLL_EXTRAS=git,design") {
		t.Fatalf("the Lead's env: %s", env)
	}
	if !strings.Contains(pl, "Mocks for the owner") || strings.Contains(pl, "design cannot run") {
		t.Fatalf("the Lead's prompt does not explain design:\n%s", pl)
	}
	if strings.Contains(pb, "Mocks for the owner") {
		t.Fatal("the builder's prompt speaks of design")
	}
	if _, err := f.Design("builder", "status", "", "", nil); err == nil || !strings.Contains(err.Error(), "does not have the tool design") {
		t.Fatalf("the builder ran design: %v", err)
	}
}

// Switched off on the Tools and skills page, impeccable stays off after a
// restart: the skill and the tool alike.
func TestTheDesignSwitchSurvivesARestart(t *testing.T) {
	skill := fakeImpeccable(t)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	off := []string{"skill:impeccable"}
	if err := f.PatchMember("lead", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	g := openTeam(t, dir)
	g.Say("lead", "hello", "")
	if a := piArgs(t, dir, "lead"); strings.Contains(a, skill) {
		t.Fatalf("the skill came back after a restart: %s", a)
	}
	off = []string{"design"}
	if err := g.PatchMember("lead", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	g.Close()
	os.Remove(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-lead.args.json"))
	h := openTeam(t, dir)
	t.Cleanup(h.Close)
	h.Say("lead", "hello", "")
	a := piArgs(t, dir, "lead")
	if strings.Contains(a, skill) || !strings.Contains(a, `"--exclude-tools","design"`) {
		t.Fatalf("with design off after a restart: %s", a)
	}
	if _, err := h.Design("lead", "status", "", "", nil); err == nil {
		t.Fatal("design answered while switched off")
	}
}

// With impeccable not installed, the Lead still starts, and its prompt and
// the tool say so in plain words.
func TestAMissingImpeccableIsSaidPlainly(t *testing.T) {
	pi := t.TempDir()
	old := testPiDir
	testPiDir = pi
	t.Cleanup(func() { testPiDir = old })
	os.WriteFile(filepath.Join(pi, "settings.json"), []byte(`{"packages":["npm:other-thing"]}`), 0o644)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	f.Say("lead", "hello", "")
	if a := piArgs(t, dir, "lead"); strings.Contains(a, "--skill") || !strings.Contains(a, "design") {
		t.Fatalf("the Lead's args: %s", a)
	}
	f.mu.Lock()
	p := f.composePrompt(f.member("lead"), f.work)
	f.mu.Unlock()
	if !strings.Contains(p, "design cannot run: impeccable is not installed") || !strings.Contains(p, "pi install npm:@herbertgao/pi-impeccable") {
		t.Fatalf("the prompt does not say impeccable is missing:\n%s", p)
	}
	if _, err := f.Design("lead", "status", "", "", nil); err == nil || !strings.Contains(err.Error(), "impeccable is not installed") {
		t.Fatalf("design: %v", err)
	}
}

// design writes only page files in the mocks folder, runs only the fixed
// verbs, shows the mock on 127.0.0.1 in a new tab, gives the owner's pick
// and stops everything again.
func TestDesignMakesAMockAndGetsThePick(t *testing.T) {
	fakeImpeccable(t)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	mocks := filepath.Join(dir, ".rig-roll", "mocks")
	for _, bad := range []string{"../x.html", "/tmp/x.html", "x.sh", ".impeccable/live/config.json", ""} {
		if _, err := f.Design("lead", "write", bad, "x", nil); err == nil {
			t.Errorf("design wrote %q", bad)
		}
	}
	page := "<!doctype html>\n<html>\n<body>\n<section class=\"hero\">\n<h1>Hello</h1>\n</section>\n</body>\n</html>\n"
	if _, err := f.Design("lead", "write", "index.html", page, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(mocks, "index.html")); string(b) != page {
		t.Fatalf("the page: %q", b)
	}
	if _, err := os.Stat(filepath.Join(mocks, ".git")); err != nil {
		t.Fatal("the mocks folder has no repository of its own, so impeccable would write into the project")
	}
	out, err := f.Design("lead", "start", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	f.design.mu.Lock()
	site := f.design.url
	f.design.mu.Unlock()
	if !strings.HasPrefix(site, "http://127.0.0.1:") || !strings.Contains(out, site+"/index.html") || strings.Contains(out, "file://") {
		t.Fatalf("start said: %s", out)
	}
	if !strings.Contains(out, "run impeccable live-poll") {
		t.Fatalf("the launcher's path was not shortened: %s", out)
	}
	openedMu.Lock()
	last := ""
	if len(opened) > 0 {
		last = opened[len(opened)-1]
	}
	openedMu.Unlock()
	if last != site+"/index.html" {
		t.Fatalf("opened %q", last)
	}
	get := func(p string) (int, string) {
		res, err := http.Get(site + p)
		if err != nil {
			return 0, err.Error()
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, body := get("/index.html"); code != 200 || body != page {
		t.Fatalf("the mock site: %d %s", code, body)
	}
	if code, _ := get("/.impeccable/live/server.json"); code != 404 {
		t.Fatalf("the mock site showed a hidden file: %d", code)
	}
	for _, bad := range [][]string{{"install"}, {"update"}, {"live-poll", "--stream"}, {"detect", "https://example.com"}, {"detect", "/etc/passwd"}, {"live-poll", "--file", "../x"}, {"live-server"},
		{"live-wrap", "--file=../x"}, {"live-wrap", "--file=/etc/x"}, {"live", "--target=~/x"}, {"live-insert", "--file=a/../../x"},
		{"live-wrap", "--file=https://example.com/x"}} {
		if _, err := f.Design("lead", "run", "", "", bad); err == nil {
			t.Errorf("design ran %v", bad)
		}
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(mocks, "out")); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"out/x.html", "out/deep/x.html"} {
		if _, err := f.Design("lead", "write", bad, "x", nil); err == nil {
			t.Errorf("design wrote %q through a link out of the mocks folder", bad)
		}
	}
	if es, _ := os.ReadDir(outside); len(es) > 0 {
		t.Fatalf("a write went out of the mocks folder: %v", es)
	}
	os.Symlink(filepath.Join(outside, "page.html"), filepath.Join(mocks, "linked.html"))
	if _, err := f.Design("lead", "write", "linked.html", "x", nil); err == nil {
		t.Error("design wrote through a linked file")
	}
	for _, bad := range [][]string{{"live-poll", "--data-file", "out/x.json"}, {"live-wrap", "--file", "out/x.html"}, {"live-wrap", "--file=out"}, {"live-wrap", "--file=linked.html"}} {
		if _, err := f.Design("lead", "run", "", "", bad); err == nil {
			t.Errorf("design ran %v through a link out of the mocks folder", bad)
		}
	}
	if _, err := f.Design("lead", "run", "", "", []string{"live-wrap", "--file=css/site.css", "--text", "Hello / there"}); err != nil {
		t.Errorf("a plain path inside the folder was refused: %v", err)
	}
	got, err := f.Design("lead", "run", "", "", []string{"live-poll", "--timeout=99999999"})
	if err != nil || !strings.Contains(got, `"variantId":"2"`) {
		t.Fatalf("live-poll: %q %v", got, err)
	}
	f.Design("lead", "run", "", "", []string{"live-poll", "--reply", "5c809c42", "done", "--file", "index.html"})
	calls, _ := os.ReadFile(filepath.Join(mocks, "calls.log"))
	if !strings.Contains(string(calls), "live-poll --timeout=240000\n") || !strings.Contains(string(calls), "live-poll --reply 5c809c42 done --file index.html --timeout=240000") {
		t.Fatalf("the launcher was called with: %s", calls)
	}
	pid := helperPID(t, mocks)
	if s, _ := f.Design("lead", "stop", "", "", nil); !strings.Contains(s, "stopped") {
		t.Fatalf("stop: %s", s)
	}
	if code, _ := get("/index.html"); code != 0 {
		t.Fatal("the mock site still answers after stop")
	}
	waitGone(t, pid)
}

// The mock and impeccable's helper stop when the Lead's Pi ends, and when
// the team closes.
func TestTheMockStopsWithThePiAndTheTeam(t *testing.T) {
	fakeImpeccable(t)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	mocks := filepath.Join(dir, ".rig-roll", "mocks")
	f.Design("lead", "write", "index.html", "<html><body></body></html>", nil)
	if _, err := f.Design("lead", "start", "", "", nil); err != nil {
		t.Fatal(err)
	}
	pid := helperPID(t, mocks)
	f.stopTestHub(f.member("builder")) // another member's Pi ends: the mock stays
	if !f.design.live {
		t.Fatal("the mock stopped when the builder's Pi ended")
	}
	f.stopTestHub(f.member("lead"))
	waitGone(t, pid)
	if f.design.site != nil {
		t.Fatal("the mock site runs on after the Lead's Pi ended")
	}
	if _, err := f.Design("lead", "start", "", "", nil); err != nil {
		t.Fatal(err)
	}
	pid = helperPID(t, mocks)
	f.Close()
	waitGone(t, pid)
}

func helperPID(t *testing.T, mocks string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(mocks, ".impeccable", "live", "server.json"))
	if err != nil {
		t.Fatal("no helper runs")
	}
	s := strings.TrimPrefix(string(b), `{"pid":`)
	n, _ := strconv.Atoi(s[:strings.Index(s, ",")])
	return n
}

func waitGone(t *testing.T, pid int) {
	t.Helper()
	waitFor(t, "the helper stopped", func() bool {
		return exec.Command("kill", "-0", strconv.Itoa(pid)).Run() != nil
	})
}

package factory

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// No test reads the owner's own Pi folder or opens his browser.
var (
	testPiDir atomic.Pointer[string] // a member's end may still read it after Close
	openedMu  sync.Mutex
	opened    []string
)

// useOwnerPi makes dir the owner's Pi folder for the rest of the test.
func useOwnerPi(t *testing.T, dir string) {
	old := testPiDir.Swap(&dir)
	t.Cleanup(func() { testPiDir.Store(old) })
}

func init() {
	none := "/nonexistent/rig-roll-test/pi-agent"
	testPiDir.Store(&none)
	ownerPiDir = func() string { return *testPiDir.Load() }
	OpenInBrowser = func(u string) error {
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
	pi := t.TempDir()
	useOwnerPi(t, pi)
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

// hello says hello to each member in its own chat, so its Pi starts on its
// chat session. To the Lead it opens no task: a task would start the
// blueprint, and its stages would take the other members onto the task's
// sessions, where piArgs does not look.
func hello(t *testing.T, f *Factory, members ...string) {
	t.Helper()
	for _, m := range members {
		if _, err := f.SayWith(m, "hello", "", nil, false); err != nil {
			t.Fatalf("hello to %s: %v", m, err)
		}
	}
	// Until the turns are over: a turn that is starting takes the restart
	// a switch made meanwhile asks for, and the member's next hello then
	// starts no Pi.
	for _, m := range members {
		turnsOver(t, f, m)
	}
}

// turnsOver waits until no turn of the member is under way or, for the Lead,
// waits in its queue.
func turnsOver(t *testing.T, f *Factory, m string) {
	t.Helper()
	waitFor(t, m+"'s turns over", func() bool {
		f.mu.Lock()
		queued := m == f.def.Foreman && len(f.st.LeadQueue) > 0
		f.mu.Unlock()
		return !queued && memberOf(f, m).Status == "idle"
	})
}

// piArgs waits for a member's Pi to start and gives its arguments.
func piArgs(t *testing.T, dir, m string) string {
	t.Helper()
	p := filepath.Join(dir, ".rig-roll", "sessions", "fake_test-"+m+".args.json")
	var b []byte
	waitFor(t, m+" started", func() bool {
		var err error
		b, err = os.ReadFile(p)
		return err == nil && len(b) > 0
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
	hello(t, f, "lead", "builder", "analyst")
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
	hello(t, g, "lead")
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
	hello(t, h, "lead")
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
	useOwnerPi(t, pi)
	os.WriteFile(filepath.Join(pi, "settings.json"), []byte(`{"packages":["npm:other-thing"]}`), 0o644)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	hello(t, f, "lead")
	if a := piArgs(t, dir, "lead"); strings.Contains(a, "impeccable") || !strings.Contains(a, "design") {
		t.Fatalf("the Lead's args: %s", a)
	}
	f.mu.Lock()
	p := f.composePrompt(f.member("lead"), f.work)
	f.mu.Unlock()
	if !strings.Contains(p, "design cannot run: impeccable is not installed") || !strings.Contains(p, "extra_install (extra design)") {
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
	if code, body := get("/index.html"); code != 200 || !strings.HasPrefix(body, page[:strings.Index(page, "</body>")]) || !strings.Contains(body, "rigroll-bar") {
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

// mockPost sends the bar's request to the mock site with the headers
// given; empty values are left out.
func mockPost(t *testing.T, site, path, method, host, origin, token, ctype, body string) int {
	t.Helper()
	req, err := http.NewRequest(method, site+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if token != "" {
		req.Header.Set("X-RigRoll-Token", token)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// ownerTurns are the owner's messages waiting in the Lead's queue or
// running there.
func ownerTurns(f *Factory) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, t := range f.st.LeadQueue {
		if t.Owner && t.Kind == "owner" {
			out = append(out, t.Prompt)
		}
	}
	return out
}

// Every page the mock site serves carries the "Tell the Lead" bar, the
// file on disk stays as the Lead wrote it, and what the owner sends there
// waits in the Lead's queue as his own message naming the page, while the
// Lead is in a turn; a pick names its choice.
func TestTheMockBarReachesTheLead(t *testing.T) {
	fakeImpeccable(t)
	dir := designTeam(t)
	busy := pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: "keep busy now", Reply: "Done being busy.", Until: busy.File})
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	mocks := filepath.Join(dir, ".rig-roll", "mocks")
	page := "<!doctype html>\n<html><body>\n<div data-pick=\"A\">One</div>\n<div data-pick=\"B\">Two</div>\n<div data-pick=\"A\">One again</div>\n</body></html>\n"
	if _, err := f.Design("lead", "write", "board/x.html", page, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Design("lead", "start", "board/x.html", "", nil); err != nil {
		t.Fatal(err)
	}
	f.design.mu.Lock()
	site, token := f.design.url, f.design.token
	f.design.mu.Unlock()
	if token == "" {
		t.Fatal("the mock site has no token")
	}
	res, err := http.Get(site + "/board/x.html")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	served := string(b)
	for _, want := range []string{"Tell the Lead", "Send", "Sent to the Lead", "Pick ", "[data-pick]", `"board/x.html"`, token, "/__rigroll/say"} {
		if !strings.Contains(served, want) {
			t.Fatalf("the served page lacks %q:\n%s", want, served)
		}
	}
	if i, j := strings.Index(served, "rigroll-bar"), strings.LastIndex(served, "</body>"); i < 0 || i > j {
		t.Fatal("the bar is not before </body>")
	}
	if res.Header.Get("Content-Length") != strconv.Itoa(len(served)) {
		t.Fatalf("Content-Length %q for %d bytes", res.Header.Get("Content-Length"), len(served))
	}
	if disk, _ := os.ReadFile(filepath.Join(mocks, "board", "x.html")); string(disk) != page {
		t.Fatalf("the file on disk changed: %q", disk)
	}
	// The script makes one button per distinct mark: two here.
	if !strings.Contains(served, "new Set") && !strings.Contains(served, "seen[") {
		t.Fatal("the bar does not drop repeated marks")
	}
	if res, err := http.Get(site + "/board/"); err == nil {
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if strings.Contains(string(b), "rigroll-bar") {
			t.Fatal("a folder listing got the bar")
		}
	}

	// The Lead is in a turn when the owner answers on the page.
	f.Say("lead", "keep busy now", "")
	waitFor(t, "the Lead busy", func() bool {
		for _, q := range leadQueue(f) {
			if q.Running {
				return true
			}
		}
		return false
	})
	origin := site
	host := strings.TrimPrefix(site, "http://")
	if c := mockPost(t, site, "/__rigroll/say", "POST", host, origin, token, "application/json", `{"page":"board/x.html","pick":"A"}`); c != 200 {
		t.Fatalf("the pick: %d", c)
	}
	local := "http://localhost:" + strings.TrimPrefix(site, "http://127.0.0.1:")
	if c := mockPost(t, site, "/__rigroll/say", "POST", strings.TrimPrefix(local, "http://"), local, token, "application/json; charset=utf-8", `{"page":"board/x.html","text":"  hi there  "}`); c != 200 {
		t.Fatalf("the reply: %d", c)
	}
	got := ownerTurns(f)
	if len(got) != 2 || got[0] != "Picked A on board/x.html" || got[1] != "On the mock board/x.html: hi there" {
		t.Fatalf("the Lead's queue got %q", got)
	}
	busy.Open()
	waitFor(t, "the Lead read both", func() bool {
		p, _ := leadPrompts(t, log)
		return indexOf(p, "Picked A on board/x.html") >= 0 && indexOf(p, "On the mock board/x.html: hi there") >= 0
	})
	found := false
	for _, e := range f.Since(0) {
		if e.Kind == "you" && e.Text == "Picked A on board/x.html" {
			found = true
		}
	}
	if !found {
		t.Fatal("the pick is not on the Lead's timeline as the owner's words")
	}
}

// Only the mock's own page reaches the Lead: another host, another origin,
// another port, no origin or a wrong token are refused, and so is anything
// else sent to the bar's address.
func TestTheMockBarRefusesOthers(t *testing.T) {
	fakeImpeccable(t)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	f.Design("lead", "write", "x.html", "<html><body>x</body></html>", nil)
	if _, err := f.Design("lead", "open", "x.html", "", nil); err != nil {
		t.Fatal(err)
	}
	f.design.mu.Lock()
	site, token := f.design.url, f.design.token
	f.design.mu.Unlock()
	host := strings.TrimPrefix(site, "http://")
	port := host[strings.Index(host, ":")+1:]
	other := "1"
	if port == "1" {
		other = "2"
	}
	good := `{"page":"x.html","text":"hi"}`
	json := "application/json"
	for _, c := range []struct {
		what                                 string
		path, method, host, origin, tok, typ string
		body                                 string
		want                                 int
	}{
		{"another host", "/__rigroll/say", "POST", "evil.example", site, token, json, good, 403},
		{"another host on the port", "/__rigroll/say", "POST", "evil.example:" + port, site, token, json, good, 403},
		{"another site", "/__rigroll/say", "POST", host, "http://evil.example", token, json, good, 403},
		{"the hub's port", "/__rigroll/say", "POST", host, "http://127.0.0.1:4680", token, json, good, 403},
		{"another port", "/__rigroll/say", "POST", host, "http://127.0.0.1:" + port + other, token, json, good, 403},
		{"https", "/__rigroll/say", "POST", host, "https://127.0.0.1:" + port, token, json, good, 403},
		{"no origin", "/__rigroll/say", "POST", host, "", token, json, good, 403},
		{"a null origin", "/__rigroll/say", "POST", host, "null", token, json, good, 403},
		{"no token", "/__rigroll/say", "POST", host, site, "", json, good, 403},
		{"a wrong token", "/__rigroll/say", "POST", host, site, token + "x", json, good, 403},
		{"GET", "/__rigroll/say", "GET", host, site, token, "", "", 405},
		{"PUT", "/__rigroll/say", "PUT", host, site, token, json, good, 405},
		{"another path", "/__rigroll/other", "POST", host, site, token, json, good, 404},
		{"reading the bar's folder", "/__rigroll/", "GET", host, site, token, "", "", 404},
		{"a form", "/__rigroll/say", "POST", host, site, token, "application/x-www-form-urlencoded", "text=hi", 415},
		{"plain text", "/__rigroll/say", "POST", host, site, token, "text/plain", good, 415},
		{"an empty body", "/__rigroll/say", "POST", host, site, token, json, "", 400},
		{"empty words", "/__rigroll/say", "POST", host, site, token, json, `{"page":"x.html","text":"   "}`, 400},
		{"too long", "/__rigroll/say", "POST", host, site, token, json, `{"page":"x.html","text":"` + strings.Repeat("a", 9000) + `"}`, 413},
		{"a page outside", "/__rigroll/say", "POST", host, site, token, json, `{"page":"../x.html","text":"hi"}`, 400},
		{"a hidden page", "/__rigroll/say", "POST", host, site, token, json, `{"page":".impeccable/x.html","text":"hi"}`, 400},
		{"a page not there", "/__rigroll/say", "POST", host, site, token, json, `{"page":"nope.html","text":"hi"}`, 400},
		{"a style file", "/__rigroll/say", "POST", host, site, token, json, `{"page":"x.css","text":"hi"}`, 400},
		{"a long pick", "/__rigroll/say", "POST", host, site, token, json, `{"page":"x.html","pick":"` + strings.Repeat("A", 200) + `"}`, 400},
	} {
		if got := mockPost(t, site, c.path, c.method, c.host, c.origin, c.tok, c.typ, c.body); got != c.want {
			t.Errorf("%s: %d, want %d", c.what, got, c.want)
		}
	}
	if got := ownerTurns(f); len(got) != 0 {
		t.Fatalf("a refused request reached the Lead: %q", got)
	}
	for _, e := range f.Since(0) {
		if e.Kind == "you" {
			t.Fatalf("a refused request is on the timeline: %q", e.Text)
		}
	}
	if c := mockPost(t, site, "/__rigroll/say", "POST", host, site, token, json, good); c != 200 {
		t.Fatalf("the right request: %d", c)
	}
}

// design start on a page in a sub-folder sets up impeccable's
// pick-on-page mode for every page in the folder, and keeps the pages an
// earlier config listed.
func TestDesignStartOnAPageInASubFolder(t *testing.T) {
	fakeImpeccable(t)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	mocks := filepath.Join(dir, ".rig-roll", "mocks")
	cfg := filepath.Join(mocks, ".impeccable", "live", "config.json")
	f.Design("lead", "write", "board/index.html", "<html><body>b</body></html>", nil)
	if _, err := f.Design("lead", "start", "board/index.html", "", nil); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(cfg)
	if err != nil || !strings.Contains(string(b), `"**/*.html"`) || !strings.Contains(string(b), `"insertBefore":"</body>"`) || !strings.Contains(string(b), `"cspChecked":true`) {
		t.Fatalf("the live config: %s %v", b, err)
	}
	calls, _ := os.ReadFile(filepath.Join(mocks, "calls.log"))
	if !strings.Contains(string(calls), "live --allow-missing-context --dev-url --auto-config --target board/index.html") {
		t.Fatalf("calls: %s", calls)
	}
	f.Design("lead", "stop", "", "", nil)
	// impeccable's own auto-config names index.html only.
	os.WriteFile(cfg, []byte(`{"files":["index.html"],"insertBefore":"</body>","commentSyntax":"html","cspChecked":true,"exclude":["old/*.html"]}`), 0o644)
	if _, err := f.Design("lead", "start", "board/index.html", "", nil); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(cfg)
	if !strings.Contains(string(b), `"**/*.html"`) || !strings.Contains(string(b), `"index.html"`) || !strings.Contains(string(b), `"old/*.html"`) {
		t.Fatalf("the live config after an index.html one: %s", b)
	}
	f.Design("lead", "stop", "", "", nil)
	// A config rig-roll cannot read is left alone, and start says so.
	os.WriteFile(cfg, []byte(`{not json`), 0o644)
	out, err := f.Design("lead", "start", "board/index.html", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "impeccable's pick-on-page is on for index.html only; use the bar's buttons on this page.") {
		t.Fatalf("start said: %s", out)
	}
	if b, _ := os.ReadFile(cfg); string(b) != `{not json` {
		t.Fatalf("an unreadable config was changed: %s", b)
	}
}

// The Lead's prompt says once how to mark choices and that replies come as
// the owner's messages; the design tool and the Lead's file do not say it again.
func TestTheLeadIsToldAboutTheMockBar(t *testing.T) {
	fakeImpeccable(t)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	f.mu.Lock()
	prompt := f.composePrompt(f.member("lead"), f.work)
	f.mu.Unlock()
	read := func(p string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", p))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, c := range []struct {
		name, text string
		want       int
	}{
		{"the Lead's prompt", prompt, 1},
		{"the design tool", read("internal/factory/rigroll-tools.ts"), 0},
		{"factory/workers/lead", read("factory/workers/lead/worker.md"), 0},
	} {
		text := strings.ReplaceAll(c.text, `\"`, `"`)
		if n := strings.Count(text, mockBarWords); n != c.want {
			t.Errorf("%s says it %d times, not %d", c.name, n, c.want)
		}
	}
}

// A stop of the mock site does not wait for a connection that has asked
// nothing. A browser opens such connections ahead of need, and Shutdown
// alone waited out its 2 seconds for one.
func TestAMockStopDoesNotWaitForAConnectionThatAskedNothing(t *testing.T) {
	fakeImpeccable(t)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	f.Design("lead", "write", "x.html", "<html><body>x</body></html>", nil)
	if _, err := f.Design("lead", "open", "x.html", "", nil); err != nil {
		t.Fatal(err)
	}
	f.design.mu.Lock()
	site, quiet := f.design.url, f.design.unasked
	f.design.mu.Unlock()
	c, err := net.Dial("tcp", strings.TrimPrefix(site, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	waitFor(t, "the site to have the connection", func() bool {
		quiet.mu.Lock()
		defer quiet.mu.Unlock()
		return len(quiet.m) == 1
	})
	start := time.Now()
	f.stopDesign("")
	if took := time.Since(start); took > time.Second {
		t.Fatalf("the stop took %v", took.Round(time.Millisecond))
	}
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("the connection is still open: %v", err)
	}
}

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

func TestMain(m *testing.M) { pitest.Main(m) }

// TestTemplatesLoad checks that every template built into the binary is a
// valid factory definition with a Lead and a blueprint.
func TestTemplatesLoad(t *testing.T) {
	t.Setenv("RIGROLL_HOME", t.TempDir())
	h, err := newHub("")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, tp := range h.Templates() {
		got[tp.ID] = len(tp.Roles)
		first := "lead"
		if tp.ID == "solo" {
			first = "solo" // one member, who is its own foreman
		}
		if tp.Roles[0] != first || tp.Blurb == "" {
			t.Errorf("%s: roles %v, blurb %q", tp.ID, tp.Roles, tp.Blurb)
		}
	}
	if got["starter"] != 4 || got["debug"] != 3 || got["solo"] != 1 || got["swarm"] != 3 || got["rig-roll"] != 4 {
		t.Fatalf("templates: %v", got)
	}
}

// Port 0 gives the server a free port, and the address it reports is the
// real one (the test hub starts this way).
func TestPortZeroTakesAFreePort(t *testing.T) {
	ln, addr, err := listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if !strings.HasPrefix(addr, "127.0.0.1:") || strings.HasSuffix(addr, ":0") {
		t.Fatalf("address %q", addr)
	}
}

// The server's file is kept in RIGROLL_HOME, so a test hub never meets the
// owner's running hub.
func TestServerInfoFollowsRigrollHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("RIGROLL_HOME", home)
	if infoPath() != filepath.Join(home, "server.json") {
		t.Fatalf("server.json at %s", infoPath())
	}
	if _, ok := running(); ok {
		t.Fatal("a server was found in an empty home")
	}
}

// TestBuildsForEverySystem type-checks rig-roll, its tests included, for
// Linux and macOS, so code that only builds on one system is caught on
// either. Windows runs rig-roll's Linux image in Docker, so it needs none. go vet checks every file go build compiles for that system, and no
// code depends on the processor, so one vet per system is enough (the
// release script builds every processor). Skipped with -short, and in a
// team member's own run: the check before a merge does it, and each run
// compiles every package once more for the other system.
func TestBuildsForEverySystem(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: no cross-build")
	}
	if os.Getenv("RIGROLL_MEMBER") != "" && os.Getenv("RIGROLL_TEST_FIRST") == "" {
		t.Skip("a member's run: the check before a merge does the cross-build")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not on PATH")
	}
	for _, sys := range [][2]string{{"linux", "amd64"}, {"darwin", "arm64"}} {
		goos, arch := sys[0], sys[1]
		t.Run(goos+"-"+arch, func(t *testing.T) {
			cmd := exec.Command(goBin, "vet", "./...")
			cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+arch, "CGO_ENABLED=0")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go vet for %s/%s: %v\n%s", goos, arch, err, out)
			}
		})
	}
}

// Inside Docker the server listens on every address, but members and the
// command line still call it on 127.0.0.1.
func TestListeningOnEveryAddressCallsBackInside(t *testing.T) {
	for _, bind := range []string{"0.0.0.0:0", ":0"} {
		ln, addr, err := listenAt(bind, 4600)
		if err != nil {
			t.Fatal(err)
		}
		ln.Close()
		if !strings.HasPrefix(addr, "127.0.0.1:") || strings.HasSuffix(addr, ":0") || strings.HasSuffix(addr, ":4600") {
			t.Errorf("%s: address %q", bind, addr)
		}
	}
	ln, addr, err := listenAt("127.0.0.1:0", 4600)
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	if !strings.HasPrefix(addr, "127.0.0.1:") || strings.HasSuffix(addr, ":0") {
		t.Errorf("address %q", addr)
	}
}

func TestServeFlagsForDocker(t *testing.T) {
	sf, err := parseServe("serve", []string{"--listen", "0.0.0.0:4600", "--allow-host", "127.0.0.1:4600"})
	if err != nil || sf.listen != "0.0.0.0:4600" || sf.allow != "127.0.0.1:4600" {
		t.Fatalf("%+v %v", sf, err)
	}
	for _, bad := range [][]string{
		{"--port", "4600", "--listen", "0.0.0.0:4600"},
		{"--listen", "0.0.0.0"},
		{"--allow-host", "127.0.0.1"},
		{"--allow-host", ":4600"},
		{"--allow-host", "127.0.0.1:x"},
	} {
		if _, err := parseServe("serve", bad); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
	// Without the flags nothing changes.
	sf, err = parseServe("serve", nil)
	if err != nil || sf.listen != "" || sf.allow != "" || sf.port != 4600 {
		t.Fatalf("%+v %v", sf, err)
	}
	si := serverInfo{Addr: "127.0.0.1:4600"}
	if si.page() != "http://127.0.0.1:4600" {
		t.Error(si.page())
	}
	si = serverInfo{Addr: "127.0.0.1:4600", Allow: "127.0.0.1:8080"}
	if si.page() != "http://127.0.0.1:8080" {
		t.Error(si.page())
	}
}

// removeEnv makes a home with one factory on a plain folder, no server.
func removeEnv(t *testing.T) (project string) {
	t.Helper()
	t.Setenv("RIGROLL_HOME", t.TempDir())
	project = t.TempDir()
	h, err := newHub("")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if _, err := h.Create(hub.CreateRequest{Name: "Team", Project: project}); err != nil {
		t.Fatal(err)
	}
	return project
}

func left(t *testing.T, project string) (registered, files bool) {
	t.Helper()
	h, err := newHub("")
	if err != nil {
		t.Fatal(err)
	}
	_, err = os.Stat(filepath.Join(project, ".rig-roll"))
	return len(h.Entries()) > 0, err == nil
}

func TestRemoveOnTheCommandLine(t *testing.T) {
	for _, c := range []struct {
		args  []string
		files bool // stay
	}{{[]string{"team"}, true}, {[]string{"team", "--delete-files"}, false}, {[]string{"--delete-files", "team"}, false}} {
		project := removeEnv(t)
		if err := remove(c.args); err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if reg, files := left(t, project); reg || files != c.files {
			t.Errorf("%v: registered %v, files there %v", c.args, reg, files)
		}
	}
	project := removeEnv(t)
	for _, args := range [][]string{nil, {"--delete-files"}, {"team", "other"}, {"team", "--delete-file"}, {"nobody", "--delete-files"}} {
		if err := remove(args); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	// A server that runs but does not answer may have members in there.
	store.WriteJSON(infoPath(), serverInfo{PID: os.Getpid(), Addr: "127.0.0.1:1"})
	if err := remove([]string{"team", "--delete-files"}); err == nil || !strings.Contains(err.Error(), "does not answer") {
		t.Errorf("under a silent server: %v", err)
	}
	if reg, files := left(t, project); !reg || !files {
		t.Error("a refused command changed something")
	}
}

// A folder with hooks stops import and new --from; only --without-hooks
// goes on. Shared parts stop both.
func TestImportOnTheCommandLineStopsForHooks(t *testing.T) {
	folder := func(extra string) string {
		dir := t.TempDir()
		os.MkdirAll(filepath.Join(dir, "workers", "lead"), 0o755)
		os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte("schemaVersion: \"0.2.0\"\nname: Guarded\nrepositories: []\nworkerDefaults: {}\n"+extra+
			"blueprint:\n  worker: lead\n  start:\n    to: work\n  stages:\n    work:\n      worker: lead\n      prompt: Do it.\n      to: end\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "workers", "lead", "worker.md"), []byte("---\nworkerRole: foreman\n---\nLead.\n"), 0o644)
		return dir
	}
	hooks := "hooks:\n  - {format: cursor, path: /etc/guard, strict: true}\n"
	for _, c := range []struct {
		name, extra, flag, want string
	}{
		{"hooks", hooks, "", `The strict hook "/etc/guard"`},
		{"hooks, confirmed", hooks, "--without-hooks", ""},
		{"shared, confirmed", hooks + "extends: acme/base\n", "--without-hooks", `extends the shared part "acme/base"`},
		{"neither", "", "", ""},
	} {
		for _, isImport := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, import %v", c.name, isImport), func(t *testing.T) {
				t.Setenv("RIGROLL_HOME", t.TempDir())
				project := t.TempDir()
				args := []string{folder(c.extra), "--project", project}
				if !isImport {
					args = append([]string{"--from"}, args...)
				}
				if c.flag != "" {
					args = append(args, c.flag)
				}
				err := newCmd(args, isImport)
				if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
					t.Fatalf("got %v, want %q", err, c.want)
				}
				if offered := err != nil && strings.Contains(err.Error(), "--without-hooks"); offered != (c.name == "hooks") {
					t.Errorf("--without-hooks named: %v in %v", offered, err)
				}
				if reg, files := left(t, project); reg != (err == nil) || files != (err == nil) {
					t.Errorf("registered %v, files there %v after %v", reg, files, err)
				}
			})
		}
	}
}

func TestRemoveThroughTheRunningServer(t *testing.T) {
	t.Setenv("RIGROLL_HOME", t.TempDir())
	var asked []string
	old := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			asked = append(asked, r.URL.RequestURI())
			if !old && r.URL.Query().Get("files") == "delete" {
				fmt.Fprint(w, `{"deleted":true}`)
				return
			}
		}
		fmt.Fprint(w, `{}`)
	}))
	defer ts.Close()
	store.WriteJSON(infoPath(), serverInfo{PID: os.Getpid(), Addr: strings.TrimPrefix(ts.URL, "http://")})
	if err := remove([]string{"team"}); err != nil {
		t.Fatal(err)
	}
	if err := remove([]string{"team", "--delete-files"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(asked, " "); got != "/api/f/team /api/f/team?files=delete" {
		t.Errorf("asked %s", got)
	}
	old = true
	if err := remove([]string{"team", "--delete-files"}); err == nil || !strings.Contains(err.Error(), "older build") {
		t.Errorf("an older server: %v", err)
	}
}

// log reads the team named, else the one whose project holds the folder,
// the innermost first, else the only one.
func TestLogPicksItsTeam(t *testing.T) {
	root := t.TempDir()
	at := func(p string) string {
		dir := filepath.Join(root, p)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	outer := hub.Entry{ID: "outer", Project: at("work")}
	inner := hub.Entry{ID: "inner", Project: at("work/tool")}
	both := []hub.Entry{outer, inner}
	link := filepath.Join(root, "link")
	if err := os.Symlink(inner.Project, link); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		es            []hub.Entry
		id, dir, want string
		err           string
	}{
		{both, "", at("work/tool/src"), "inner", ""},
		{both, "", link, "inner", ""},
		{both, "", at("work"), "outer", ""},
		{both, "", at("work/toolbox"), "outer", ""},
		{both, "outer", at("work/tool"), "outer", ""},
		{both, "nobody", at("work"), "", "There is no factory \"nobody\""},
		{both, "", at("workshop"), "", "This folder has no team"},
		{both[:1], "", at("workshop"), "outer", ""},
		{nil, "", root, "", "No factories yet"},
	} {
		got, err := logTeam(c.es, c.id, c.dir)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q in %s: %v, want %q", c.id, c.dir, err, c.err)
			}
		} else if err != nil || got.ID != c.want {
			t.Errorf("%q in %s: %q %v, want %s", c.id, c.dir, got.ID, err, c.want)
		}
	}
}

func TestLogOnTheCommandLine(t *testing.T) {
	project := removeEnv(t)
	log := `{"id":"E-1","kind":"decision","at":"2026-12-01T10:00:00Z","title":"Ids are D-n"}
{"id":"E-2","kind":"decision","at":"2026-12-02T10:00:00Z","title":"Ids are E-n","replaces":"E-1"}
`
	if err := os.WriteFile(filepath.Join(project, ".rig-roll", "decisions.jsonl"), []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := os.Create(filepath.Join(t.TempDir(), "out"))
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		was := os.Stdout
		os.Stdout = out
		err = logCmd(args)
		os.Stdout = was
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(out.Name())
		return string(b)
	}
	if got := run("IDS", "are"); !strings.HasPrefix(got, "Team (team)\n") || !strings.Contains(got, "Ids are E-n") || strings.Contains(got, "Ids are D-n") {
		t.Errorf("by words: %s", got)
	}
	if got := run("--team", "team", "e-1"); !strings.Contains(got, "Ids are D-n") || !strings.Contains(got, "REPLACED by E-2") {
		t.Errorf("by id: %s", got)
	}
	if err := logCmd([]string{"--words", "x"}); err == nil || !strings.Contains(err.Error(), "Use: rig-roll log") {
		t.Errorf("a wrong flag: %v", err)
	}
}

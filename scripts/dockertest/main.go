// dockertest tries rig-roll's Docker image on this computer, from a fresh
// clone of the committed HEAD:
//
//   - the way a user runs it (no source): the page answers on 127.0.0.1
//     only, a team on a project in /projects runs one task through build and
//     check (members on a fake Pi, so no sign-in is needed), the page offers
//     no Rebuild and hub_rebuild says why, and after docker compose down and
//     up the team, its task and the sign-in files are still there;
//   - the image's own Pi: a team runs one task from the owner's message to
//     the merge in /projects, the models played by a stand-in server inside
//     the container (./standin), which has the Builder write and commit a
//     file and call note_add. No sign-in and no provider;
//   - the development way: a string changed in the checkout is served after
//     Rebuild by the same container, and again after down and up;
//   - tools, both ways: a package named in .env, what RIGROLL_SETUP installs,
//     and what a member installs with cargo, npm -g and pip still run after
//     down and up --build, with the new image's rig-roll and Pi.
//
// It needs Docker with compose, git and Go. It uses compose project names
// and image names of its own and port 4697, so it never builds over
// rig-roll:local. At the end, also after a failure or Ctrl-C, it removes the
// containers, volumes, images and clone of this run (not with -keep).
//
//	go run ./scripts/dockertest [-port 4697] [-only user|pi|dev|tools] [-keep] [-limit 10m]
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	port  = flag.Int("port", 4697, "the port on 127.0.0.1 the tries publish")
	only  = flag.String("only", "", "run only the user, pi, dev or tools part")
	keep  = flag.Bool("keep", false, "leave the containers, volumes, images and clone behind")
	limit = flag.Duration("limit", 10*time.Minute, "how long a Rebuild may take")
)

var (
	work  string // the folder of this run: the clone and the files beside it
	tries []*try // every try begun, for cleanUp

	// stopped is done when the run is stopped with Ctrl-C.
	stopped = context.Background()
	// busy is held for reading while the tries run a command; main takes it
	// for good before cleanUp, so none of theirs still runs or starts.
	busy sync.RWMutex
)

func main() {
	flag.Parse()
	var done context.CancelFunc
	stopped, done = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer done()
	ran := make(chan error, 1)
	go func() { ran <- run() }()
	var err error
	select {
	case err = <-ran:
	case <-stopped.Done():
	}
	if stopped.Err() != nil {
		err = errors.New("stopped")
		fmt.Println("stopped, cleaning up")
	} else if err != nil {
		fmt.Fprintln(os.Stderr, "FAILED:", err)
	}
	busy.Lock()
	if cerr := cleanUp(); cerr != nil {
		fmt.Fprintln(os.Stderr, "FAILED: cleaning up:", cerr)
		os.Exit(1)
	}
	if err != nil {
		os.Exit(1)
	}
	fmt.Println("All Docker tries passed.")
}

// newTry gives a try an image name of its own, so that rig-roll:local, the
// owner's, is never built over, and notes it for cleanUp.
func newTry(t *try) (*try, error) {
	busy.RLock()
	defer busy.RUnlock()
	own := filepath.Join(work, t.project+".image.yaml")
	if err := os.WriteFile(own, []byte("services:\n  rig-roll:\n    image: "+t.project+":test\n"), 0o644); err != nil {
		return nil, err
	}
	t.files = append(t.files, own)
	tries = append(tries, t)
	return t, nil
}

// finish frees the port for the next try.
func (t *try) finish() {
	if *keep {
		t.compose("stop")
		return
	}
	t.down(true)
}

// cleanUp removes what this run made: each try's containers, volumes and
// images, found by the compose project label, and the clone. Nothing is
// pruned, so images of other projects and of earlier runs stay. With -keep it
// removes nothing and says what stayed.
func cleanUp() error {
	if work == "" {
		return nil
	}
	if *keep {
		fmt.Printf("-keep: the clone and the test's files stay in %s\n", work)
		for _, t := range tries {
			fmt.Printf("-keep: the containers, volumes and images of %[1]s stay; to remove them:\n"+
				"  docker compose -p %[1]s down -v\n"+
				"  docker image rm $(docker images -a -q --filter label=com.docker.compose.project=%[1]s)\n", t.project)
		}
		return nil
	}
	// Not through shEnv: main holds busy, and Ctrl-C has ended stopped.
	docker := func(dir string, env []string, args ...string) (string, error) {
		return command(context.Background(), dir, env, "docker", args...)
	}
	var errs []error
	for _, t := range tries {
		env, args := t.composeArgs("down", "-v")
		_, err := docker(t.dir, env, args...)
		errs = append(errs, err)
		out, err := docker("", nil, "images", "-a", "-q", "--no-trunc", "--filter", "label=com.docker.compose.project="+t.project)
		errs = append(errs, err)
		ids := strings.Fields(out)
		slices.Sort(ids)
		for _, id := range slices.Compact(ids) {
			if strings.HasPrefix(id, "sha256:") { // not a warning docker printed
				_, err := docker("", nil, "image", "rm", id)
				errs = append(errs, err)
			}
		}
	}
	errs = append(errs, os.RemoveAll(work))
	return errors.Join(errs...)
}

type try struct {
	env     []string // more environment for docker compose
	dir     string   // the clone
	project string   // compose project name
	files   []string // compose files
	host    string   // 127.0.0.1:port
}

func run() error {
	if *only != "" && *only != "user" && *only != "pi" && *only != "dev" && *only != "tools" {
		return fmt.Errorf("-only is user, pi, dev or tools, not %q", *only)
	}
	// compose.yaml passes these on; no part of the test signs in, and the
	// tools part names its own packages and command.
	for _, k := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY", "RIGROLL_PACKAGES", "RIGROLL_SETUP"} {
		os.Unsetenv(k)
	}
	repo, err := sh("", "git", "rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("run it inside rig-roll's checkout: %w", err)
	}
	if _, err := sh("", "docker", "compose", "version"); err != nil {
		return errors.New("Docker with compose is needed, and it must be running")
	}
	if work, err = os.MkdirTemp("", "rigroll-dockertest-"); err != nil {
		return err
	}
	work, _ = filepath.EvalSymlinks(work)
	branch, _ := sh(repo, "git", "rev-parse", "--abbrev-ref", "HEAD")
	clone := filepath.Join(work, "rig-roll")
	if err := cloneAt(repo, branch, clone); err != nil {
		return err
	}
	head, _ := sh(clone, "git", "log", "-1", "--format=%h %s")
	say("a fresh clone of %s at %s", branch, head)
	stamp := strconv.FormatInt(time.Now().Unix(), 36)
	host := "127.0.0.1:" + strconv.Itoa(*port)
	// way runs one of the ways on a try of its own. A failed one's logs, and
	// what else it has to show, are printed before cleanUp.
	way := func(spec *try, what string, run func(*try) error, also ...func(*try)) error {
		t, err := newTry(spec)
		if err != nil {
			return err
		}
		if err := run(t); err != nil {
			t.logs()
			for _, show := range also {
				show(t)
			}
			return fmt.Errorf("%s: %w", what, err)
		}
		t.finish()
		return nil
	}
	if *only == "" || *only == "user" {
		// The projects are a folder of this computer, as with
		// RIGROLL_PROJECTS=C:\code on Windows.
		projects := filepath.Join(work, "projects")
		os.MkdirAll(projects, 0o755)
		if err := way(&try{dir: clone, project: "rigroll-test-user-" + stamp, files: []string{"compose.yaml"}, host: host, env: []string{"RIGROLL_PROJECTS=" + projects}},
			"the user's way", func(t *try) error { return t.user(work) }); err != nil {
			return err
		}
	}
	if *only == "" || *only == "pi" {
		if err := way(&try{dir: clone, project: "rigroll-test-pi-" + stamp, files: []string{"compose.yaml"}, host: host},
			"with the image's Pi", func(t *try) error { return t.realPi(work) }, (*try).piLogs); err != nil {
			return err
		}
	}
	if *only == "" || *only == "dev" {
		if err := way(&try{dir: clone, project: "rigroll-test-dev-" + stamp, files: []string{"compose.yaml", "compose.dev.yaml"}, host: host},
			"the development way", func(t *try) error { return t.dev(work) }); err != nil {
			return err
		}
	}
	for _, dev := range []bool{false, true} {
		if *only != "" && *only != "tools" {
			break
		}
		files := []string{"compose.yaml"}
		if dev {
			files = append(files, "compose.dev.yaml")
		}
		if err := way(&try{dir: clone, project: fmt.Sprintf("rigroll-test-tools%v-%s", dev, stamp), files: files, host: host},
			fmt.Sprintf("tools, development %v", dev), func(t *try) error { return t.kept(work, dev) }); err != nil {
			return err
		}
	}
	return nil
}

// cloneAt makes a fresh clone of repo on branch. A checkout without a branch
// ("HEAD") has none to name, so its commit is checked out in the clone.
func cloneAt(repo, branch, clone string) error {
	if branch != "HEAD" {
		_, err := sh("", "git", "clone", "-q", "--branch", branch, repo, clone)
		return err
	}
	commit, err := sh(repo, "git", "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if _, err := sh("", "git", "clone", "-q", repo, clone); err != nil {
		return err
	}
	_, err = sh(clone, "git", "checkout", "-q", "--detach", commit)
	return err
}

// --- the user's way ---

// fake makes members run on a fake Pi, mounted from a folder of the test.
func (t *try) fake(work string) error {
	fake := filepath.Join(work, "fake")
	os.MkdirAll(fake, 0o755)
	if err := t.linuxBuild(filepath.Join(fake, "fakepi"), "./internal/pirun/fakepi"); err != nil {
		return err
	}
	rules := `[
 {"match": "Choose where the run goes next", "reply": "Ready.\nNEXT: end"},
 {"match": "Stage \"review\"", "reply": "Looks right. VERDICT ready"},
 {"match": "Stage \"build\"", "reply": "Built it.", "write": {"path": "parser.txt", "text": "parser\n"}}
]`
	os.WriteFile(filepath.Join(fake, "fakepi.json"), []byte(rules), 0o644)
	override := filepath.Join(work, "compose.fake.yaml")
	os.WriteFile(override, []byte(`services:
  rig-roll:
    environment:
      RIGROLL_PI: /fake/fakepi
      FAKEPI_SCRIPT: /fake/fakepi.json
    volumes:
      - `+fake+`:/fake:ro
`), 0o644)
	t.files = append(t.files, override)
	return nil
}

// demo makes a small git project in /projects and a team on it.
func (t *try) demo() (string, error) {
	if _, err := t.exec(`set -e; mkdir -p /projects/demo; cd /projects/demo; git init -q -b main; echo "A demo project." > README.md; git add README.md; git commit -q -m Start`); err != nil {
		return "", err
	}
	var made struct{ ID string }
	err := t.call("POST", "/api/factories", map[string]string{"name": "Demo", "project": "/projects/demo", "template": "starter"}, &made)
	return made.ID, err
}

// parser makes a demo team with a check, which takes one task from the
// owner's message to the merge.
func (t *try) parser() (fid, item string, err error) {
	if fid, err = t.demo(); err != nil {
		return "", "", err
	}
	if err := t.call("PATCH", "/api/f/"+fid+"/config", map[string]string{"check": "test -f parser.txt && go version"}, nil); err != nil {
		return "", "", err
	}
	var said struct{ Item string }
	if err := t.call("POST", "/api/f/"+fid+"/say", map[string]any{"member": "lead", "text": "Build the parser", "new": true}, &said); err != nil {
		return "", "", err
	}
	return fid, said.Item, t.runTask(fid, said.Item)
}

// tell says text to the Analyst and waits for words in what it answers, on
// the team's event stream.
func (t *try) tell(fid, text, want string) error {
	req, _ := http.NewRequest("GET", "http://"+t.host+"/api/f/"+fid+"/events", nil)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	resp, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := t.call("POST", "/api/f/"+fid+"/say", map[string]any{"member": "analyst", "text": text}, nil); err != nil {
		return err
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		if strings.Contains(sc.Text(), want) {
			return nil
		}
	}
	return fmt.Errorf("analyst never said %q", want)
}

func (t *try) user(work string) error {
	if err := t.fake(work); err != nil {
		return err
	}
	if err := t.up(true); err != nil {
		return err
	}
	if err := t.pageAnswers(); err != nil {
		return err
	}
	if err := t.onlyHere(); err != nil {
		return err
	}
	tools, err := t.exec(`pi --version; node --version; git --version; go version; playwright-cli --version`)
	if err != nil {
		return err
	}
	say("inside: %s", strings.ReplaceAll(tools, "\n", ", "))

	fid, item, err := t.parser()
	if err != nil {
		return err
	}
	merged, _ := t.exec(`git -C /projects/demo log --format=%s main -- parser.txt`)
	if strings.TrimSpace(merged) == "" {
		return errors.New("the task's work is not on main in /projects/demo")
	}
	say("a team on /projects/demo ran %s through build and check, and it was merged", item)
	// What git on this computer sees of the project folder.
	for _, e := range t.env {
		if dir, ok := strings.CutPrefix(e, "RIGROLL_PROJECTS="); ok {
			demo := filepath.Join(dir, "demo")
			log, err := sh(demo, "git", "log", "--format=%s", "main", "--", "parser.txt")
			if err != nil || log == "" {
				return fmt.Errorf("git on this computer does not see the merge in %s: %v", demo, err)
			}
			wt, _ := sh(demo, "git", "worktree", "list")
			say("git on this computer sees the merged work in %s; its worktree list:\n%s", demo, wt)
		}
	}

	// No source: no Rebuild, and plain words for it.
	if err := t.noSource(); err != nil {
		return err
	}

	// The sign-in files (stand-ins) and everything else outlive the container.
	if _, err := t.exec(`set -e; mkdir -p ~/.pi/agent ~/.rig-roll/pi-agent; echo '{"stand-in":1}' > ~/.pi/agent/auth.json; echo '{"stand-in":1}' > ~/.rig-roll/pi-agent/auth.json`); err != nil {
		return err
	}
	if err := t.down(false); err != nil {
		return err
	}
	if err := t.up(false); err != nil {
		return err
	}
	var o struct{ Factories []struct{ ID, Name string } }
	if err := t.call("GET", "/api/hub", nil, &o); err != nil {
		return err
	}
	if len(o.Factories) != 1 || o.Factories[0].ID != fid {
		return fmt.Errorf("after down and up the hub has %+v", o.Factories)
	}
	var it map[string]any
	if err := t.call("GET", "/api/f/"+fid+"/items/"+item, nil, &it); err != nil {
		return err
	}
	if s := state(it); s != "done" {
		return fmt.Errorf("after down and up %s is %q", item, s)
	}
	if _, err := t.exec(`test -s ~/.pi/agent/auth.json && test -s ~/.rig-roll/pi-agent/auth.json`); err != nil {
		return errors.New("the sign-in files are gone after down and up")
	}
	say("after docker compose down and up: the team, %s (done) and the sign-in files are still there", item)
	return nil
}

// pageAnswers checks the page from this computer, as a browser asks.
func (t *try) pageAnswers() error {
	b, code, err := t.get("/", t.host)
	if err != nil || code != 200 || !strings.Contains(string(b), "<title>rig-roll") {
		return fmt.Errorf("the page at http://%s/: %d %v", t.host, code, err)
	}
	say("the page answers at http://%s/", t.host)
	return nil
}

// onlyHere checks that only 127.0.0.1 with the allowed Host gets answers.
func (t *try) onlyHere() error {
	if _, code, err := t.get("/", "evil.example"); err != nil || code != 403 {
		return fmt.Errorf("another Host: %d %v, want 403", code, err)
	}
	var e struct{ Error string }
	code, err := t.raw("POST", "/api/factories", "http://evil.example", map[string]string{}, &e)
	if err != nil || code != 403 {
		return fmt.Errorf("another Origin: %d %v, want 403", code, err)
	}
	ip := lanIP()
	if ip == "" {
		say("no address of another network on this computer, so the outside try was skipped")
		return nil
	}
	c := http.Client{Timeout: 3 * time.Second}
	if resp, err := c.Get("http://" + net.JoinHostPort(ip, strconv.Itoa(*port)) + "/"); err == nil {
		resp.Body.Close()
		return fmt.Errorf("the port answered on %s (%s)", ip, resp.Status)
	}
	say("another Host and Origin are refused; %s:%d (this computer's network address) does not answer", ip, *port)
	return nil
}

// runTask says Yes to every card of the item until it is done.
func (t *try) runTask(fid, item string) error {
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		var o struct {
			Waiting []struct{ Factory, Item, Decision, Kind string }
		}
		if err := t.call("GET", "/api/hub", nil, &o); err != nil {
			return err
		}
		for _, w := range o.Waiting {
			if w.Factory == fid {
				if err := t.call("POST", "/api/f/"+fid+"/decisions/"+w.Decision, map[string]string{"answer": "yes"}, nil); err != nil {
					return fmt.Errorf("answering %s (%s): %w", w.Decision, w.Kind, err)
				}
				say("said Yes to %s: %s", w.Decision, w.Kind)
			}
		}
		var it map[string]any
		if err := t.call("GET", "/api/f/"+fid+"/items/"+item, nil, &it); err != nil {
			return err
		}
		if state(it) == "done" {
			return nil
		}
		time.Sleep(time.Second)
	}
	var it json.RawMessage
	t.call("GET", "/api/f/"+fid+"/items/"+item, nil, &it)
	return fmt.Errorf("%s did not finish in 4 minutes: %s", item, it)
}

// noSource checks the page and hub_rebuild in a container without source.
func (t *try) noSource() error {
	const words = "This container has no rig-roll source to build from. Update by rebuilding the image: git pull, then docker compose up --build."
	var a struct {
		Container bool
		Source    string
		Error     string
	}
	if err := t.call("GET", "/api/app", nil, &a); err != nil {
		return err
	}
	if !a.Container || a.Source != "" || a.Error != words {
		return fmt.Errorf("/api/app: %+v", a)
	}
	var e struct{ Error string }
	if code, err := t.raw("POST", "/api/app/rebuild", "http://"+t.host, map[string]string{}, &e); err != nil || code != 409 || e.Error != words {
		return fmt.Errorf("Rebuild: %d %v %q", code, err, e.Error)
	}
	// hub_rebuild, called with the Lead's own token, from its Pi's environment.
	env, err := t.exec(`for p in /proc/[0-9]*; do if tr '\0' '\n' < $p/environ 2>/dev/null | grep -qx 'RIGROLL_ROLE=lead'; then tr '\0' '\n' < $p/environ | grep -E '^RIGROLL_(TOKEN|FACTORY|MEMBER)='; break; fi; done`)
	if err != nil {
		return err
	}
	v := map[string]string{}
	for _, l := range strings.Split(env, "\n") {
		if k, val, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			v[k] = val
		}
	}
	if v["RIGROLL_TOKEN"] == "" {
		return errors.New("no Lead process found in the container")
	}
	req, _ := http.NewRequest("POST", "http://"+t.host+"/api/agent/hub_rebuild", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+v["RIGROLL_TOKEN"])
	req.Header.Set("X-Rigroll-Factory", v["RIGROLL_FACTORY"])
	req.Header.Set("X-Rigroll-Member", v["RIGROLL_MEMBER"])
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), words) {
		return fmt.Errorf("hub_rebuild: %s %s", resp.Status, b)
	}
	say("hub_rebuild answers: %s", words)
	// The page, in the container's own browser: "In Docker", no Rebuild.
	snap, err := t.exec(`cd /tmp && echo '{"browser":{"isolated":true,"launchOptions":{"headless":true}}}' > pw.json && timeout 120 playwright-cli -s=dt --config=pw.json open http://127.0.0.1:4600/ >/dev/null; for i in 1 2 3 4 5 6 7 8 9 10; do sleep 2; timeout 60 playwright-cli -s=dt snapshot --filename=snap.yml >/dev/null; grep -q "In Docker" snap.yml && break; done; cat snap.yml; timeout 30 playwright-cli -s=dt close >/dev/null 2>&1; true`)
	if err != nil {
		return err
	}
	if !strings.Contains(snap, "In Docker") || strings.Contains(snap, "Rebuild") || strings.Contains(snap, "Build and restart") {
		return fmt.Errorf("the page's top bar, in a browser:\n%s", snap)
	}
	say("the page shows \"In Docker\" and no Rebuild button")
	return nil
}

// --- the development way ---

// retitle gives the clone's page the title mark, until undo is called.
func (t *try) retitle(mark string) (undo func(), err error) {
	pagePath := filepath.Join(t.dir, "internal", "web", "page.html")
	src, err := os.ReadFile(pagePath)
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(src, []byte("<title>rig-roll</title>")) {
		return nil, errors.New("page.html has no <title>rig-roll</title> to change")
	}
	os.WriteFile(pagePath, bytes.Replace(src, []byte("<title>rig-roll</title>"), []byte("<title>"+mark+"</title>"), 1), 0o644)
	return func() { os.WriteFile(pagePath, src, 0o644) }, nil
}

func (t *try) dev(work string) error {
	if err := t.fake(work); err != nil {
		return err
	}
	if err := t.up(true); err != nil {
		return err
	}
	if err := t.pageAnswers(); err != nil {
		return err
	}
	var a struct {
		Container bool
		Source    string
		Error     string
	}
	if err := t.call("GET", "/api/app", nil, &a); err != nil {
		return err
	}
	if !a.Container || a.Source != "/rig-roll" || a.Error != "" {
		return fmt.Errorf("/api/app: %+v", a)
	}
	// A member with a session of its own, to see it again after the restart.
	fid, err := t.demo()
	if err != nil {
		return err
	}
	if err := t.tell(fid, "Note the word kiwi", "Done: Note the word kiwi"); err != nil {
		return err
	}
	id1, started1 := t.container()
	mark := "rig-roll, rebuilt in Docker " + strconv.FormatInt(time.Now().Unix(), 36)
	undo, err := t.retitle(mark)
	if err != nil {
		return err
	}
	defer undo()
	var e struct{ Error string }
	if code, err := t.raw("POST", "/api/app/rebuild", "http://"+t.host, map[string]string{}, &e); err != nil || code != 200 {
		return fmt.Errorf("Rebuild: %d %v %s", code, err, e.Error)
	}
	start := time.Now()
	say("Rebuild asked for, with the title changed to %q", mark)
	if err := t.waitFor(mark, *limit); err != nil {
		var st json.RawMessage
		t.call("GET", "/api/app", nil, &st)
		return fmt.Errorf("%w; /api/app: %s", err, st)
	}
	id2, started2 := t.container()
	if id1 == "" || id1 != id2 || started1 != started2 {
		return fmt.Errorf("the container changed: %s (%s) then %s (%s)", id1, started1, id2, started2)
	}
	say("the new title is served after %s by the same container %.12s, started at %s", time.Since(start).Round(time.Second), id2, started2)
	if err := t.tell(fid, "what did you just do", "I last worked on: Note the word kiwi"); err != nil {
		return fmt.Errorf("after the rebuild: %w", err)
	}
	say("after the rebuild the Analyst goes on in its session: \"I last worked on: Note the word kiwi\"")
	if err := t.down(false); err != nil {
		return err
	}
	if err := t.up(false); err != nil {
		return err
	}
	if err := t.waitFor(mark, time.Minute); err != nil {
		return fmt.Errorf("after down and up: %w", err)
	}
	say("after docker compose down and up the rebuilt rig-roll still serves the new title")
	return nil
}

func (t *try) waitFor(mark string, d time.Duration) error {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if b, code, err := t.get("/", t.host); err == nil && code == 200 && bytes.Contains(b, []byte(mark)) {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("the page did not show %q within %s", mark, d)
}

// --- compose ---

func (t *try) compose(args ...string) (string, error) {
	env, a := t.composeArgs(args...)
	return shEnv(t.dir, env, "docker", a...)
}

// composeArgs is the environment and arguments of docker for this try.
func (t *try) composeArgs(args ...string) (env, a []string) {
	a = []string{"compose", "-p", t.project}
	for _, f := range t.files {
		a = append(a, "-f", f)
	}
	// Mock ports of its own too, so it runs beside the owner's container.
	return append([]string{"RIGROLL_PORT=" + strconv.Itoa(*port), "RIGROLL_MOCK_PORTS=4680-4687"}, t.env...), append(a, args...)
}

func (t *try) up(build bool) error {
	args := []string{"up", "-d"}
	if build {
		args = append(args, "--build")
	}
	start := time.Now()
	if _, err := t.compose(args...); err != nil {
		return err
	}
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if _, code, err := t.get("/api/hub", t.host); err == nil && code == 200 {
			say("docker compose %s: up in %s", strings.Join(args, " "), time.Since(start).Round(time.Second))
			return nil
		}
		time.Sleep(time.Second)
	}
	return errors.New("the hub did not answer within 3 minutes of docker compose up")
}

func (t *try) down(volumes bool) error {
	args := []string{"down"}
	if volumes {
		args = append(args, "-v")
	}
	_, err := t.compose(args...)
	if err == nil && !volumes {
		say("docker compose down")
	}
	return err
}

func (t *try) logs() {
	out, _ := t.compose("logs", "--tail", "60")
	fmt.Fprintln(os.Stderr, out)
}

func (t *try) exec(script string) (string, error) {
	return t.compose("exec", "-T", "rig-roll", "sh", "-c", script)
}

// container is the rig-roll container's id and when it started.
func (t *try) container() (string, string) {
	id, _ := t.compose("ps", "-q", "rig-roll")
	started, _ := sh("", "docker", "inspect", "-f", "{{.State.StartedAt}}", id)
	return id, started
}

// --- HTTP, as the page in the browser of this computer ---

func (t *try) get(path, host string) ([]byte, int, error) {
	req, _ := http.NewRequest("GET", "http://"+t.host+path, nil)
	req.Host = host
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return b, resp.StatusCode, nil
}

func (t *try) raw(method, path, origin string, body, out any) (int, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, "http://"+t.host+path, rd)
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if out != nil {
		json.Unmarshal(b, out)
	}
	return resp.StatusCode, nil
}

func (t *try) call(method, path string, body, out any) error {
	var e struct{ Error string }
	var raw json.RawMessage
	code, err := t.raw(method, path, "http://"+t.host, body, &raw)
	if err != nil {
		return err
	}
	if code != 200 {
		json.Unmarshal(raw, &e)
		return fmt.Errorf("%s %s: %d %s", method, path, code, e.Error)
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func state(it map[string]any) string {
	if s, ok := it["state"].(string); ok {
		return s
	}
	if inner, ok := it["item"].(map[string]any); ok {
		s, _ := inner["state"].(string)
		return s
	}
	return ""
}

// lanIP is an address of this computer on a network other than itself.
func lanIP() string {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				return n.IP.String()
			}
		}
	}
	return ""
}

// --- commands ---

func say(f string, a ...any) {
	if stopped.Err() == nil { // no ok lines while cleaning up after Ctrl-C
		fmt.Printf("ok: "+f+"\n", a...)
	}
}

func sh(dir string, name string, args ...string) (string, error) {
	return shEnv(dir, nil, name, args...)
}

func shEnv(dir string, env []string, name string, args ...string) (string, error) {
	busy.RLock()
	defer busy.RUnlock()
	return command(stopped, dir, env, name, args...)
}

// command runs a program; when ctx ends it is interrupted, as by Ctrl-C.
func command(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 30 * time.Second
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	s := strings.TrimSpace(out.String())
	if err != nil {
		return s, fmt.Errorf("%s %s: %v\n%s", name, strings.Join(args, " "), err, s)
	}
	return s, nil
}

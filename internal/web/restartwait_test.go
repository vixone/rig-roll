package web

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
	"rigroll/internal/update"
)

// T-273: a restart cuts no running command.

// waitingUpdater builds at once and then waits as update.Updater does.
type waitingUpdater struct {
	mu    sync.Mutex
	state string
	calls int
	newer int
	wait  func() bool
}

func (u *waitingUpdater) Rebuild() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.state == "waiting" || u.state == "restarting" {
		return update.ErrBusy
	}
	u.calls++
	u.state = "waiting"
	wait := u.wait
	go func() {
		next := "idle"
		if wait() {
			next = "restarting"
		}
		u.mu.Lock()
		u.state = next
		u.mu.Unlock()
	}()
	return nil
}

func (u *waitingUpdater) Status() update.Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	st := u.state
	if st == "" {
		st = "idle"
	}
	return update.Status{State: st, Newer: u.newer, Head: "abc"}
}

func (u *waitingUpdater) State() string { return u.Status().State }
func (u *waitingUpdater) count() int    { u.mu.Lock(); defer u.mu.Unlock(); return u.calls }

// restartEnv is a server whose members can call it, and which can be
// restarted on the same address and home.
type restartEnv struct {
	*env
	u            *waitingUpdater
	cur          atomic.Pointer[http.Handler]
	opt          hub.Options
	clock        *clock
	limit        time.Duration
	stopSelf     func()
	selfDir, dir string // the two teams' projects
}

func startRestart(t *testing.T, limit time.Duration, rules ...pitest.Rule) *restartEnv {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	log := pitest.Use(t, rules...)
	r := &restartEnv{env: &env{t: t, log: log}, limit: limit, clock: &clock{t: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}}
	r.selfDir, r.dir = r.project(), r.project()
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		(*r.cur.Load()).ServeHTTP(w, q)
	}))
	r.ts, r.host = ts, ts.Listener.Addr().String()
	r.opt = hub.Options{Home: t.TempDir(), Templates: map[string]fs.FS{"starter": os.DirFS("../../templates/starter")}, Order: []string{"starter"},
		URL: "http://" + r.host, AgentKey: []byte("test key"), SelfSource: r.selfDir}
	r.open()
	ts.Start()
	t.Cleanup(func() { r.shut(); ts.Close() })
	for name, dir := range map[string]string{"Self": r.selfDir, "Other": r.dir} {
		if resp, b := r.do("POST", "/api/factories", r.origin(), map[string]string{"name": name, "project": dir, "template": "starter"}, nil); resp.StatusCode != 200 {
			t.Fatalf("create: %d %s", resp.StatusCode, b)
		}
	}
	return r
}

// open starts a hub and a server on it, as one run of rig-roll.
func (r *restartEnv) open() {
	h, err := hub.New(r.opt)
	if err != nil {
		r.t.Fatal(err)
	}
	r.u = &waitingUpdater{}
	s := &Server{Hub: h, Host: r.host, Token: "secret", Update: r.u, RebuildSettle: 200 * time.Millisecond, RebuildPoll: 20 * time.Millisecond,
		RestartLimit: r.limit, SelfPoll: 50 * time.Millisecond, Now: r.clock.now}
	r.u.wait = s.WaitForMembers
	handler := s.Handler()
	r.cur.Store(&handler)
	r.hub, r.srv = h, s
	r.stopSelf = s.StartSelfUpdate()
}

func (r *restartEnv) shut() {
	r.stopSelf()
	r.srv.cancelBuild()
	r.srv.takePending()
	r.hub.Close()
}

// restart ends this run, as the new binary taking over does.
func (r *restartEnv) restart() {
	r.t.Helper()
	wait(r.t, "the restart", func() bool { return r.u.State() == "restarting" })
	r.shut()
	r.open()
	r.hub.Start()
	r.hub.AfterRestart("0123456789abcdef")
}

func (r *restartEnv) post(path string, body any) {
	r.t.Helper()
	if resp, b := r.do("POST", path, r.origin(), body, nil); resp.StatusCode != 200 {
		r.t.Fatalf("%s: %d %s", path, resp.StatusCode, b)
	}
}

func (r *restartEnv) app() AppStatus {
	_, b := r.do("GET", "/api/app", "", nil, nil)
	var a AppStatus
	json.Unmarshal(b, &a)
	return a
}

func (r *restartEnv) atWork(part string) bool {
	what, _ := r.hub.AtWork()
	return strings.Contains(strings.Join(what, "; "), part)
}

// runs counts how often a tool call with this mark ran.
func runs(mark string) int {
	b, _ := os.ReadFile(mark)
	return strings.Count(string(b), "ran")
}

// cmd is a bash call that runs at gate (or at once) and marks mark.
func cmd(command, once, gate, mark string) map[string]any {
	return map[string]any{"name": "bash", "args": map[string]any{"command": command}, "once": once, "until": gate, "mark": mark}
}

// two is a member's turn of two commands: the first runs until gate opens.
type two struct {
	gate          pitest.Gate
	first, second string // the marks
}

func twoCommands(t *testing.T, name string) (two, []map[string]any) {
	d := t.TempDir()
	c := two{pitest.NewGate(t), filepath.Join(d, "first"), filepath.Join(d, "second")}
	return c, []map[string]any{
		cmd("go test ./"+name, name+"-1", c.gate.File, c.first),
		cmd("go vet ./"+name, name+"-2", "", c.second),
	}
}

// stageRules run a task in Other whose build stage runs these calls.
func stageRules(tools []map[string]any) []pitest.Rule {
	build := pitest.Rule{Reply: "Built it.", Tools: tools, Write: &pitest.Write{Path: "parser.txt", Text: "parser\n"}}
	first, resumed := build, build
	first.Match, resumed.Match = `Stage "build"`, "You were interrupted"
	return append([]pitest.Rule{resumed, first}, toCard...)
}

// startStage files a task in Other and answers its cards until the build
// stage's first command runs, at gate. rig-roll lists a command before the
// member asks whether a restart holds it, so the gate tells more.
func (r *restartEnv) startStage(gate pitest.Gate) {
	r.t.Helper()
	r.post("/api/f/other/say", map[string]any{"member": "lead", "text": "Build the parser", "new": true})
	f := r.hub.Factory("other")
	wait(r.t, "the build stage's command", func() bool {
		if it, ok := f.Item("T-1"); ok {
			for _, d := range it.Decisions {
				if d.Answer == "" && !d.Withdrawn {
					r.do("POST", "/api/f/other/decisions/"+d.ID, r.origin(), map[string]any{"answer": "yes"}, nil)
				}
			}
		}
		return r.atWork("go test ./stage") && gate.Reached()
	})
}

// A member in the middle of a command finishes it, starts no other, and
// goes on after the restart without running it again: for the page's button
// and for auto mode's own update, while the stage still runs.
func TestARestartLetsACommandEndAndTheStageGoesOn(t *testing.T) {
	for _, how := range []string{"button", "auto"} {
		t.Run(how, func(t *testing.T) {
			c, tools := twoCommands(t, "stage")
			r := startRestart(t, time.Minute, stageRules(tools)...)
			r.startStage(c.gate)
			if how == "button" {
				r.post("/api/app/rebuild", nil)
			} else {
				r.u.mu.Lock()
				r.u.newer = 2
				r.u.mu.Unlock()
				setAuto(t, r.env, "self", true)
			}
			wait(t, "the wait", func() bool { return r.u.State() == "waiting" && r.hub.Factory("other").Draining() })
			a := r.app()
			if !strings.Contains(strings.Join(a.WaitingOn, "; "), "Other: Builder-1 runs go test ./stage") || a.Waits == "" {
				t.Fatalf("app: %+v", a)
			}
			if how == "auto" && a.PendingBy != "auto mode" {
				t.Fatalf("by %q", a.PendingBy)
			}
			never(t, "restarted in the middle of the command", 500*time.Millisecond, func() bool { return r.u.State() != "waiting" })
			c.gate.Open()
			wait(t, "the restart", func() bool { return r.u.State() == "restarting" })
			if runs(c.first) != 1 || runs(c.second) != 0 {
				t.Fatalf("before the restart: first ran %d times, second %d", runs(c.first), runs(c.second))
			}
			r.restart()
			wait(t, "the stage to go on", func() bool { return runs(c.second) == 1 })
			if runs(c.first) != 1 {
				t.Fatalf("the finished command ran again: %d", runs(c.first))
			}
			if note := r.hub.RebuildNote(); how == "auto" && !strings.HasPrefix(note, "rig-roll updated itself: 2 new commits") || strings.Contains(note, "did not wait") {
				t.Fatalf("note %q", note)
			}
		})
	}
}

// chats are two members of Other at work: stuck's command does not end,
// and free's ends once its gate opens, so free is held before its second.
func startChats(t *testing.T, limit time.Duration) (r *restartEnv, stuck, free two) {
	t.Helper()
	stuck, a := twoCommands(t, "stuck")
	free, b := twoCommands(t, "free")
	r = startRestart(t, limit,
		pitest.Rule{Match: "run stuck", Reply: "ok", Tools: a},
		pitest.Rule{Match: "run free", Reply: "ok", Tools: b})
	r.post("/api/f/other/say", map[string]any{"member": "builder", "text": "run stuck"})
	r.post("/api/f/other/say", map[string]any{"member": "reviewer", "text": "run free"})
	wait(t, "both commands", func() bool {
		return r.atWork("./stuck") && r.atWork("./free") && stuck.gate.Reached() && free.gate.Reached()
	})
	return r, stuck, free
}

// held opens free's gate and waits until free waits before its second
// command.
func held(t *testing.T, r *restartEnv, free two) {
	t.Helper()
	wait(t, "the hold", func() bool { return r.hub.Factory("other").Draining() })
	free.gate.Open()
	wait(t, "free to be held", func() bool { return runs(free.first) == 1 && !r.atWork("Reviewer") })
	never(t, "a held member ran its next command", 300*time.Millisecond, func() bool { return runs(free.second) > 0 })
}

// Past the limit the button restarts anyway and names what it cut.
func TestPastTheLimitTheButtonRestartsAndNamesWhatItCut(t *testing.T) {
	r, stuck, free := startChats(t, 1500*time.Millisecond)
	r.post("/api/app/rebuild", nil)
	held(t, r, free)
	wait(t, "the restart", func() bool { return r.u.State() == "restarting" })
	if runs(stuck.first) != 0 || runs(free.second) != 0 {
		t.Fatal("a command ran that should not")
	}
	r.restart()
	note := r.hub.RebuildNote()
	if !strings.Contains(note, "It did not wait for: Other: Builder-1 runs go test ./stuck.") || strings.Contains(note, "Reviewer") {
		t.Fatalf("note %q", note)
	}
}

// Past the limit auto mode's update gives up: the held member goes on with
// the call it was held at, and the update is tried again later.
func TestPastTheLimitASelfUpdateGivesUpAndTriesLater(t *testing.T) {
	r, stuck, free := startChats(t, 1500*time.Millisecond)
	r.u.mu.Lock()
	r.u.newer = 1
	r.u.mu.Unlock()
	setAuto(t, r.env, "self", true)
	held(t, r, free)
	wait(t, "it to give up", func() bool { return r.u.State() == "idle" && !r.hub.Draining() })
	wait(t, "the held member to go on", func() bool { return runs(free.second) == 1 })
	if runs(free.first) != 1 || runs(stuck.first) != 0 || !r.atWork("./stuck") {
		t.Fatal("a command was cut or ran again")
	}
	self := r.hub.Factory("self")
	var notes []string
	for _, x := range self.Since(0) {
		if x.Kind == "note" {
			notes = append(notes, x.Text)
		}
	}
	want := "rig-roll put off its own update after waiting 0 minutes: Other: Builder-1 runs go test ./stuck. It tries again in 30 minutes, or sooner once every team is quiet."
	if len(notes) != 1 || notes[0] != want {
		t.Fatalf("notes %q", notes)
	}
	if q := len(self.Summary().LeadQueue); q != 0 {
		t.Fatalf("the Lead got %d turns", q)
	}
	never(t, "tried again inside the gap", 400*time.Millisecond, func() bool { return r.u.count() > 1 })
	r.clock.add(SelfUpdateGap)
	wait(t, "the next try", func() bool { return r.u.count() == 2 })
	stuck.gate.Open()
	wait(t, "the restart", func() bool { return r.u.State() == "restarting" })
}

// While it waits the owner can cancel, and the held members go on.
func TestCancelLetsTheHeldMembersGoOn(t *testing.T) {
	r, _, free := startChats(t, time.Minute)
	r.post("/api/app/rebuild", nil)
	held(t, r, free)
	r.post("/api/app/rebuild/cancel", nil)
	wait(t, "the held member to go on", func() bool { return runs(free.second) == 1 })
	wait(t, "idle", func() bool { return r.u.State() == "idle" && !r.hub.Draining() })
	if !r.atWork("./stuck") {
		t.Fatal("the running command was cut")
	}
	if resp, _ := r.do("POST", "/api/app/rebuild/now", r.origin(), nil, nil); resp.StatusCode != 409 {
		t.Fatalf("now with nothing waiting: %d", resp.StatusCode)
	}
}

// early notes an answer written once now is closed.
type early struct {
	*httptest.ResponseRecorder
	now  chan struct{}
	late bool
}

func (w *early) Write(b []byte) (int, error) {
	select {
	case <-w.now:
		w.late = true
	default:
	}
	return w.ResponseRecorder.Write(b)
}

// Restart now ends the wait at once and names what it cut.
func TestRestartNowDoesNotWait(t *testing.T) {
	r, stuck, free := startChats(t, time.Minute)
	r.post("/api/app/rebuild", nil)
	held(t, r, free)
	// The page gets its answer before the wait ends: the server that would
	// send it is stopping right after.
	w := &early{ResponseRecorder: httptest.NewRecorder(), now: r.srv.underWay().now}
	r.srv.appRestartNow(w, httptest.NewRequest("POST", "/api/app/rebuild/now", nil))
	if w.Code != 200 || w.late {
		t.Fatalf("now: %d, answered after the wait ended: %v", w.Code, w.late)
	}
	r.restart()
	if runs(stuck.first) != 0 {
		t.Fatal("the stuck command ran")
	}
	if note := r.hub.RebuildNote(); !strings.Contains(note, "It did not wait for: Other: Builder-1 runs go test ./stuck.") {
		t.Fatalf("note %q", note)
	}
}

// A member held before its next command can still be stopped, and then
// runs nothing.
func TestStopOnAHeldMember(t *testing.T) {
	r, _, free := startChats(t, time.Minute)
	r.post("/api/app/rebuild", nil)
	held(t, r, free)
	r.post("/api/f/other/stop", map[string]any{"member": "reviewer"})
	f := r.hub.Factory("other")
	wait(t, "stopped", func() bool { return !f.Member("reviewer").Busy() })
	r.post("/api/app/rebuild/cancel", nil)
	never(t, "the stopped member ran its command", 500*time.Millisecond, func() bool { return runs(free.second) > 0 })
}

// While a restart waits, no check and no merge starts; both run once it
// waits no longer.
func TestNoCheckOrMergeStartsWhileARestartWaits(t *testing.T) {
	stuck, tools := twoCommands(t, "stuck")
	rules := append([]pitest.Rule{{Match: "run stuck", Reply: "ok", Tools: tools}}, toCard...)
	r := startRestart(t, time.Minute, rules...)
	f := mergeCard(t, r.env, "echo checked")
	wait(t, "the card's check", func() bool { d := mergeCardOf(f); return d != nil && d.Check != nil && f.ChecksRunning() == 0 })
	r.post("/api/f/self/say", map[string]any{"member": "builder", "text": "run stuck"})
	wait(t, "the command", func() bool { return r.atWork("./stuck") && stuck.gate.Reached() })

	r.post("/api/app/rebuild", nil)
	wait(t, "the hold", f.Draining)
	r.post("/api/f/other/items/T-1/check", nil)
	never(t, "a check started", 500*time.Millisecond, func() bool { return f.ChecksRunning() > 0 })
	r.post("/api/app/rebuild/cancel", nil)
	wait(t, "the check once it waits no longer", func() bool {
		it, _ := f.Item("T-1")
		return !it.Checking && f.ChecksRunning() == 0 && !f.Draining()
	})

	r.post("/api/app/rebuild", nil)
	wait(t, "the hold", f.Draining)
	r.post("/api/f/other/decisions/"+mergeCardOf(f).ID, map[string]any{"answer": "yes"})
	merged := func() bool { it, _ := f.Item("T-1"); return it.State == "done" }
	never(t, "merged while the restart waited", 500*time.Millisecond, merged)
	r.post("/api/app/rebuild/cancel", nil)
	wait(t, "the merge", merged)
	stuck.gate.Open()
}

// While it waits the page names what it waits for and offers Restart now
// and Cancel, in place of Build and restart.
func TestThePageNamesWhatARestartWaitsFor(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "appButton") + fn(t, src, "appPanel") + fn(t, src, "rebuildWaits") + `
function render() {} function loadApp() {} function rebuild() {} function cancelRebuild() {} function restartNow() {}
function imageButton() {} function howtoButton() {} function rebuildStep() { return 'Waiting…'; } function stepSecs() { return 0; }
function rebuildSteps() { return null; } function workingCount() { return 0; } function short(x) { return x || ''; }
const S = { appOpen: true };
S.app = { state: 'waiting', newer: 0, running: {}, waits: 'The new build is ready.', waitingOn: ['Other: Builder-1 runs go test ./...', 'Other: the check of T-1'] };
const n = appButton();
console.log([text(n.kids[0]), text(all(n, (x) => x.props.id === 'app-holds')[0]), all(n, (x) => x.props && x.props.id).map((x) => x.props.id).join(',')].join('\n'));
`
	got := node(t, js)
	for _, want := range []string{"Restart waits for 2", "The new build is ready.", "Builder-1 runs go test ./...", "the check of T-1", "app-cancel,app-now"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q in %s", want, got)
		}
	}
	if strings.Contains(got, "app-rebuild") {
		t.Errorf("Build and restart still shows: %s", got)
	}
}

// The Lead's second session may make few hub calls, but a restart holds it
// like any member.
func TestARestartHoldsTheLeadsSecondSession(t *testing.T) {
	e := start(t)
	l := &leadEnv{env: e, id: e.create("Tools")}
	f := e.hub.Factory(l.id)
	f.SetHold(true)
	defer f.SetHold(false)
	if code, out := l.call(f.Lead()+"-2", "hold", map[string]any{}); code != 200 || !strings.Contains(string(out), "wait") {
		t.Fatalf("hold: %d %s", code, out)
	}
}

// An update that gave up leaves no note behind: the button's restart after
// it names what it cut.
func TestAButtonAfterAGivenUpUpdateNamesWhatItCut(t *testing.T) {
	r, _, free := startChats(t, 1500*time.Millisecond)
	r.u.mu.Lock()
	r.u.newer = 1
	r.u.mu.Unlock()
	setAuto(t, r.env, "self", true)
	held(t, r, free)
	wait(t, "it to give up", func() bool { return r.u.State() == "idle" && !r.hub.Draining() })
	// Nothing to report if rig-roll restarted now.
	if _, err := os.Stat(filepath.Join(r.opt.Home, "rebuild-note.json")); !os.IsNotExist(err) {
		t.Fatalf("the given-up update's note is still there: %v", err)
	}
	r.post("/api/app/rebuild", nil)
	r.restart()
	note := r.hub.RebuildNote()
	if !strings.HasPrefix(note, "rig-roll was rebuilt") || !strings.Contains(note, "It did not wait for: Other: Builder-1 runs go test ./stuck.") {
		t.Fatalf("note %q", note)
	}
}

// Restart now on auto mode's own update names what it cut, too.
func TestRestartNowOnAnUpdateNamesWhatItCut(t *testing.T) {
	r, _, free := startChats(t, time.Minute)
	r.u.mu.Lock()
	r.u.newer = 2
	r.u.mu.Unlock()
	setAuto(t, r.env, "self", true)
	held(t, r, free)
	r.post("/api/app/rebuild/now", nil)
	r.restart()
	want := "rig-roll updated itself: 2 new commits, now at 0123456. It did not wait for: Other: Builder-1 runs go test ./stuck."
	if note := r.hub.RebuildNote(); note != want {
		t.Fatalf("note %q", note)
	}
}

// The step a restart waits in keeps its name while it is under way.
func TestThePageNamesTheStepARestartWaitsIn(t *testing.T) {
	js := fn(t, pageScript(t), "rebuildStep") + `console.log(rebuildStep({ state: 'waiting', step: 'Waiting' }, 4));`
	if got := node(t, js); got != "Letting running commands end… 4 s" {
		t.Fatalf("got %q", got)
	}
}

// Stopping rig-roll while an update waits leaves no note for the next start.
func TestStoppingWhileARestartWaitsLeavesNoNote(t *testing.T) {
	r, _, free := startChats(t, time.Minute)
	r.u.mu.Lock()
	r.u.newer = 1
	r.u.mu.Unlock()
	setAuto(t, r.env, "self", true)
	held(t, r, free)
	r.srv.Close()
	if _, err := os.Stat(filepath.Join(r.opt.Home, "rebuild-note.json")); !os.IsNotExist(err) {
		t.Fatalf("the note is still there: %v", err)
	}
}

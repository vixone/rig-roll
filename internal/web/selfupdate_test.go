package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// T-125: in auto mode rig-roll updates itself.

// clock is a clock the test moves by hand.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// startAuto is startSelf with the self-update loop running on a quick poll
// and a clock of the test's own.
func startAuto(t *testing.T, u *fakeUpdater, rules ...pitest.Rule) (*env, *clock) {
	t.Helper()
	e := startSelf(t, u, rules...)
	c := &clock{t: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)}
	e.srv.SelfPoll, e.srv.Now = 50*time.Millisecond, c.now
	stop := e.srv.StartSelfUpdate()
	t.Cleanup(stop)
	return e, c
}

func setAuto(t *testing.T, e *env, fid string, on bool) {
	t.Helper()
	if err := e.hub.Factory(fid).PatchConfig(factory.ConfigPatch{Auto: &on}); err != nil {
		t.Fatal(err)
	}
}

func (u *fakeUpdater) set(f func(u *fakeUpdater)) { u.mu.Lock(); f(u); u.mu.Unlock() }

// never fails if cond turns true within d.
func never(t *testing.T, what string, d time.Duration, cond func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if cond() {
			t.Fatal(what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAutoModeUpdatesAQuietHubByItself(t *testing.T) {
	u := &fakeUpdater{state: "restarting", newer: 3, head: "0123456789abcdef"}
	e, _ := startAuto(t, u)
	setAuto(t, e, "self", true)
	wait(t, "the self-update", func() bool { return u.count() == 1 })
	var n struct {
		Auto  bool
		Newer int
		By    string
	}
	b, _ := os.ReadFile(filepath.Join(e.hub.Home(), "rebuild-note.json"))
	if json.Unmarshal(b, &n); !n.Auto || n.Newer != 3 || n.By != "auto mode" {
		t.Fatalf("note: %s", b)
	}
	if e.hub.LastSelfUpdate().IsZero() {
		t.Fatal("selfupdate.json was not written")
	}
	never(t, "built twice", 300*time.Millisecond, func() bool { return u.count() > 1 })
}

func TestNoSelfUpdateWithAutoModeOffOrNothingNew(t *testing.T) {
	// Auto mode off, new commits.
	u := &fakeUpdater{state: "restarting", newer: 2, head: "abc"}
	e, _ := startAuto(t, u)
	never(t, "built with auto mode off", 400*time.Millisecond, func() bool { return u.count() > 0 || e.srv.pendingRebuild() != nil })
	// Auto mode on in the other team only: still not.
	setAuto(t, e, "other", true)
	never(t, "built for another team's auto mode", 300*time.Millisecond, func() bool { return u.count() > 0 })
	// Auto mode on, nothing new, or the count cannot be told, or the
	// checkout cannot be built.
	for _, st := range []struct {
		newer int
		err   string
	}{{0, ""}, {-1, ""}, {2, "Go is not installed"}} {
		u.set(func(u *fakeUpdater) { u.newer, u.errStr = st.newer, st.err })
		setAuto(t, e, "self", true)
		never(t, "built with nothing to build", 300*time.Millisecond, func() bool { return u.count() > 0 || e.srv.pendingRebuild() != nil })
	}
}

func TestARebuildTheLeadSetIsLeftAlone(t *testing.T) {
	u := &fakeUpdater{state: "restarting", head: "abc"}
	e, _ := startAuto(t, u, pitest.Rule{Match: "slow", Reply: "ok", DelayMs: 1200})
	e.hub.Factory("other").SayWith("builder", "slow", "", nil, false)
	wait(t, "busy", func() bool { return len(e.hub.Busy()) > 0 })
	if code, msg := e.tool("self", "lead", "hub_rebuild", map[string]any{}); code != 200 {
		t.Fatalf("lead: %d %s", code, msg)
	}
	p := e.srv.pendingRebuild()
	u.set(func(u *fakeUpdater) { u.newer = 2 })
	setAuto(t, e, "self", true)
	time.Sleep(300 * time.Millisecond)
	if q := e.srv.pendingRebuild(); q != p || q.auto {
		t.Fatalf("the Lead's rebuild was replaced: %+v", q)
	}
	wait(t, "the Lead's rebuild", func() bool { return u.count() == 1 })
	never(t, "a second build", 400*time.Millisecond, func() bool { return u.count() > 1 })
	if b, _ := os.ReadFile(filepath.Join(e.hub.Home(), "rebuild-note.json")); strings.Contains(string(b), `"auto"`) {
		t.Fatalf("the note is auto mode's: %s", b)
	}
}

// While members work, one self-update is set; the next waits out
// SelfUpdateGap.
func TestAWorkingTeamGetsOneSelfUpdateInHalfAnHour(t *testing.T) {
	u := &fakeUpdater{newer: 1, head: "first-merge"} // Rebuild leaves it idle
	slow := pitest.NewGate(t)
	e, c := startAuto(t, u, pitest.Rule{Match: "slow", Reply: "ok", Until: slow.File})
	other := e.hub.Factory("other")
	other.SayWith("builder", "slow", "", nil, false)
	wait(t, "busy", func() bool { return len(e.hub.Busy()) > 0 })
	setAuto(t, e, "self", true)
	wait(t, "the first self-update set", func() bool { return e.srv.pendingRebuild() != nil })
	if p := e.srv.pendingRebuild(); !p.auto || p.by != "auto mode" {
		t.Fatalf("pending %+v", p)
	}
	if u.count() != 0 {
		t.Fatal("built while a member worked")
	}
	slow.Next()
	wait(t, "the first build", func() bool { return u.count() == 1 })
	// The restart: the binary runs the checkout's head, and the drain ends.
	u.set(func(u *fakeUpdater) { u.newer = 0 })
	e.hub.SetDrain(false)

	// Another merge five minutes later, members working.
	c.add(5 * time.Minute)
	other.SayWith("builder", "slow", "", nil, false)
	wait(t, "busy", func() bool { return len(e.hub.Busy()) > 0 })
	u.set(func(u *fakeUpdater) { u.newer, u.head = 2, "second-merge" })
	never(t, "a second self-update inside half an hour", 400*time.Millisecond, func() bool { return e.srv.pendingRebuild() != nil })

	// Past the gap it is set.
	c.add(26 * time.Minute)
	wait(t, "the second self-update", func() bool { return e.srv.pendingRebuild() != nil || u.count() == 2 })
}

// mergeCard runs a task in Other to its merge card, answering Yes to the
// cards before it, with check as the team's check.
func mergeCard(t *testing.T, e *env, check string) *factory.Factory {
	t.Helper()
	f := e.hub.Factory("other")
	if err := f.PatchConfig(factory.ConfigPatch{Check: &check}); err != nil {
		t.Fatal(err)
	}
	resp, b := e.do("POST", "/api/f/other/say", e.origin(), map[string]any{"member": "lead", "text": "Build the parser", "new": true}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		if it, ok := f.Item("T-1"); ok {
			for _, d := range it.Decisions {
				if d.Answer != "" || d.Withdrawn {
					continue
				}
				if d.Kind == "merge" {
					return f
				}
				e.do("POST", "/api/f/other/decisions/"+d.ID, e.origin(), map[string]any{"answer": "yes"}, nil)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("no merge card came")
	return nil
}

var toCard = []pitest.Rule{
	{Match: "Choose where the run goes next", Reply: "Ready.\nNEXT: end"},
	{Match: `Stage "review"`, Reply: "Looks right. VERDICT ready"},
	{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "parser.txt", Text: "parser\n"}},
	{Match: "Write a short report", Reply: "Report: the parser is done."},
}

// holdCheck is a check that runs while the mark file is there.
func holdCheck(t *testing.T) (check, mark string) {
	mark = filepath.Join(t.TempDir(), "hold")
	return "while [ -f " + mark + " ]; do sleep 0.05; done; echo checked", mark
}

func mergeCardOf(f *factory.Factory) *factory.Decision {
	it, _ := f.Item("T-1")
	for _, d := range it.Decisions {
		if d.Kind == "merge" && d.Answer == "" {
			return d
		}
	}
	return nil
}

// Step 2: a rebuild the Lead set waits for a check on an open merge card,
// which keeps its result.
func TestARebuildWaitsForACheckOnAnOpenMergeCard(t *testing.T) {
	check, mark := holdCheck(t)
	u := &fakeUpdater{state: "restarting"}
	e := startSelf(t, u, toCard...)
	f := mergeCard(t, e, check)
	os.WriteFile(mark, nil, 0o644)
	if resp, b := e.do("POST", "/api/f/other/items/T-1/check", e.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatalf("recheck: %d %s", resp.StatusCode, b)
	}
	wait(t, "the check running", func() bool { return f.ChecksRunning() == 1 })
	if b := strings.Join(e.hub.Busy(), "; "); !strings.Contains(b, "a check is running") {
		t.Fatalf("busy: %q", b)
	}
	if code, msg := e.tool("self", "lead", "hub_rebuild", map[string]any{}); code != 200 {
		t.Fatalf("lead: %d %s", code, msg)
	}
	never(t, "built while the check ran", 800*time.Millisecond, func() bool { return u.count() > 0 })
	os.Remove(mark)
	wait(t, "the build", func() bool { return u.count() == 1 })
	it, _ := f.Item("T-1")
	d := mergeCardOf(f)
	if d == nil || d.Check == nil || !d.Check.OK || !strings.Contains(d.Check.Output, "checked") || it.CheckStopped || it.Checking {
		t.Fatalf("card %+v, stopped %v, checking %v", d, it.CheckStopped, it.Checking)
	}
}

// Step 1: auto mode sets nothing while a check runs, and once it is over a
// quiet hub updates at once.
func TestNoSelfUpdateWhileACheckRuns(t *testing.T) {
	check, mark := holdCheck(t)
	u := &fakeUpdater{state: "restarting", head: "abc"}
	e, _ := startAuto(t, u, toCard...)
	f := mergeCard(t, e, check)
	os.WriteFile(mark, nil, 0o644)
	e.do("POST", "/api/f/other/items/T-1/check", e.origin(), nil, nil)
	wait(t, "the check running", func() bool { return f.ChecksRunning() == 1 })
	u.set(func(u *fakeUpdater) { u.newer = 1 })
	setAuto(t, e, "self", true)
	if !e.hub.MergeWaiting() || e.hub.Quiet() {
		t.Fatal("a running check leaves the hub quiet")
	}
	never(t, "a self-update set while a check runs", 500*time.Millisecond, func() bool { return e.srv.pendingRebuild() != nil || u.count() > 0 })
	os.Remove(mark)
	wait(t, "the self-update", func() bool { return u.count() == 1 })
	if d := mergeCardOf(f); d == nil || d.Check == nil || !d.Check.OK {
		t.Fatalf("card %+v", d)
	}
}

// Step 3: after a self-update the new server writes one line in the team's
// activity and gives the Lead no turn; a Lead's rebuild still tells it.
func TestASelfUpdateIsOneLineAndNoLeadTurn(t *testing.T) {
	u := &fakeUpdater{state: "restarting", newer: 3, head: "abc"}
	e, _ := startAuto(t, u)
	setAuto(t, e, "self", true)
	wait(t, "the self-update", func() bool { return u.count() == 1 })
	e.hub.AfterRestart("0123456789abcdef")
	want := "rig-roll updated itself: 3 new commits, now at 0123456."
	if got := e.hub.RebuildNote(); got != want {
		t.Fatalf("note %q", got)
	}
	f := e.hub.Factory("self")
	ev := f.Since(0)
	found := false
	for _, x := range ev {
		if x.Kind == "note" && x.Text == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("no activity line: %+v", ev)
	}
	if q := len(f.Summary().LeadQueue); q != 0 {
		t.Fatalf("the Lead got %d turns", q)
	}
	time.Sleep(300 * time.Millisecond)
	if b, _ := os.ReadFile(e.log); strings.Contains(string(b), "updated itself") {
		t.Fatal("the Lead's Pi got the line")
	}
	// One commit says so.
	e.hub.SaveSelfNote("self", 1)
	e.hub.AfterRestart("fedcba9876")
	if got := e.hub.RebuildNote(); got != "rig-roll updated itself: 1 new commit, now at fedcba9." {
		t.Fatalf("note %q", got)
	}
}

// A failed self-update tells the Lead once, and the same head is not built
// again; a new head is.
func TestAFailedSelfUpdateIsToldOnceAndNotTriedAgain(t *testing.T) {
	u := &fakeUpdater{state: "building", newer: 2, head: "bad-head"}
	e, c := startAuto(t, u)
	setAuto(t, e, "self", true)
	wait(t, "the build", func() bool { return u.count() == 1 })
	u.set(func(u *fakeUpdater) { u.now, u.output = "failed", "main.go:3: syntax error" })
	told := func() int {
		b, _ := os.ReadFile(e.log)
		return strings.Count(string(b), "Auto mode's update of rig-roll failed")
	}
	wait(t, "the Lead was told", func() bool { return told() > 0 })
	if b, _ := os.ReadFile(e.log); !strings.Contains(string(b), "syntax error") {
		t.Fatal("no build output")
	}
	u.set(func(u *fakeUpdater) { u.now = "" }) // idle again, same head
	never(t, "the same head built again", 500*time.Millisecond, func() bool { return u.count() > 1 || e.srv.pendingRebuild() != nil })
	if n := told(); n != 1 {
		t.Fatalf("told %d times", n)
	}
	// A new head: one more try (the hub is quiet, so the gap does not hold).
	c.add(time.Minute)
	u.set(func(u *fakeUpdater) { u.head, u.state = "fixed-head", "restarting" })
	wait(t, "a build of the new head", func() bool { return u.count() == 2 })
}

// While a self-update waits, the page's sign names auto mode where it
// names a Lead.
func TestTheSignSaysAutoModeSetTheRebuild(t *testing.T) {
	u := &fakeUpdater{state: "restarting", newer: 2, head: "abc"}
	e, _ := startAuto(t, u, pitest.Rule{Match: "slow", Reply: "ok", DelayMs: 1500})
	e.hub.Factory("other").SayWith("builder", "slow", "", nil, false)
	wait(t, "busy", func() bool { return len(e.hub.Busy()) > 0 })
	setAuto(t, e, "self", true)
	wait(t, "the self-update set", func() bool { return e.srv.pendingRebuild() != nil })
	_, b := e.do("GET", "/api/app", "", nil, nil)
	var a AppStatus
	json.Unmarshal(b, &a)
	if !a.Pending || a.PendingBy != "auto mode" || !strings.HasPrefix(a.Waits, "Rebuild ") {
		t.Fatalf("app: %s", b)
	}
	if !strings.Contains(string(page), "', set by ' + (a.pendingBy || 'a Lead') + '.") {
		t.Fatal("the sign no longer says who set the rebuild")
	}
	// Auto mode switched off: the waiting self-update goes, and the drain.
	setAuto(t, e, "self", false)
	wait(t, "the self-update dropped", func() bool { return e.srv.pendingRebuild() == nil && !e.hub.Draining() })
	never(t, "built after auto mode went off", 300*time.Millisecond, func() bool { return u.count() > 0 })
}

// A self-update holds the teams for SelfUpdateWait at most. A stage that
// runs on keeps its turn: the rebuild gives way, the line goes on, and
// auto mode sets the next one SelfUpdateGap later.
func TestASelfUpdateGivesWayToAStageThatRunsOn(t *testing.T) {
	u := &fakeUpdater{newer: 1, head: "first-merge"}
	e, c := startAuto(t, u, pitest.Rule{Match: "slow", Reply: "ok", DelayMs: 5000})
	e.hub.Factory("other").SayWith("builder", "slow", "", nil, false)
	wait(t, "busy", func() bool { return len(e.hub.Busy()) > 0 })
	setAuto(t, e, "self", true)
	wait(t, "the self-update set", func() bool { return e.srv.pendingRebuild() != nil && e.hub.Draining() })

	c.add(SelfUpdateWait - time.Second)
	never(t, "the rebuild gave way before its time", 300*time.Millisecond, func() bool { return e.srv.pendingRebuild() == nil })
	c.add(time.Second)
	wait(t, "the rebuild to give way", func() bool { return e.srv.pendingRebuild() == nil && !e.hub.Draining() })
	if u.count() != 0 {
		t.Fatal("it built instead of giving way")
	}
	// One line in the team's activity says so, and the Lead gets no turn.
	self := e.hub.Factory("self")
	want := "rig-roll put off its own update after waiting 10 minutes: Other: Builder-1 is working. It tries again in 30 minutes, or sooner once every team is quiet."
	var notes []string
	for _, x := range self.Since(0) {
		if x.Kind == "note" {
			notes = append(notes, x.Text)
		}
	}
	if len(notes) != 1 || notes[0] != want {
		t.Fatalf("the activity's notes: %q", notes)
	}
	if q := len(self.Summary().LeadQueue); q != 0 {
		t.Fatalf("the Lead got %d turns", q)
	}

	// The gap to the next one counts from here.
	c.add(SelfUpdateGap - time.Minute)
	never(t, "a self-update was set again inside the gap", 300*time.Millisecond, func() bool { return e.srv.pendingRebuild() != nil })
	if len(e.hub.Busy()) == 0 {
		t.Fatal("the stage ended, so the test showed nothing about the gap")
	}
	c.add(time.Minute)
	wait(t, "the next self-update", func() bool { return e.srv.pendingRebuild() != nil })
}

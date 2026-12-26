package web

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// A restart that waits for a running check or merge holds no member until
// that has ended (T-340).

// three is a member's turn of three commands: the first two run until their
// gates open.
type three struct {
	g1, g2     pitest.Gate
	m1, m2, m3 string // the marks
}

// checkRunsOn is a team with a check of T-1 that runs until end is called,
// and Reviewer at work in the first of three commands.
func checkRunsOn(t *testing.T, limit time.Duration) (r *restartEnv, f *factory.Factory, c three, end func()) {
	t.Helper()
	d := t.TempDir()
	c = three{pitest.NewGate(t), pitest.NewGate(t), filepath.Join(d, "1"), filepath.Join(d, "2"), filepath.Join(d, "3")}
	rules := append([]pitest.Rule{{Match: "run free", Reply: "ok", Tools: []map[string]any{
		cmd("go test ./free", "free-1", c.g1.File, c.m1),
		cmd("go vet ./free", "free-2", c.g2.File, c.m2),
		cmd("gofmt free", "free-3", "", c.m3),
	}}}, toCard...)
	r = startRestart(t, limit, rules...)
	check, mark := holdCheck(t)
	f = mergeCard(t, r.env, check)
	wait(t, "the card's check", func() bool { d := mergeCardOf(f); return d != nil && d.Check != nil && f.ChecksRunning() == 0 })
	os.WriteFile(mark, nil, 0o644)
	end = func() { os.Remove(mark) }
	t.Cleanup(end)
	r.post("/api/f/other/items/T-1/check", nil)
	wait(t, "the check", func() bool { return f.ChecksRunning() == 1 })
	r.post("/api/f/other/say", map[string]any{"member": "reviewer", "text": "run free"})
	wait(t, "the command", func() bool { return r.atWork("./free") && c.g1.Reached() })
	return r, f, c, end
}

func reviewer(f *factory.Factory) factory.MemberInfo {
	ms := f.Members()
	return ms[slices.IndexFunc(ms, func(m factory.MemberInfo) bool { return m.Name == "reviewer" })]
}

func TestAMemberStartsACommandWhileARestartWaitsForACheck(t *testing.T) {
	r, f, c, end := checkRunsOn(t, time.Minute)
	r.post("/api/app/rebuild", nil)
	wait(t, "the wait", func() bool { return r.u.State() == "waiting" && f.Draining() })
	c.g1.Open()
	wait(t, "a new command during the check", func() bool { return runs(c.m1) == 1 && c.g2.Reached() })
	if f.HoldsMembers() || len(reviewer(f).Held) != 0 {
		t.Fatal("members held while the check runs")
	}
	end()
	wait(t, "the hold", f.HoldsMembers)
	never(t, "restarted in the middle of a command", 400*time.Millisecond, func() bool { return r.u.State() != "waiting" })
	c.g2.Open()
	const says = "Waits for rig-roll's restart, goes on by itself"
	wait(t, "the member to show the hold", func() bool { return len(reviewer(f).Held) == 1 })
	if m := reviewer(f); m.StatusText != says || m.Copies[0].StatusText != says || m.Held[0] != m.Copies[0].Name {
		t.Fatalf("held %q, status %q and %q", m.Held, m.StatusText, m.Copies[0].StatusText)
	}
	wait(t, "the restart", func() bool { return r.u.State() == "restarting" })
	if runs(c.m2) != 1 || runs(c.m3) != 0 {
		t.Fatalf("second ran %d times, third %d", runs(c.m2), runs(c.m3))
	}
}

func TestCancelBeforeTheHoldCutsNothing(t *testing.T) {
	r, f, c, end := checkRunsOn(t, time.Minute)
	r.post("/api/app/rebuild", nil)
	wait(t, "the wait", func() bool { return r.u.State() == "waiting" && f.Draining() })
	r.post("/api/app/rebuild/cancel", nil)
	wait(t, "idle", func() bool { return r.u.State() == "idle" && !f.Draining() })
	if f.ChecksRunning() != 1 || !r.atWork("./free") {
		t.Fatal("something was cut")
	}
	c.g1.Open()
	c.g2.Open()
	wait(t, "the member to go on", func() bool { return runs(c.m3) == 1 })
	end()
}

// Restart now and the limit end the wait while the check still runs, and
// name the check and the member's command as cut.
func TestRestartNowAndTheLimitBeforeTheHoldNameWhatTheyCut(t *testing.T) {
	for _, how := range []string{"now", "limit"} {
		t.Run(how, func(t *testing.T) {
			limit := time.Minute
			if how == "limit" {
				limit = time.Second
			}
			r, f, _, _ := checkRunsOn(t, limit)
			r.post("/api/app/rebuild", nil)
			wait(t, "the wait", func() bool { return f.Draining() })
			if how == "now" {
				r.post("/api/app/rebuild/now", nil)
			}
			r.restart()
			note := r.hub.RebuildNote()
			for _, want := range []string{"Other: Reviewer-1 runs go test ./free", "1 check is running"} {
				if !strings.Contains(note, want) {
					t.Errorf("note lacks %q: %q", want, note)
				}
			}
		})
	}
}

// A merge under way outlasts the limit and Restart now. Past the limit the
// members are held all the same.
func TestARestartNeverCutsAMerge(t *testing.T) {
	gate := pitest.NewGate(t)
	rules := append([]pitest.Rule{{Match: "run free", Reply: "ok", Tools: []map[string]any{
		cmd("go test ./free", "free-1", gate.File, filepath.Join(t.TempDir(), "1")),
	}}}, toCard...)
	r := startRestart(t, 1500*time.Millisecond, rules...)
	f := mergeCard(t, r.env, "echo checked")
	wait(t, "the card's check", func() bool { d := mergeCardOf(f); return d != nil && d.Check != nil && f.ChecksRunning() == 0 })
	check, mark := holdCheck(t)
	os.WriteFile(mark, nil, 0o644)
	t.Cleanup(func() { os.Remove(mark) })
	hook := filepath.Join(r.dir, ".git", "hooks", "pre-merge-commit")
	os.MkdirAll(filepath.Dir(hook), 0o755)
	if err := os.WriteFile(hook, []byte("#!/bin/sh\n"+check+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.post("/api/f/other/say", map[string]any{"member": "reviewer", "text": "run free"})
	wait(t, "the command", func() bool { return r.atWork("./free") && gate.Reached() })
	r.post("/api/f/other/decisions/"+mergeCardOf(f).ID, map[string]any{"answer": "yes"})
	wait(t, "the merge", func() bool { return r.atWork("is merging") })
	r.post("/api/app/rebuild", nil)
	wait(t, "the wait", f.Draining)
	if f.HoldsMembers() {
		t.Fatal("members held while the merge runs")
	}
	wait(t, "the hold at the limit", f.HoldsMembers)
	never(t, "restarted during a merge", 500*time.Millisecond, func() bool { return r.u.State() != "waiting" })
	r.post("/api/app/rebuild/now", nil)
	never(t, "Restart now cut a merge", 500*time.Millisecond, func() bool { return r.u.State() != "waiting" })
	os.Remove(mark)
	wait(t, "the restart", func() bool { return r.u.State() == "restarting" })
	wait(t, "the merge to end", func() bool { it, _ := f.Item("T-1"); return it.State == "done" })
}

// A held copy's chat says why it stands still, on its call and in place of
// "is working".
func TestThePageSaysAHeldMemberWaitsForTheRestart(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "isHeld") + fn(t, src, "liveLine") + fn(t, src, "feedEntry") + `
const mem = { name: 'builder', held: ['builder-1'], copies: [{ name: 'builder-1', status: 'working' }, { name: 'builder-2', status: 'working' }] };
const row = (copy, done) => text(feedEntry({ k: 'tool', tool: 'bash', text: 'go test', copy, done }, {}, !done && isHeld(mem, copy)));
const line = (cp) => { const n = liveLine(mem, cp, 'Builder'); return text(n) + (n.props.class === 'live' ? ' (live)' : ''); };
console.log([row('builder-1'), row('builder-2'), row('builder-1', true), line(mem.copies[0]), line(mem.copies[1]), line(null)].join('\n'));
mem.held.push('builder-2');
console.log(line(null));
`
	got := strings.Split(strings.TrimSpace(node(t, js)), "\n")
	const call, says = "Waits for rig-roll's restart, goes on by itself", " waits for rig-roll's restart and goes on by itself"
	ok := len(got) == 7 && strings.Contains(got[0], call) && !strings.Contains(got[0], "…") &&
		strings.Contains(got[1], "…") && !strings.Contains(got[1], call) && !strings.Contains(got[2], call) &&
		got[3] == "Builder"+says && got[4] == "Builder is working (live)" && got[5] == "Builder is working (live)" && got[6] == "Builder"+says
	if !ok {
		t.Fatalf("got:\n%s", strings.Join(got, "\n"))
	}
}

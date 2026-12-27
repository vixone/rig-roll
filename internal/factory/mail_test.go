package factory

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// Messages to members over a stop of the hub and of a member's Pi (mail.go).
// What arrived is counted from the session files alone.

const mailGoOnWords = "Go on where you were"

var mailCopies = []string{"builder-1", "builder-2"}

func mailTeam(t *testing.T) (dir, gate string) {
	t.Helper()
	dir = project(t, reviewed, "analyst:spec", "builder:implement:2:2", "reviewer:review")
	gate = filepath.Join(t.TempDir(), "gate")
	pitest.Use(t, pitest.Rule{Match: "GATE", Until: gate, Reply: "ok"}, pitest.Rule{Reply: "ok"})
	return dir, gate
}

// userLines are the messages in the members' sessions, oldest first.
func userLines(dir string) (lines []string) {
	files, _ := filepath.Glob(filepath.Join(dir, ".rig-roll", "sessions", "*.jsonl"))
	type said struct{ at, text string }
	var all []said
	for _, name := range files {
		b, err := os.Open(name)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(b)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var l struct {
				Timestamp string
				Message   struct {
					Role    string
					Content []struct{ Text string }
				}
			}
			if json.Unmarshal(sc.Bytes(), &l) == nil && l.Message.Role == "user" && len(l.Message.Content) > 0 {
				all = append(all, said{l.Timestamp, l.Message.Content[0].Text})
			}
		}
		b.Close()
	}
	// RFC3339Nano drops trailing zeros, so the times are parsed.
	slices.SortStableFunc(all, func(a, b said) int {
		x, _ := time.Parse(time.RFC3339Nano, a.at)
		y, _ := time.Parse(time.RFC3339Nano, b.at)
		return x.Compare(y)
	})
	for _, s := range all {
		lines = append(lines, s.text)
	}
	return lines
}

// mailSent is what was sent: message n+1 went to to[n].
type mailSent struct{ to []string }

func mailText(n int) string { return fmt.Sprintf("msg-%d.", n) }

func (s *mailSent) send(t *testing.T, f *Factory, copy, more string) {
	t.Helper()
	s.to = append(s.to, copy)
	if _, err := f.Say(copy, strings.TrimSpace(mailText(len(s.to))+" "+more), ""); err != nil {
		t.Fatalf("send to %s: %v", copy, err)
	}
}

func (s *mailSent) count(dir string) (lost, doubled, disordered, goOns int) {
	lines := userLines(dir)
	last := map[string]int{}
	for i, copy := range s.to {
		at, times := -1, 0
		for j, l := range lines {
			if strings.HasPrefix(l, mailText(i+1)) || strings.Contains(l, "\n"+mailText(i+1)) {
				if at < 0 {
					at = j
				}
				times += strings.Count(l, mailText(i+1))
			}
		}
		switch {
		case times == 0:
			lost++
			continue
		case times > 1:
			doubled++
		}
		if at < last[copy] {
			disordered++
		}
		last[copy] = max(last[copy], at)
	}
	for _, l := range lines {
		goOns += strings.Count(l, mailGoOnWords)
	}
	return
}

// mailWarm gives each copy a Pi and a session.
func mailWarm(t *testing.T, f *Factory, dir string, s *mailSent) {
	t.Helper()
	for _, c := range mailCopies {
		s.send(t, f, c, "")
	}
	waitFor(t, "both copies to answer", func() bool {
		lost, _, _, _ := s.count(dir)
		return lost == 0 && !f.Member("builder-1").Busy() && !f.Member("builder-2").Busy()
	})
}

// mailAt leaves messages in one of three states: accepted (the sender has
// the answer, Pi has nothing), queued (in the busy Pi's queue) or working
// (in the session, its turn running). release lets go of what it holds.
func mailAt(t *testing.T, f *Factory, dir, state string, s *mailSent) (release func()) {
	t.Helper()
	release = func() {}
	switch state {
	case "accepted":
		var held []*Member
		for _, c := range mailCopies {
			m := f.Member(c)
			m.idleMu.Lock()
			held = append(held, m)
		}
		release = func() {
			for _, m := range held {
				m.idleMu.Unlock()
			}
		}
		for range 2 {
			for _, c := range mailCopies {
				s.send(t, f, c, "")
			}
		}
	case "queued", "working":
		for _, c := range mailCopies {
			s.send(t, f, c, "GATE")
		}
		waitFor(t, "both turns to run", func() bool {
			lost, _, _, _ := s.count(dir)
			return lost == 0
		})
		if state == "queued" {
			for range 2 {
				for _, c := range mailCopies {
					s.send(t, f, c, "")
				}
			}
		}
	}
	return release
}

// TestMailHelper is the hub a test kills: it leaves messages in a state,
// says so in a file, and waits to be killed.
func TestMailHelper(t *testing.T) {
	dir, state := os.Getenv("MAILHELPER_DIR"), os.Getenv("MAILHELPER_STATE")
	if dir == "" {
		t.Skip("run by TestMailOverAKill")
	}
	f := open(t, dir)
	s := &mailSent{}
	mailWarm(t, f, dir, s)
	mailAt(t, f, dir, state, s)
	b, _ := json.Marshal(s.to)
	os.WriteFile(filepath.Join(dir, "ready.tmp"), b, 0o644)
	os.Rename(filepath.Join(dir, "ready.tmp"), filepath.Join(dir, "ready"))
	time.Sleep(20 * time.Second)
}

func mailKilled(t *testing.T, dir, state string) *mailSent {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestMailHelper$", "-test.v")
	cmd.Env = append(os.Environ(), "MAILHELPER_DIR="+dir, "MAILHELPER_STATE="+state, "RIGROLL_TEST_SHARD=solo", "RIGROLL_TEST_CAP=0")
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	s := &mailSent{}
	ready := filepath.Join(dir, "ready")
	for {
		if b, err := os.ReadFile(ready); err == nil {
			json.Unmarshal(b, &s.to)
			break
		}
		select {
		case err := <-ended:
			t.Fatalf("the helper ended: %v\n%s", err, out.String())
		case <-time.After(20 * time.Millisecond):
		}
	}
	cmd.Process.Kill()
	<-ended
	// Its Pis see their input close and end within a second.
	time.Sleep(1500 * time.Millisecond)
	return s
}

// One test for each way of stopping, so that each stays short.
func TestMailOverARestart(t *testing.T) { mailOverStops(t, "restart") }
func TestMailOverAKill(t *testing.T)    { mailOverStops(t, "kill") }
func TestMailOverAPiAlone(t *testing.T) { mailOverStops(t, "pi") }

func mailOverStops(t *testing.T, how string) {
	for _, state := range []string{"accepted", "queued", "working"} {
		t.Run(state, func(t *testing.T) {
			dir, gate := mailTeam(t)
			var f *Factory
			var s *mailSent
			openGate := func() { os.WriteFile(gate+".open", nil, 0o644) }
			switch how {
			case "kill":
				s = mailKilled(t, dir, state)
				openGate()
				f = open(t, dir)
			default:
				s = &mailSent{}
				f = open(t, dir)
				mailWarm(t, f, dir, s)
				release := mailAt(t, f, dir, state, s)
				if how == "restart" {
					f.Close()
					release()
					openGate()
					f = open(t, dir)
					break
				}
				for _, c := range mailCopies {
					if p := f.Member(c).running(); p != nil {
						p.Stop(10 * time.Second)
					}
				}
				openGate()
				release()
			}
			// Newer ones, while the older may still wait.
			for _, c := range mailCopies {
				s.send(t, f, c, "")
			}
			goOns := 0
			if state != "accepted" { // a turn was running: it was cut
				goOns = len(mailCopies)
			}
			for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
				if lost, _, _, n := s.count(dir); lost == 0 && n >= goOns {
					break
				}
			}
			time.Sleep(600 * time.Millisecond) // for a second copy of anything to show
			lost, doubled, disordered, n := s.count(dir)
			t.Logf("TABLE %s %s: sent %d lost %d doubled %d out of order %d go-on %d", how, state, len(s.to), lost, doubled, disordered, n)
			if lost+doubled+disordered != 0 {
				t.Errorf("lost %d, doubled %d, out of order %d of %d:\n%q", lost, doubled, disordered, len(s.to), userLines(dir))
			}
			if n != goOns {
				t.Errorf("go on said %d times, want %d:\n%q", n, goOns, userLines(dir))
			}
		})
	}
}

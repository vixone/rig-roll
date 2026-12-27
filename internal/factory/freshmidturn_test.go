package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

// Fresh start and Compact while a member works, and at the limit for a Lead
// that works a stage itself (asked.go, midstage.go).

const (
	freshWords   = "you are in a fresh session now"
	compactWords = "to summarise your older messages"
	noteWords    = "Write a handover note for yourself"
)

var soloStage = strings.Replace(buildOnly, "worker: builder", "worker: lead", 1)

// stepRule is a turn that sits in a tool call until the gate opens.
func stepRule(match string, g pitest.Gate) pitest.Rule {
	return pitest.Rule{Match: match, Reply: "An answer from before the note.",
		Tools: []map[string]any{{"name": "bash", "args": map[string]any{"command": "sleep"}, "until": g.File}}}
}

// sentAs are the commands of a type whose line holds words, as "session line".
func sentAs(log, typ, words string) []string {
	b, _ := os.ReadFile(log)
	var out []string
	for l := range strings.SplitSeq(string(b), "\n") {
		if strings.Contains(l, `"type":"`+typ+`"`) && strings.Contains(l, words) {
			out = append(out, l)
		}
	}
	return out
}

func on(lines []string, session string) bool {
	return len(lines) == 1 && strings.HasPrefix(lines[0], session+" ")
}

// lineAt is the session in use now on the line with this root.
func lineAt(f *Factory, key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.st.Sessions[key]; s != nil {
		return s.ID
	}
	return ""
}

// inTool waits until the member is in a tool call.
func inTool(t *testing.T, f *Factory, name string) {
	t.Helper()
	waitFor(t, "the step under way", func() bool {
		m := f.Member(name)
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.calls) > 0
	})
}

// steered waits until the member's Pi has the request to stop: it is sent in
// the background, and the step must not end before it.
func steered(t *testing.T, log string) {
	t.Helper()
	waitFor(t, "the steer", func() bool { return len(sentAs(log, "steer", midStageMark)) > 0 })
}

func inNote(t *testing.T, f *Factory, name string) {
	t.Helper()
	waitFor(t, "the note's turn", func() bool {
		m := f.Member(name)
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.midNote
	})
}

func handedOver(t *testing.T, f *Factory, words string) {
	t.Helper()
	waitFor(t, "the hand-over", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		it := f.items["T-1"]
		return it != nil && it.Run != nil && strings.Contains(it.Run.Handover, words)
	})
}

// settled waits until the member is done with its turns and what follows them.
func settled(t *testing.T, f *Factory, name string) {
	t.Helper()
	waitFor(t, "the member to be idle", func() bool {
		m := f.Member(name)
		if m.Busy() || f.Asked(name) != "" || !m.askMu.TryLock() {
			return false
		}
		m.askMu.Unlock()
		return true
	})
}

func itemText(t *testing.T, f *Factory, id string) string {
	t.Helper()
	b, _ := json.Marshal(item(t, f, id))
	return string(b)
}

func noErrors(t *testing.T, f *Factory) {
	t.Helper()
	for _, e := range f.Since(0) {
		if e.Kind == "error" {
			t.Fatalf("an error: %s", e.Text)
		}
	}
}

func TestALeadThatWorksAStageGoesOnInAFreshSession(t *testing.T) {
	dir := project(t, soloStage)
	g := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: freshWords, Reply: "Built all of it."},
		pitest.Rule{Match: midStageMark, Reply: "NOTE: half of it is built."},
		pitest.Rule{Match: `Stage "build"`, Reply: "An answer from before the note.", Context: defaultHandoverAt + 1, Until: g.File})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	steered(t, log)
	g.Open()
	handedOver(t, f, "Built all of it.")
	settled(t, f, "lead")
	if got := sentAs(log, "steer", midStageMark); !on(got, "test-lead") {
		t.Fatalf("notes asked for: %v", got)
	}
	if got := sentAs(log, "prompt", freshWords); !on(got, "test-lead.1") || !strings.Contains(got[0], `Stage \"build\"`) {
		t.Fatalf("the request again: %v", got)
	}
	if got := itemText(t, f, "T-1"); strings.Contains(got, "NOTE:") {
		t.Fatalf("the note is in the task: %s", got)
	}
	noErrors(t, f)
}

func TestFreshStartPressedInAStageGoesOnInAFreshSession(t *testing.T) {
	for name, c := range map[string]struct {
		blueprint, member string
		workers           []string
	}{
		"a member":            {buildOnly, "builder", []string{"builder:implement"}},
		"a Lead on its stage": {soloStage, "lead", nil},
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, c.blueprint, c.workers...)
			g := pitest.NewGate(t)
			log := pitest.Use(t,
				pitest.Rule{Match: freshWords, Reply: "Built all of it."},
				pitest.Rule{Match: midStageMark, Reply: "NOTE: half of it is built."},
				stepRule(`Stage "build"`, g))
			f := open(t, dir)
			f.Say("lead", "Make alpha", "")
			inTool(t, f, c.member)
			for range 2 {
				if err := f.FreshStart(c.member); err != nil {
					t.Fatal(err)
				}
			}
			if f.Asked(c.member) != "fresh" {
				t.Fatalf("asked %q", f.Asked(c.member))
			}
			for _, m := range f.Members() {
				if m.Name == c.member && (m.Asked != "fresh" || m.Copies[0].Asked != "fresh") {
					t.Fatalf("the page is told %q and %q", m.Asked, m.Copies[0].Asked)
				}
			}
			if err := f.Compact(c.member, ""); err == nil {
				t.Fatal("compacting was asked for on top of a fresh start")
			}
			steered(t, log)
			g.Open()
			handedOver(t, f, "Built all of it.")
			settled(t, f, c.member)
			if got := sentAs(log, "steer", midStageMark); len(got) != 1 {
				t.Fatalf("steers: %v", got)
			}
			if got := sentAs(log, "prompt", freshWords); len(got) != 1 || !strings.Contains(got[0], ".1 ") {
				t.Fatalf("the request again: %v", got)
			}
			if got := sentAs(log, "prompt", noteWords); len(got) != 0 {
				t.Fatalf("a second note: %v", got)
			}
			noErrors(t, f)
		})
	}
}

func TestCompactPressedInAStageGoesOnAfterIt(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	g := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: compactWords, Reply: "Built all of it."},
		pitest.Rule{Match: midStageMark, Reply: "OK"},
		stepRule(`Stage "build"`, g))
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	inTool(t, f, "builder")
	f.Compact("builder", "keep the names")
	// A second press does nothing: the first words stay.
	f.Compact("builder", "")
	if f.Asked("builder") != "compact" {
		t.Fatalf("asked %q", f.Asked("builder"))
	}
	if got := sentAs(log, "compact", ""); len(got) != 0 {
		t.Fatalf("compacted in the turn: %v", got)
	}
	steered(t, log)
	g.Open()
	handedOver(t, f, "Built all of it.")
	settled(t, f, "builder")
	if got := sentAs(log, "compact", "keep the names"); !on(got, "test-builder-T-1") {
		t.Fatalf("compact: %v", got)
	}
	if got := sentAs(log, "prompt", compactWords); !on(got, "test-builder-T-1") || !strings.Contains(got[0], `Stage \"build\"`) {
		t.Fatalf("the request again: %v", got)
	}
	noErrors(t, f)
}

// The owner's own words: a Lead's turn in its queue, and a turn in a
// member's chat that nothing waits for.
func TestPressedInATurnThatIsNoStage(t *testing.T) {
	for name, c := range map[string]struct{ member, press, again string }{
		"the Lead, fresh":   {"lead", "fresh", freshWords},
		"a member, fresh":   {"builder", "fresh", freshWords},
		"a member, compact": {"builder", "compact", compactWords},
		"the Lead, compact": {"lead", "compact", compactWords},
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, buildOnly, "builder:implement")
			g := pitest.NewGate(t)
			log := pitest.Use(t,
				pitest.Rule{Match: c.again, Reply: "All said."},
				pitest.Rule{Match: midStageMark, Reply: "NOTE: half said."},
				stepRule("long words", g))
			f := open(t, dir)
			if _, err := f.Say(c.member, "long words", ""); err != nil {
				t.Fatal(err)
			}
			inTool(t, f, c.member)
			var err error
			if c.press == "fresh" {
				err = f.FreshStart(c.member)
			} else {
				err = f.Compact(c.member, "")
			}
			if err != nil || f.Asked(c.member) != c.press {
				t.Fatalf("%v, asked %q", err, f.Asked(c.member))
			}
			steered(t, log)
			g.Open()
			waitFor(t, "the answer", func() bool {
				for _, e := range f.Since(0) {
					if e.Kind == "text" && e.Text == "All said." {
						return true
					}
				}
				return false
			})
			settled(t, f, c.member)
			if got := sentAs(log, "prompt", c.again); len(got) != 1 || !strings.Contains(got[0], "long words") {
				t.Fatalf("the request again: %v", got)
			}
			noErrors(t, f)
		})
	}
}

// A turn that is writing its answer is not stopped: what was asked follows
// it, and nothing is sent again.
func TestPressedDuringTheFinalAnswer(t *testing.T) {
	for _, press := range []string{"fresh", "compact"} {
		t.Run(press, func(t *testing.T) {
			dir := project(t, buildOnly, "builder:implement")
			g := pitest.NewGate(t)
			log := pitest.Use(t,
				pitest.Rule{Match: noteWords, Reply: "NOTE: all built."},
				pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: g.File})
			f := open(t, dir)
			f.Say("lead", "Make alpha", "")
			waitFor(t, "the stage", func() bool { return len(sentAs(log, "prompt", `Stage \"build\"`)) == 1 })
			if press == "fresh" {
				f.FreshStart("builder")
			} else {
				f.Compact("builder", "")
			}
			g.Open()
			handedOver(t, f, "Built it.")
			waitFor(t, "what was asked", func() bool {
				if press == "fresh" {
					return lineAt(f, "test-builder-T-1") == "test-builder-T-1.1"
				}
				return len(sentAs(log, "compact", "")) == 1
			})
			settled(t, f, "builder")
			if got := sentAs(log, "steer", midStageMark); len(got) != 0 {
				t.Fatalf("steered onto a final answer: %v", got)
			}
			if got := sentAs(log, "prompt", `Stage \"build\"`); len(got) != 1 {
				t.Fatalf("the stage ran %d times", len(got))
			}
			noErrors(t, f)
		})
	}
}

func TestStopBeforeTheNoteStillStartsFreshAndRunsNothingAgain(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	g := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: noteWords, Reply: "NOTE: half built."},
		stepRule(`Stage "build"`, g))
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	inTool(t, f, "builder")
	f.FreshStart("builder")
	f.Stop("builder")
	waitFor(t, "the fresh session", func() bool { return lineAt(f, "test-builder-T-1") == "test-builder-T-1.1" })
	settled(t, f, "builder")
	if got := sentAs(log, "prompt", `Stage \"build\"`); len(got) != 1 {
		t.Fatalf("the stage ran %d times", len(got))
	}
}

func TestStopDuringTheNoteKeepsTheSession(t *testing.T) {
	for _, member := range []string{"builder", "chat"} {
		t.Run(member, func(t *testing.T) {
			dir := project(t, buildOnly, "builder:implement")
			g, note := pitest.NewGate(t), pitest.NewGate(t)
			log := pitest.Use(t,
				pitest.Rule{Match: midStageMark, Reply: "NOTE: half.", Until: note.File},
				stepRule("long words", g),
				stepRule(`Stage "build"`, g))
			f := open(t, dir)
			if member == "chat" {
				f.Say("builder", "long words", "")
			} else {
				f.Say("lead", "Make alpha", "")
			}
			inTool(t, f, "builder")
			f.FreshStart("builder")
			steered(t, log)
			g.Open()
			inNote(t, f, "builder")
			f.Stop("builder")
			settled(t, f, "builder")
			for _, key := range []string{"test-builder", "test-builder-T-1"} {
				if s := lineAt(f, key); strings.HasSuffix(s, ".1") {
					t.Fatalf("on %s", s)
				}
			}
			if !hasNote(f, "builder", "so the session was kept") {
				t.Fatal("the chat does not say the request was dropped")
			}
			if got := sentAs(log, "prompt", freshWords); len(got) != 0 {
				t.Fatalf("it went on: %v", got)
			}
		})
	}
}

// A press survives a restart, during the step and during the note: the fresh
// session comes before the stage runs again, and it runs once more only.
func TestARestartAfterThePressStartsFreshBeforeTheStageGoesOn(t *testing.T) {
	for _, when := range []string{"before the note", "during the note"} {
		t.Run(when, func(t *testing.T) {
			dir := project(t, soloStage)
			g, note := pitest.NewGate(t), pitest.NewGate(t)
			log := pitest.Use(t,
				pitest.Rule{Match: midStageMark, Reply: "NOTE: half.", Until: note.File},
				stepRule(`Stage "build"`, g))
			f := open(t, dir)
			f.Say("lead", "Make alpha", "")
			inTool(t, f, "lead")
			f.FreshStart("lead")
			if when == "during the note" {
				steered(t, log)
				g.Open()
				inNote(t, f, "lead")
			}
			f.Close()
			log = pitest.Use(t,
				pitest.Rule{Match: noteWords, Reply: "NOTE: half built."},
				pitest.Rule{Match: `Stage "build"`, Reply: "Built the rest."})
			f = open(t, dir)
			handedOver(t, f, "Built the rest.")
			settled(t, f, "lead")
			if got := sentAs(log, "prompt", noteWords); !on(got, "test-lead") {
				t.Fatalf("the note: %v", got)
			}
			if got := sentAs(log, "prompt", `Stage \"build\"`); !on(got, "test-lead.1") {
				t.Fatalf("the stage: %v", got)
			}
		})
	}
}

func TestASessionOverTheLimitStartsFreshBeforeItsNextTurnAfterARestart(t *testing.T) {
	for _, member := range []string{"lead", "builder"} {
		t.Run(member, func(t *testing.T) {
			dir := project(t, buildOnly, "builder:implement")
			log := pitest.Use(t, pitest.Rule{Match: noteWords, Reply: "NOTE: so far."})
			f := open(t, dir)
			setHandover(t, f, 100000)
			if _, err := f.Say(member, "hello", ""); err != nil {
				t.Fatal(err)
			}
			// The Lead's words open a task, whose brief to the Builder holds
			// them too: look only at what the member itself was given.
			waitFor(t, "the member's turn", func() bool {
				return slices.ContainsFunc(sentAs(log, "prompt", "hello"), func(l string) bool {
					return strings.HasPrefix(l, "test-"+member+" ")
				})
			})
			settled(t, f, member)
			m := f.Member(member)
			f.Close()
			// Set in the file, after the close: a usage reading still on its
			// way would write over it.
			f.mu.Lock()
			m.sess().Tokens = 200000
			err := store.WriteJSON(filepath.Join(f.dir, "state.json"), f.st)
			f.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			log = pitest.Use(t, pitest.Rule{Match: noteWords, Reply: "NOTE: so far."})
			f = open(t, dir)
			if _, err := f.Say(member, "again", ""); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the message", func() bool { return len(sentAs(log, "prompt", "again")) > 0 })
			settled(t, f, member)
			b, _ := os.ReadFile(log)
			all := string(b)
			note, again := strings.Index(all, noteWords), strings.Index(all, "again")
			if note < 0 || again < note {
				t.Fatalf("note at %d, the message at %d", note, again)
			}
			if got := sentAs(log, "prompt", "again"); !strings.HasPrefix(got[0], "test-"+member+".1 ") {
				t.Fatalf("the message: %v", got)
			}
		})
	}
}

// The Lead's team_seat does as the buttons do.
func TestTheLeadsFreshAndCompactOfAWorkingMemberAreKept(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	g := pitest.NewGate(t)
	pitest.Use(t, stepRule("long words", g))
	f := open(t, dir)
	f.Say("builder", "long words", "")
	inTool(t, f, "builder")
	if err := f.CompactBy("builder", ""); err != nil || f.Asked("builder") != "compact" {
		t.Fatalf("%v, asked %q", err, f.Asked("builder"))
	}
	if err := f.FreshStartBy("builder", "it is full"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the fresh start to replace it", func() bool { return f.Asked("builder") == "fresh" })
	g.Open()
	settled(t, f, "builder")
}

// compactGate holds the fake Pi in a compaction until the gate opens.
func compactGate(g pitest.Gate) pitest.Rule { return pitest.Rule{Match: "/compact", Until: g.File} }

// No fresh start while Pi compacts: it is refused and nothing is kept for
// later, on an idle member, after a turn and in the middle of one. Afterwards
// it can be asked for again.
func TestNoFreshStartWhileItCompacts(t *testing.T) {
	for _, when := range []string{"idle", "after the final answer", "in a stage"} {
		t.Run(when, func(t *testing.T) {
			dir := project(t, buildOnly, "builder:implement")
			g, c := pitest.NewGate(t), pitest.NewGate(t)
			step := stepRule(`Stage "build"`, g)
			if when == "after the final answer" {
				step = pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: g.File}
			}
			log := pitest.Use(t,
				compactGate(c),
				pitest.Rule{Match: noteWords, Reply: "NOTE: so far."},
				pitest.Rule{Match: compactWords, Reply: "Built all of it."},
				pitest.Rule{Match: midStageMark, Reply: "OK"},
				step)
			f := open(t, dir)
			key := "test-builder-T-1"
			switch when {
			case "idle":
				key = "test-builder"
				saidIn(t, f, log, "builder", "hello")
				go f.Compact("builder", "")
			case "in a stage":
				f.Say("lead", "Make alpha", "")
				inTool(t, f, "builder")
				f.Compact("builder", "")
				steered(t, log)
				g.Open()
			default:
				f.Say("lead", "Make alpha", "")
				waitFor(t, "the stage", func() bool { return len(sentAs(log, "prompt", `Stage \"build\"`)) == 1 })
				f.Compact("builder", "")
				g.Open()
			}
			waitFor(t, "the compaction", func() bool { return len(sentAs(log, "compact", "")) == 1 })
			compacting := func() bool {
				for _, m := range f.Members() {
					if m.Name == "builder" {
						return m.Compacting && m.Copies[0].Compacting
					}
				}
				return false
			}
			if !compacting() {
				t.Fatal("the page is not told that it compacts")
			}
			if err := f.FreshStart("builder"); !errors.Is(err, errCompacting) {
				t.Fatalf("a fresh start while it compacts: %v", err)
			}
			if f.Asked("builder") == "fresh" {
				t.Fatal("the refused fresh start is kept")
			}
			c.Open()
			waitFor(t, "the compaction's end", func() bool { return !compacting() })
			settled(t, f, "builder")
			noErrors(t, f)
			if got := lineAt(f, key); got != key {
				t.Fatalf("it started fresh: %s", got)
			}
			if when == "idle" {
				if err := f.FreshStart("builder"); err != nil || lineAt(f, key) != key+".1" {
					t.Fatalf("a fresh start afterwards: %v, on %s", err, lineAt(f, key))
				}
			}
		})
	}
}

// Compact, then Fresh start before the turn has stopped: the note is asked
// for between the two halves of the turn.
func TestFreshStartPressedOverACompactInAStage(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("stop %v", stop), func(t *testing.T) {
			dir := project(t, buildOnly, "builder:implement")
			g, ok, note, again := pitest.NewGate(t), pitest.NewGate(t), pitest.NewGate(t), pitest.NewGate(t)
			log := pitest.Use(t,
				pitest.Rule{Match: noteWords, Reply: "NOTE: so far.", Until: note.File},
				stepRule(freshWords, again),
				pitest.Rule{Match: midStageMark, Reply: "OK", Until: ok.File},
				stepRule(`Stage "build"`, g))
			f := open(t, dir)
			f.Say("lead", "Make alpha", "")
			inTool(t, f, "builder")
			f.Compact("builder", "")
			steered(t, log)
			g.Open()
			inNote(t, f, "builder")
			f.FreshStart("builder")
			ok.Open()
			m := f.Member("builder")
			waitFor(t, "the handover note's turn", func() bool {
				m.mu.Lock()
				defer m.mu.Unlock()
				return m.noting && m.busy
			})
			if stop {
				f.Stop("builder")
				settled(t, f, "builder")
				if s := lineAt(f, "test-builder-T-1"); strings.HasSuffix(s, ".1") {
					t.Fatalf("on %s", s)
				}
				if !hasNote(f, "builder", "so the session was kept") {
					t.Fatal("the chat does not say the request was dropped")
				}
			} else {
				note.Open()
				inTool(t, f, "builder")
				m.mu.Lock()
				asking := m.asking
				m.mu.Unlock()
				if !asking {
					t.Fatal("the turn is no longer taken for a request's")
				}
				again.Open()
				settled(t, f, "builder")
			}
			noErrors(t, f)
		})
	}
}

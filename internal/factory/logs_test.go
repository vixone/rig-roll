package factory

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestALogGoesOnInANewFileWhenTheMonthChanges(t *testing.T) {
	dir := t.TempDir()
	w, err := openMonthFile(dir, "builder-1", ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 30, 23, 59, 59, 0, time.UTC)
	w.now = func() time.Time { return at }
	w.Write([]byte("one\n"))
	at = at.Add(time.Second)
	w.Write([]byte("two\n"))
	w.Write([]byte("three\n"))
	w.Close()
	if _, err := w.Write([]byte("late\n")); err == nil {
		t.Error("a closed log was written")
	}
	for month, want := range map[string]string{"2026-11": "one\n", "2026-12": "two\nthree\n"} {
		if b, _ := os.ReadFile(filepath.Join(dir, "builder-1-"+month+".jsonl")); string(b) != want {
			t.Errorf("%s: %q", month, b)
		}
	}
}

// The chat and the moves read on over a change of month, also after a
// restart.
func TestTheChatAndTheMovesReadOnAcrossAMonth(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	for _, e := range []Event{
		{Kind: "text", Member: "builder", Copy: "builder", Text: "in November", At: "2026-11-30T23:59:00Z"},
		{Kind: "text", Member: "builder", Copy: "builder", Text: "in December", At: "2026-12-01T00:01:00Z"},
	} {
		f.emit(e)
	}
	f.mu.Lock()
	f.logMove(mv("2026-11-30T23:59:00Z", "T-7", "old", LaneWaiting))
	f.logMove(mv("2026-12-01T00:01:00Z", "T-7", LaneWaiting, LaneBuilding))
	f.mu.Unlock()
	f.Close()
	logs := filepath.Join(dir, ".rig-roll", "logs")
	for _, p := range []string{"moves-2026-11.jsonl", "moves-2026-12.jsonl", "agents/builder.events-2026-11.jsonl", "agents/builder.events-2026-12.jsonl"} {
		if b, err := os.ReadFile(filepath.Join(logs, p)); err != nil || strings.Count(string(b), "\n") != 1 {
			t.Errorf("%s: %q %v", p, b, err)
		}
	}
	gone(t, filepath.Join(dir, ".rig-roll", "moves.log"))
	gone(t, filepath.Join(dir, ".rig-roll", "agents"))

	f = heldOpen(t, dir)
	var said []string
	for _, e := range f.Since(0) {
		if e.Kind == "text" {
			said = append(said, e.Text)
		}
	}
	if !reflect.DeepEqual(said, []string{"in November", "in December"}) {
		t.Errorf("the chat after a restart: %q", said)
	}
	if ms := f.readMoves(); len(ms) != 2 || ms[0].To != LaneWaiting || ms[1].To != LaneBuilding {
		t.Errorf("moves: %+v", ms)
	}
}

func TestTheNewestEventsAreReadFromAsManyMonthsAsItTakes(t *testing.T) {
	dir := t.TempDir()
	put := func(month string, lines ...string) {
		os.WriteFile(filepath.Join(dir, eventsName("builder", month)), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	}
	put("2026-10", "a", "b")
	put("2026-11", "c", "d")
	put("2026-12", "e")
	os.WriteFile(filepath.Join(dir, "builder2.events-2026-12.jsonl"), []byte("x\n"), 0o644)
	for n, want := range map[int]string{1: "e", 2: "d e", 4: "b c d e", 9: "a b c d e"} {
		var got []string
		for _, l := range tailEvents(dir, "builder", n) {
			got = append(got, string(l))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("last %d: %q, want %q", n, got, want)
		}
	}
}

func TestALogsSeat(t *testing.T) {
	for file, want := range map[string][2]string{ // whose, and not whose
		"builder.events-2026-12.jsonl":   {"builder", "builder2"},
		"builder-2026-12.jsonl":          {"builder", "build"},
		"builder-2-2026-12.jsonl":        {"builder", "builder2"},
		"builder-2-2026-12.stderr.log":   {"builder", "lead"},
		"builder2-1-2026-12.2.jsonl":     {"builder2", "builder"},
		"builder2.events-2026-12.jsonl":  {"builder2", "builder"},
		"qa-lead-2026-12.jsonl":          {"qa-lead", "qa"},
		"qa-lead-1-2026-12.stderr.log":   {"qa-lead", "qa"},
		"lead-helper.events-2026-12.log": {"lead-helper", "lead"},
	} {
		if !isSeatLog(file, want[0]) || isSeatLog(file, want[1]) {
			t.Errorf("%s: seat %q", file, logSeat(file))
		}
	}
}

// No code but the upgrade knows the paths of format 1.
func TestNoReaderOfTheOldLogPathsIsLeft(t *testing.T) {
	for _, pkg := range []string{".", "../web", "../hub", "../testhub", "../builder", "../.."} {
		// retired/<seat>/agents/ keeps a removed seat's logs; it is no log path.
		files, _ := filepath.Glob(filepath.Join(pkg, "*.go"))
		for _, p := range files {
			base := filepath.Base(p)
			if strings.HasSuffix(base, "_test.go") || base == "format.go" || base == "logs.go" {
				continue
			}
			b, _ := os.ReadFile(p)
			b = []byte(strings.ReplaceAll(string(b), `retired, "agents")`, ""))
			for _, old := range []string{`moves.log`, `, "agents")`, `.events.jsonl`} {
				if strings.Contains(string(b), old) {
					t.Errorf("%s still names %s", p, old)
				}
			}
		}
	}
}

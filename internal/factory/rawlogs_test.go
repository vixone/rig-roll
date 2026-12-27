package factory

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRawOutputGoesOnInANewFileWhenTheDayChanges(t *testing.T) {
	for _, ext := range []string{".jsonl", ".stderr.log"} {
		dir := t.TempDir()
		w, err := openDayFile(dir, "builder-1", ext)
		if err != nil {
			t.Fatal(err)
		}
		// 01:00 two hours east of UTC: the day is still the one before.
		at := time.Date(2026, 12, 2, 1, 59, 59, 0, time.FixedZone("east", 2*60*60))
		w.now = func() time.Time { return at }
		w.Write([]byte("one\n"))
		at = at.Add(time.Second)
		w.Write([]byte("two\n"))
		w.Write([]byte("three\n"))
		w.Close()
		if _, err := w.Write([]byte("late\n")); err == nil {
			t.Error("a closed log was written")
		}
		for day, want := range map[string]string{"2026-12-01": "one\n", "2026-12-02": "two\nthree\n"} {
			if b, _ := os.ReadFile(filepath.Join(dir, "builder-1-"+day+ext)); string(b) != want {
				t.Errorf("%s%s: %q", day, ext, b)
			}
		}
	}
}

// I19: a day file goes 7 days after its day ended, a month file from before
// 7 days after its last write; the page's events and the moves stay.
func TestRawOutputIsKeptForSevenDays(t *testing.T) {
	f, _ := team(t)
	day := func(ago int) string { return time.Now().UTC().AddDate(0, 0, -ago).Format("2006-01-02") }
	log := func(n string, ago int) string { return put(t, f, "logs/"+n, "x\n", days(ago)) }
	lost := []string{
		log("agents/builder-1-"+day(8)+".jsonl", 0),
		log("agents/builder-1-"+day(8)+".stderr.log", 0),
		log("agents/builder-1-2026-12.jsonl", 8),
		log("agents/builder-1-2026-12.2.jsonl", 8),
		log("agents/builder-1-2026-12.stderr.log", 8),
	}
	stay := []string{
		log("agents/builder-1-"+day(6)+".jsonl", 30),
		log("agents/builder-1-"+day(6)+".stderr.log", 30),
		log("agents/builder-2-2026-12.jsonl", 6),
		log("agents/builder-2-2026-12.2.stderr.log", 6),
		log("agents/builder.events-2020-01.jsonl", 400),
		log("agents/builder.events-2020-01.2.jsonl", 400),
		log("moves-2020-01.jsonl", 400),
		log("agents/mine.jsonl", 400),
	}
	if got := tidy(t, f); len(got) != len(lost) {
		t.Fatalf("went: %v", got)
	}
	for _, p := range lost {
		gone(t, p)
	}
	there(t, stay...)
	p, _ := f.TidyPlan()
	for _, e := range p.Keep {
		if e.What == "4 raw logs in logs/agents" && e.Size == 8 && e.Why == "raw output is kept for 7 days" {
			return
		}
	}
	t.Fatalf("the plan does not say what raw output stays: %+v", p.Keep)
}

func TestASeatsDayFilesMoveWithItAndComeBack(t *testing.T) {
	dir, f, _ := helperTeam(t)
	agents := agentLogs(f.Dir())
	names := []string{
		"helper-2026-12-23.jsonl", "helper-2026-12-23.stderr.log", "helper-2-2026-12-23.jsonl", "helper-2-2026-12-23.stderr.log",
		"helper-2026-12.jsonl", "helper-2026-12.2.jsonl", "helper-2-2026-12.stderr.log",
	}
	for _, n := range names {
		put(t, f, "logs/agents/"+n, n, 0)
	}
	removeSeat(t, f, "helper")
	for _, n := range names {
		gone(t, filepath.Join(agents, n))
		there(t, filepath.Join(dir, ".rig-roll", "retired", "helper", "agents", n))
	}
	if _, err := f.PutBackSeat("helper", "it is needed"); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if got := read(t, filepath.Join(agents, n)); got != n {
			t.Errorf("%s: %q", n, got)
		}
	}
}

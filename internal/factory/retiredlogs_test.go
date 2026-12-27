package factory

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// A removed seat's raw output goes by the same 7 days; its chat's events and
// logs with old names, which carry no month, stay.
func TestARemovedSeatsRawOutputIsKeptForSevenDays(t *testing.T) {
	f, _ := team(t)
	day := func(ago int) string { return time.Now().UTC().AddDate(0, 0, -ago).Format("2006-01-02") }
	log := func(n string, ago int) string { return put(t, f, "retired/"+n, "x\n", days(ago)) }
	lost := []string{
		log("helper/agents/helper-1-"+day(8)+".jsonl", 0),
		log("helper/agents/helper-1-"+day(8)+".stderr.log", 0),
		log("helper~2/agents/helper-2026-12.2.jsonl", 8),
	}
	stay := []string{
		log("helper/agents/helper-1-"+day(6)+".jsonl", 30),
		log("helper/agents/helper.events-2020-01.jsonl", 400),
		log("helper/agents/helper.jsonl", 400),
		log("helper/agents/helper.stderr.log", 400),
		log("helper/notes-2020-01.jsonl", 400),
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
		if e.What == "1 raw log in retired/helper/agents" && e.Size == 2 && e.Why == "raw output is kept for 7 days" {
			return
		}
	}
	t.Fatalf("the plan does not say what raw output stays: %+v", p.Keep)
}

func TestASeatComesBackWithoutItsRawOutput(t *testing.T) {
	dir, f, _ := helperTeam(t)
	removeSeat(t, f, "helper")
	retired := filepath.Join(dir, ".rig-roll", "retired", "helper")
	old := filepath.Join(retired, "agents", "helper.jsonl")
	os.WriteFile(old, []byte("old\n"), 0o644)
	if err := writeRemoved(retired); err != nil { // as the removal listed it
		t.Fatal(err)
	}
	raw, _ := filepath.Glob(filepath.Join(retired, "agents", "helper-*"))
	if len(raw) == 0 {
		t.Fatal("the seat has no raw output")
	}
	at(t, time.Now().Add(days(9)))
	tidy(t, f)
	for _, p := range raw {
		gone(t, p)
	}
	// Any other listed file that is missing still refuses, and is named alone.
	for _, p := range []string{"notes.json", "agents/" + eventsName("helper", monthOf("")), "agents/helper.jsonl"} {
		os.Rename(filepath.Join(retired, p), filepath.Join(dir, "aside"))
		before := seatFiles(t, dir)
		_, err := f.PutBackSeat("helper", "it is needed")
		if want := "Handy cannot be put back: " + p + " is missing from .rig-roll/retired/helper/. Nothing was moved."; err == nil || err.Error() != want {
			t.Fatalf("got  %v\nwant %s", err, want)
		}
		if !reflect.DeepEqual(seatFiles(t, dir), before) {
			t.Fatal("something was moved")
		}
		os.Rename(filepath.Join(dir, "aside"), filepath.Join(retired, p))
	}
	if _, err := f.PutBackSeat("helper", "it is needed"); err != nil {
		t.Fatal(err)
	}
	if n := chatHas(f, "helper", "Heron it is."); n != 1 {
		t.Errorf("the earlier answer shows %d times", n)
	}
	gone(t, retired)
}

// The tidy-up can take a raw log between the check and the move.
func TestPutBackPassesOverARawLogThatJustWent(t *testing.T) {
	dir := t.TempDir()
	to := filepath.Join(dir, "to")
	notes := filepath.Join(dir, "notes.json")
	os.WriteFile(notes, []byte("[]"), 0o644)
	file := func(n string) seatFile { return seatFile{filepath.Join(dir, n), filepath.Join(to, n)} }
	undo, err := moveSeat([]seatFile{file("notes.json"), file("helper-2026-12-01.jsonl"), file("helper-2026-12-01.stderr.log")})
	if err != nil {
		t.Fatal(err)
	}
	if err := undo(); err != nil {
		t.Fatal(err)
	}
	there(t, notes)
	if _, err := moveSeat([]seatFile{file("notes.json"), file("helper.events-2026-12.jsonl")}); err == nil {
		t.Fatal("a missing events file was passed over")
	}
	there(t, notes)
}

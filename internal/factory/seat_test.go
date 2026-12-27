package factory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
)

// The owner's case: Builder2 pinned at 0, its fold card still open. Remove
// this seat moves it out as the fold does, keeps Builder's highest, closes
// the card, and the next build goes to Builder.
func TestRemoveANearCopySeat(t *testing.T) {
	dir := builder2Team(t)
	log := pitest.Use(t)
	f := open(t, dir)
	card, _ := foldCard(t, f)
	if _, err := f.SetPin("builder2", new(0), "owner", "", false); err != nil {
		t.Fatal(err)
	}
	if b2 := roleInfo(t, f, "builder2"); !b2.Removable || b2.NearOf != "Builder" {
		t.Fatalf("builder2 %+v", b2)
	}
	if b := roleInfo(t, f, "builder"); b.Removable {
		t.Fatal("Builder, which the build stage names, shows as removable")
	}
	out, err := f.RemoveSeat("owner", "builder2", "")
	if err != nil {
		t.Fatal(err)
	}
	if out != "Builder2 is removed. Its files are in .rig-roll/retired/builder2/; its notes were added to Builder's notes." {
		t.Fatalf("result %q", out)
	}
	if f.Member("builder2") != nil {
		t.Fatal("Builder2 is still there")
	}
	retired := filepath.Join(dir, ".rig-roll", "retired", "builder2")
	for _, p := range []string{"worker/worker.md", "notes.json", "state.json"} {
		if _, err := os.Stat(filepath.Join(retired, p)); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	gone(t, filepath.Join(DefDir(dir), "workers", "builder2"))
	gone(t, filepath.Join(dir, ".rig-roll", "notes", "builder2.json"))
	ns := f.Notes("builder")
	if len(ns) != 2 || ns[1].Text != "(from Builder2) Run go vet too." {
		t.Fatalf("notes %+v", ns)
	}
	def, err := ofs.Load(DefDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	if w := def.Workers["builder"]; w.Highest != 1 {
		t.Fatalf("builder's highest %d", w.Highest)
	}
	f.mu.Lock()
	_, inMembers := f.st.Members["builder2"]
	_, inPins := f.st.Pins["builder2"]
	inOrder := slices.Contains(f.st.Order, "builder2")
	fold := f.st.Folds["builder2"]
	logged := false
	for _, e := range f.st.ScaleLog {
		logged = logged || e.Role == "builder2" && e.Text == "You removed Builder2."
	}
	f.mu.Unlock()
	if inMembers || inPins || inOrder || fold != "removed" || !logged {
		t.Fatalf("state: members %v pins %v order %v fold %q logged %v", inMembers, inPins, inOrder, fold, logged)
	}
	c := item(t, f, card.ID)
	if c.State != "done" || pending(c) != nil || c.Blocks[len(c.Blocks)-1].Text != "Builder2 was removed." {
		t.Fatalf("the card %+v", c)
	}
	if len(f.Summary().Waiting) != 0 {
		t.Fatalf("waiting %+v", f.Summary().Waiting)
	}
	gone(t, filepath.Join(dir, ".rig-roll", "logs", "agents", eventsName("builder2", monthOf(""))))

	// A build stage still goes to Builder.
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the build sent to Builder", func() bool {
		got := sentTo(t, log, `Build it.`)
		return len(got) == 1 && got[0] == "test-builder-T-1"
	})

	// Not asked about again after a restart.
	f.Close()
	g := open(t, dir)
	if g.Member("builder2") != nil || len(g.Summary().Waiting) != 0 {
		t.Fatalf("after a restart: waiting %+v", g.Summary().Waiting)
	}
}

// A seat whose fold the owner refused can still be removed.
func TestASeatWithARefusedFoldCanBeRemoved(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	_, d := foldCard(t, f)
	if err := f.Answer(d.ID, "no", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.RemoveSeat("owner", "builder2", ""); err != nil {
		t.Fatal(err)
	}
	if f.Member("builder2") != nil {
		t.Fatal("Builder2 is still there")
	}
}

// An event of a removed seat that comes after its files moved (the scaling
// loop's "Stopped Builder2-1" in the check that failed) goes to the moved
// file and does not make the seat's file in logs/agents/ again. Its month is
// the event's own.
func TestALateEventOfARemovedSeatFollowsItsFiles(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	f.emit(Event{Kind: "note", Member: "builder2", Text: "before the move"})
	if _, err := f.RemoveSeat("owner", "builder2", ""); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.scaleNote("builder2", "after the move")
	f.mu.Unlock()
	f.emit(Event{Kind: "note", Member: "builder2", Text: "the month after", At: "2031-02-01T00:00:01Z"})
	logs := agentLogs(filepath.Join(dir, ".rig-roll"))
	moved := filepath.Join(dir, ".rig-roll", "retired", "builder2", "agents")
	this, next := eventsName("builder2", monthOf("")), eventsName("builder2", "2031-02")
	gone(t, filepath.Join(logs, this))
	gone(t, filepath.Join(logs, next))
	if b := read(t, filepath.Join(moved, this)); !strings.Contains(b, "before the move") || !strings.Contains(b, "after the move") || strings.Contains(b, "the month after") {
		t.Fatalf("the moved file:\n%s", b)
	}
	if b := read(t, filepath.Join(moved, next)); !strings.Contains(b, "the month after") {
		t.Fatalf("the next month's file:\n%s", b)
	}

	// Put back by hand, the seat writes to its own file again.
	if err := os.Rename(filepath.Join(dir, ".rig-roll", "retired", "builder2", "worker"), filepath.Join(DefDir(dir), "workers", "builder2")); err != nil {
		t.Fatal(err)
	}
	if err := f.Reload(); err != nil {
		t.Fatal(err)
	}
	f.emit(Event{Kind: "note", Member: "builder2", Text: "back again"})
	if b, _ := os.ReadFile(filepath.Join(logs, this)); !strings.Contains(string(b), "back again") {
		t.Fatalf("after it was put back: %q", b)
	}
}

// An event that comes after Close writes nothing, as state and items do not.
func TestAnEventAfterCloseIsNotWritten(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	f.emit(Event{Kind: "note", Member: "builder", Text: "while open"})
	f.Close()
	file := filepath.Join(agentLogs(filepath.Join(dir, ".rig-roll")), eventsName("builder", monthOf("")))
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), "while open") {
		t.Fatalf("before Close: %q", b)
	}
	os.Remove(file)
	f.emit(Event{Kind: "note", Member: "builder", Text: "late"})
	gone(t, file)
}

// A seat that is no near-copy keeps its notes in the retired folder.
func TestRemoveASeatThatIsNoNearCopy(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement", "helper:verify")
	pitest.Use(t)
	f := open(t, dir)
	if h := roleInfo(t, f, "helper"); !h.Removable || h.NearOf != "" {
		t.Fatalf("helper %+v", h)
	}
	out, err := f.RemoveSeat("owner", "helper", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out, "its notes are kept there too.") || f.Member("helper") != nil {
		t.Fatalf("%q", out)
	}
}

func TestRemoveSeatIsRefusedWhereTheTeamNeedsIt(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	for role, want := range map[string]string{
		"lead":    "Lead leads the team and cannot be removed.",
		"builder": "Builder is the only seat for the build stage. Give that stage to another seat first, or remove the stage.",
		"nobody":  `There is no member "nobody".`,
	} {
		if _, err := f.RemoveSeat("owner", role, ""); err == nil || err.Error() != want {
			t.Fatalf("%s: %v", role, err)
		}
	}

	f.mu.Lock()
	m := f.role("builder2").copies[0]
	f.busy[m.Copy] = "T-9"
	f.mu.Unlock()
	if _, err := f.RemoveSeat("owner", "builder2", ""); err == nil || err.Error() != "Builder2-1 is working on T-9. Stop that task first, or wait." {
		t.Fatalf("busy: %v", err)
	}
	f.mu.Lock()
	delete(f.busy, m.Copy)
	f.box.Mail = []*mail{{ID: "W-1", To: "builder2", Text: "hi", Phase: mailWaiting}}
	f.countMail()
	f.mu.Unlock()
	if _, err := f.RemoveSeat("owner", "builder2", ""); err == nil || err.Error() != "Builder2 has a message waiting. Let it finish first." {
		t.Fatalf("waiting: %v", err)
	}
	f.mu.Lock()
	f.box.Mail = nil
	f.countMail()
	f.mu.Unlock()

	// The Lead's tool: only the Lead, with a reason, and the same refusals.
	if _, err := f.SeatRemoveTool("builder-1", "builder2", "x"); err == nil || err.Error() != "Only the Lead can remove a seat." {
		t.Fatalf("builder: %v", err)
	}
	if _, err := f.SeatRemoveTool("lead", "builder2", " "); err == nil || !strings.Contains(err.Error(), "Say why") {
		t.Fatalf("no why: %v", err)
	}
	if _, err := f.SeatRemoveTool("lead", "builder", "x"); err == nil || !strings.Contains(err.Error(), "only seat for the build stage") {
		t.Fatalf("builder seat: %v", err)
	}
	if f.Member("builder2") == nil {
		t.Fatal("Builder2 went")
	}
	if _, err := f.SeatRemoveTool("lead", "builder2-1", "the owner asked"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	text := f.st.ScaleLog[len(f.st.ScaleLog)-1].Text
	f.mu.Unlock()
	if text != "The Lead removed Builder2: the owner asked." {
		t.Fatalf("log %q", text)
	}
}

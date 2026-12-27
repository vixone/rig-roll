package factory

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

// helperTeam is a team with a Helper no stage names, with a model, bounds,
// a note and an earlier chat of its own.
func helperTeam(t *testing.T) (string, *Factory, string) {
	t.Helper()
	dir := project(t, buildOnly, "builder:implement", "helper:verify:1:3")
	log := pitest.Use(t, pitest.Rule{Match: "remember the word heron", Reply: "Heron it is."})
	f := open(t, dir)
	model, name := "anthropic/claude-haiku-4-5", "Handy"
	if err := f.PatchMember("helper", MemberPatch{Model: &model, DisplayName: &name}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AddNote("helper", "Use make."); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Say("helper", "remember the word heron", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "Helper's answer", func() bool { return chatHas(f, "helper", "Heron it is.") == 1 })
	waitFor(t, "Helper idle", func() bool { return roleInfo(t, f, "helper").Status == "idle" })
	return dir, f, log
}

func chatHas(f *Factory, member, text string) int {
	n := 0
	for _, e := range f.Since(0) {
		if e.Kind == "text" && e.Member == member && strings.Contains(e.Text, text) {
			n++
		}
	}
	return n
}

func removeSeat(t *testing.T, f *Factory, name string) {
	t.Helper()
	if _, err := f.RemoveSeat("owner", name, ""); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// seatFiles is every file of the team's folder a put back could touch, with
// its text; the Lead's own log is left out, which any note adds to.
func seatFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, d := range []string{"retired", "logs/agents", "notes", "factory"} {
		root := filepath.Join(dir, ".rig-roll", d)
		err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err == nil && !e.IsDir() && !strings.HasPrefix(e.Name(), "lead.") {
				out[p] = read(t, p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestARemovedSeatComesBackAsItWas(t *testing.T) {
	for _, restarted := range []bool{false, true} {
		t.Run(map[bool]string{false: "at once", true: "after a restart"}[restarted], func(t *testing.T) {
			dir, f, log := helperTeam(t)
			blueprint := read(t, filepath.Join(DefDir(dir), "factory.yaml"))
			prompt := read(t, filepath.Join(DefDir(dir), "workers", "helper", "worker.md"))
			notes, was := f.Notes("helper"), roleInfo(t, f, "helper")
			if len(f.RemovedSeats()) != 0 || f.Summary().Removed != nil {
				t.Fatal("a removed seat before any removal")
			}
			removeSeat(t, f, "helper")
			if restarted {
				f.Close()
				f = open(t, dir)
			}
			rs := f.Summary().Removed
			if len(rs) != 1 || rs[0].Folder != "helper" || rs[0].Name != "helper" || rs[0].DisplayName != "Handy" || !strings.HasPrefix(rs[0].At, now()[:4]) {
				t.Fatalf("removed %+v", rs)
			}

			out, err := f.PutBackSeat("helper", "it is needed")
			if err != nil {
				t.Fatal(err)
			}
			if out != "Handy is back in the team as it was. No stage of the blueprint names it, so it gets work only when someone writes to it." {
				t.Fatalf("result %q", out)
			}
			check := func(f *Factory) {
				t.Helper()
				got := roleInfo(t, f, "helper")
				if got.DisplayName != "Handy" || got.Model != was.Model || got.Model != "anthropic/claude-haiku-4-5" || got.Lowest != 1 || got.Highest != 3 || got.Status != "idle" || !got.Removable {
					t.Fatalf("helper %+v", got)
				}
				if !reflect.DeepEqual(f.Notes("helper"), notes) || len(notes) != 1 {
					t.Fatalf("notes %+v", f.Notes("helper"))
				}
				if read(t, filepath.Join(DefDir(dir), "workers", "helper", "worker.md")) != prompt {
					t.Fatal("the prompt changed")
				}
				if read(t, filepath.Join(DefDir(dir), "factory.yaml")) != blueprint {
					t.Fatal("the blueprint changed")
				}
				if n := chatHas(f, "helper", "Heron it is."); n != 1 {
					t.Fatalf("the earlier answer shows %d times", n)
				}
				if f.Summary().Removed != nil {
					t.Fatalf("still listed: %+v", f.Summary().Removed)
				}
			}
			check(f)
			if n := strings.Count(read(t, filepath.Join(agentLogs(filepath.Join(dir, ".rig-roll")), eventsName("helper", monthOf("")))), "Heron it is."); n != 1 {
				t.Fatalf("the log has the earlier answer %d times", n)
			}
			gone(t, filepath.Join(dir, ".rig-roll", "retired", "helper"))
			f.mu.Lock()
			last := f.st.ScaleLog
			f.mu.Unlock()
			said := false
			for _, e := range last {
				said = said || e.Role == "helper" && e.Text == "The Lead put Handy back: it is needed."
			}
			if !said {
				t.Fatalf("scaling log %+v", last)
			}

			// It takes a message, in the session it had.
			if _, err := f.Say("helper", "are you there", ""); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the message at Helper", func() bool { return len(sentTo(t, log, "are you there")) == 1 })
			if a, b := sentTo(t, log, "are you there"), sentTo(t, log, "word heron"); a[0] != b[0] {
				t.Fatalf("sessions %v and %v", a, b)
			}
			waitFor(t, "Helper idle", func() bool { return roleInfo(t, f, "helper").Status == "idle" })
			f.Close()
			check(open(t, dir))
		})
	}
}

// The notes of a near-copy joined its original's: they stay there, and a
// second removal does not add them twice. No fold card asks again.
func TestPutBackLeavesTheOtherSeatItsNotes(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	_, d := foldCard(t, f)
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "Builder2 folded", func() bool { return len(f.RemovedSeats()) == 1 && f.Member("builder2") == nil })
	joined := f.Notes("builder")
	if len(joined) != 2 {
		t.Fatalf("notes %+v", joined)
	}
	if _, err := f.PutBackSeat("builder2", "it is needed"); err != nil {
		t.Fatal(err)
	}
	if ns := f.Notes("builder2"); len(ns) != 1 || ns[0].Text != "Run go vet too." {
		t.Fatalf("builder2's notes %+v", ns)
	}
	if !reflect.DeepEqual(f.Notes("builder"), joined) {
		t.Fatalf("builder's notes %+v", f.Notes("builder"))
	}
	f.Close()
	f = open(t, dir)
	if len(f.Summary().Waiting) != 0 {
		t.Fatalf("asked again: %+v", f.Summary().Waiting)
	}
	removeSeat(t, f, "builder2")
	if !reflect.DeepEqual(f.Notes("builder"), joined) {
		t.Fatalf("after a second removal: %+v", f.Notes("builder"))
	}
}

// A seat removed before removed.json came in, as the owner's Builder2 was:
// no notes, no list, its date from the state record.
func TestAnOlderRemovalCanBePutBack(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	removeSeat(t, f, "builder2")
	old := filepath.Join(dir, ".rig-roll", "retired", "builder2")
	os.Remove(filepath.Join(old, "removed.json"))
	os.Remove(filepath.Join(old, "notes.json"))
	os.WriteFile(filepath.Join(old, ".DS_Store"), []byte("x"), 0o644)
	if rs := f.RemovedSeats(); len(rs) != 1 || rs[0].At == "" || rs[0].DisplayName != "Builder2" {
		t.Fatalf("removed %+v", rs)
	}
	if _, err := f.PutBackSeat("builder2", "it is needed"); err != nil {
		t.Fatal(err)
	}
	if f.Member("builder2") == nil {
		t.Fatal("Builder2 is not back")
	}
	gone(t, old)
}

// A seat removed before logs were kept by month: each log gets the month it
// was last written in, writes over none, and the earlier chat shows.
func TestASeatWithOldNamedLogsComesBack(t *testing.T) {
	dir, f, _ := helperTeam(t)
	removeSeat(t, f, "helper")
	f.Close()
	rr := filepath.Join(dir, ".rig-roll")
	retired := filepath.Join(rr, "retired", "helper")
	month, when := monthOf(""), time.Date(2026, 10, 9, 8, 0, 0, 0, time.UTC)
	at(t, when.AddDate(0, 0, 1)) // the sweep at open takes raw output that is 7 days old (I19)
	want := map[string]string{}
	for old, name := range map[string]string{
		"helper.events.jsonl": "helper.events-2026-10.jsonl",
		"helper.jsonl":        "helper-2026-10.2.jsonl", // one is there already
		"helper.stderr.log":   "helper-2026-10.stderr.log",
	} {
		p := filepath.Join(retired, "agents", old)
		if old == "helper.events.jsonl" {
			if err := os.Rename(filepath.Join(retired, "agents", eventsName("helper", month)), p); err != nil {
				t.Fatal(err)
			}
		} else {
			os.WriteFile(p, []byte("old "+old+"\n"), 0o644)
		}
		os.Chtimes(p, when, when)
		want[name] = read(t, p)
	}
	if err := writeRemoved(retired); err != nil { // as the removal listed them
		t.Fatal(err)
	}
	there := filepath.Join(agentLogs(rr), "helper-2026-10.jsonl")
	os.WriteFile(there, []byte("there\n"), 0o644)

	f = open(t, dir)
	if chatHas(f, "helper", "Heron it is.") != 0 {
		t.Fatal("a removed seat's chat shows")
	}
	if _, err := f.PutBackSeat("helper", "it is needed"); err != nil {
		t.Fatal(err)
	}
	for name, text := range want {
		if got := read(t, filepath.Join(agentLogs(rr), name)); got != text {
			t.Errorf("%s is %q, want %q", name, got, text)
		}
	}
	if got := read(t, there); got != "there\n" {
		t.Errorf("the log that was there is %q", got)
	}
	if n := chatHas(f, "helper", "Heron it is."); n != 1 {
		t.Errorf("the earlier answer shows %d times", n)
	}
	gone(t, retired)
	gone(t, filepath.Join(rr, "agents"))
	f.Close()
	if n := chatHas(open(t, dir), "helper", "Heron it is."); n != 1 {
		t.Errorf("after a restart the earlier answer shows %d times", n)
	}
}

// A seat removed while its fold card was open, which closed the card, can
// be removed again once it is back.
func TestASeatPutBackCanBeRemovedAgain(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	foldCard(t, f)
	for i := 0; i < 2; i++ {
		removeSeat(t, f, "builder2")
		if _, err := f.PutBackSeat("builder2", "it is needed"); err != nil {
			t.Fatal(err)
		}
	}
	if ns := f.Notes("builder"); len(ns) != 2 {
		t.Fatalf("builder's notes %+v", ns)
	}
}

func TestPutBackIsRefused(t *testing.T) {
	dir, f, _ := helperTeam(t)
	if _, err := f.PutBackSeat("helper", "it is needed"); err == nil || err.Error() != "This team has no removed seat to put back." {
		t.Fatalf("nothing removed: %v", err)
	}
	removeSeat(t, f, "helper")
	retired := filepath.Join(dir, ".rig-roll", "retired", "helper")
	refused := func(folder, want string) {
		t.Helper()
		before := seatFiles(t, dir)
		_, err := f.PutBackSeat(folder, "it is needed")
		if err == nil || err.Error() != want {
			t.Fatalf("got  %v\nwant %s", err, want)
		}
		if !reflect.DeepEqual(seatFiles(t, dir), before) {
			t.Fatal("something was moved")
		}
		if f.Member("helper") != nil {
			t.Fatal("Helper is in the team")
		}
	}
	for _, x := range []string{"nobody", "..", "../factory"} {
		refused(x, `There is no removed seat "`+x+`". The removed seats are: helper.`)
	}
	// Each file away in turn, named in the refusal.
	for _, p := range []string{"worker/worker.md", "state.json", "notes.json", "agents/" + eventsName("helper", monthOf(""))} {
		os.Rename(filepath.Join(retired, p), filepath.Join(dir, "aside"))
		name := "Handy"
		if p == "state.json" {
			name = "Helper" // the name shown is kept there
		}
		refused("helper", name+" cannot be put back: "+p+" is missing from .rig-roll/retired/helper/. Nothing was moved.")
		os.Rename(filepath.Join(dir, "aside"), filepath.Join(retired, p))
	}
	state := read(t, filepath.Join(retired, "state.json"))
	os.WriteFile(filepath.Join(retired, "state.json"), []byte("{"), 0o644)
	want := "Helper cannot be put back: state.json in .rig-roll/retired/helper/ cannot be read. Nothing was moved."
	refused("helper", want)
	os.WriteFile(filepath.Join(retired, "state.json"), []byte(state), 0o644)

	notes := filepath.Join(dir, ".rig-roll", "notes", "helper.json")
	store.WriteJSON(notes, []Note{{ID: "N-1", Text: "Someone else's."}})
	refused("helper", "Handy cannot be put back: .rig-roll/notes/helper.json is there already. Move it away first. Nothing was moved.")
	os.Remove(notes)

	// A seat of that name.
	worker := filepath.Join(DefDir(dir), "workers", "helper")
	os.MkdirAll(worker, 0o755)
	os.WriteFile(filepath.Join(worker, "worker.md"), []byte(read(t, filepath.Join(retired, "worker", "worker.md"))), 0o644)
	refused("helper", "Handy cannot be put back: the team has a seat called helper already. Remove that one first. Nothing was moved.")
	if err := f.Reload(); err != nil {
		t.Fatal(err)
	}
	before := seatFiles(t, dir)
	if _, err := f.PutBackSeat("helper", "it is needed"); err == nil || !strings.Contains(err.Error(), "has a seat called helper already") {
		t.Fatalf("%v", err)
	}
	if !reflect.DeepEqual(seatFiles(t, dir), before) {
		t.Fatal("something was moved")
	}
}

// Whichever move fails, or the reading of the definition after them, every
// file is back where it was and the seat can still be put back.
func TestAFailedPutBackMovesEverythingBack(t *testing.T) {
	dir, f, _ := helperTeam(t)
	removeSeat(t, f, "helper")
	before := seatFiles(t, dir)
	moves := 0
	t.Cleanup(func() { renameSeat = os.Rename })
	try := func(failAt int) error {
		moves = 0
		renameSeat = func(from, to string) error {
			if moves++; moves == failAt {
				return errors.New("the disk is full")
			}
			return os.Rename(from, to)
		}
		_, err := f.PutBackSeat("helper", "it is needed")
		return err
	}
	same := func(what string, err error, want string) {
		t.Helper()
		if err == nil || !strings.HasPrefix(err.Error(), "Handy could not be put back, and its files stay in .rig-roll/retired/helper/: ") || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", what, err)
		}
		if !reflect.DeepEqual(seatFiles(t, dir), before) {
			t.Fatalf("%s: the files are not as they were", what)
		}
		f.mu.Lock()
		_, in := f.st.Members["helper"]
		f.mu.Unlock()
		if in || f.Member("helper") != nil || len(f.RemovedSeats()) != 1 {
			t.Fatalf("%s: Helper is half in the team", what)
		}
	}
	// Notes, the logs, the worker's folder.
	n := len(before)
	steps := 0
	for p := range before {
		if strings.Contains(p, "/retired/") && !strings.HasSuffix(p, "state.json") && !strings.HasSuffix(p, "removed.json") {
			steps++
		}
	}
	if n == 0 || steps < 3 {
		t.Fatalf("only %d moves to fail", steps)
	}
	for i := 1; i <= steps; i++ {
		same("move "+string(rune('0'+i)), try(i), "the disk is full")
	}

	worker := filepath.Join(dir, ".rig-roll", "retired", "helper", "worker", "worker.md")
	good := before[worker]
	os.WriteFile(worker, []byte("---\nworkerRole: [\n---\n"), 0o644)
	before = seatFiles(t, dir)
	same("the definition", try(0), "")
	os.WriteFile(worker, []byte(good), 0o644)

	if err := try(0); err != nil {
		t.Fatal(err)
	}
	if moves != steps {
		t.Fatalf("%d moves, %d were tried", moves, steps)
	}
	if f.Member("helper") == nil || len(f.Notes("helper")) != 1 {
		t.Fatal("Helper is not back")
	}
}

// Two removals under one name: each is listed and comes back on its own.
func TestTwoRemovalsUnderOneName(t *testing.T) {
	dir, f, _ := helperTeam(t)
	worker := filepath.Join(DefDir(dir), "workers", "helper")
	text := read(t, filepath.Join(worker, "worker.md"))
	removeSeat(t, f, "helper")
	os.MkdirAll(worker, 0o755)
	os.WriteFile(filepath.Join(worker, "worker.md"), []byte(text), 0o644)
	if err := f.Reload(); err != nil {
		t.Fatal(err)
	}
	out, err := f.RemoveSeat("owner", "helper", "")
	if err != nil || !strings.Contains(out, "Its files are in .rig-roll/retired/helper~2/;") {
		t.Fatalf("%q %v", out, err)
	}
	folders := map[string]string{}
	for _, r := range f.RemovedSeats() {
		folders[r.Folder] = r.Name + " " + r.DisplayName
	}
	if !reflect.DeepEqual(folders, map[string]string{"helper": "helper Handy", "helper~2": "helper Helper"}) {
		t.Fatalf("removed %v", folders)
	}
	if _, err := f.PutBackSeat("helper~2", "it is needed"); err != nil {
		t.Fatal(err)
	}
	if r := roleInfo(t, f, "helper"); r.DisplayName != "Helper" || len(f.Notes("helper")) != 0 {
		t.Fatalf("the wrong one came back: %+v", r)
	}
	if _, err := f.PutBackSeat("helper", "it is needed"); err == nil {
		t.Fatal("both are back under one name")
	}
	removeSeat(t, f, "helper")
	if _, err := f.PutBackSeat("helper", "it is needed"); err != nil {
		t.Fatal(err)
	}
	if r := roleInfo(t, f, "helper"); r.DisplayName != "Handy" || len(f.Notes("helper")) != 1 {
		t.Fatalf("the first one: %+v", r)
	}
}

// An event that comes while the files move back goes to its month's file in
// logs/agents/, not to the retired folder the files have just left.
func TestALateEventDuringAPutBackIsKept(t *testing.T) {
	dir, f, _ := helperTeam(t)
	removeSeat(t, f, "helper")
	t.Cleanup(func() { renameSeat = os.Rename })
	done := make(chan struct{})
	renameSeat = func(from, to string) error {
		err := os.Rename(from, to)
		if filepath.Base(from) == "worker" { // the last move: the log has left already
			go func() {
				defer close(done)
				f.emit(Event{Kind: "note", Member: "helper", Text: "late words", At: "2031-02-01T00:00:01Z"})
			}()
			select {
			case <-done:
			case <-time.After(200 * time.Millisecond): // it waits for the moves
			}
		}
		return err
	}
	if _, err := f.PutBackSeat("helper", "it is needed"); err != nil {
		t.Fatal(err)
	}
	<-done
	if n := strings.Count(read(t, filepath.Join(agentLogs(filepath.Join(dir, ".rig-roll")), eventsName("helper", "2031-02"))), "late words"); n != 1 {
		t.Fatalf("the seat's log has the late words %d times", n)
	}
	gone(t, filepath.Join(dir, ".rig-roll", "retired", "helper"))
}

// When the put back fails after the moves, late events go to the retired
// folder again and do not make the seat's file in logs/agents/.
func TestAnUndonePutBackSendsLateEventsToTheRetiredFolder(t *testing.T) {
	dir, f, _ := helperTeam(t)
	removeSeat(t, f, "helper")
	yaml := filepath.Join(DefDir(dir), "factory.yaml")
	good := read(t, yaml)
	if err := os.WriteFile(yaml, []byte("not a factory"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.PutBackSeat("helper", "it is needed"); err == nil {
		t.Fatal("a put back with a broken factory.yaml went through")
	}
	if err := os.WriteFile(yaml, []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	f.emit(Event{Kind: "note", Member: "helper", Text: "late words", At: "2031-02-01T00:00:01Z"})
	late := eventsName("helper", "2031-02")
	gone(t, filepath.Join(agentLogs(filepath.Join(dir, ".rig-roll")), late))
	if !strings.Contains(read(t, filepath.Join(dir, ".rig-roll", "retired", "helper", "agents", late)), "late words") {
		t.Fatal("the late words are lost")
	}
}

// A seat keeps its rules when it is removed and put back, those still kept
// as notes when it was removed too.
func TestASeatComesBackWithItsRules(t *testing.T) {
	_, f, _ := helperTeam(t)
	if err := f.AddRule("helper", "Ask first."); err != nil {
		t.Fatal(err)
	}
	putOldNotes(t, f, "helper")
	removeSeat(t, f, "helper")
	if _, err := f.PutBackSeat("helper", "it is needed"); err != nil {
		t.Fatal(err)
	}
	if got := rulesOf(f, "helper"); got != "- Ask first.\n"+oldRules || noteIDs(f.Notes("helper")) != "N-2 N-3" {
		t.Fatalf("rules %q, notes %s", got, noteIDs(f.Notes("helper")))
	}
}

package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

// cleanReply is a retro's answer with a part for the notes.
func cleanReply(notes string, proposals ...string) string {
	return "```json\n{\"proposals\": [" + strings.Join(proposals, ", ") + "], \"last\": \"None.\", \"notes\": " + notes + "}\n```"
}

// putNotes gives a member n notes, N-1 to N-n; those in rules are rules.
func putNotes(t *testing.T, f *Factory, member string, n int, rules ...int) []Note {
	t.Helper()
	var ns []Note
	for i := 1; i <= n; i++ {
		x := Note{ID: fmt.Sprintf("N-%d", i), Text: fmt.Sprintf("%s note %d", member, i), At: "2026-12-20T10:00:00Z"}
		for _, r := range rules {
			x.Rule = x.Rule || r == i
		}
		ns = append(ns, x)
	}
	if err := store.WriteJSON(f.notesPath(member), ns); err != nil {
		t.Fatal(err)
	}
	return ns
}

func idsUpTo(from, to int) string {
	var ids []string
	for i := from; i <= to; i++ {
		ids = append(ids, fmt.Sprintf("%q", fmt.Sprintf("N-%d", i)))
	}
	return "[" + strings.Join(ids, ", ") + "]"
}

func noteCopies(t *testing.T, f *Factory) []string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(f.dir, "backups", "notes-*"))
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}

// cleaned waits until the retro's clean-up is through.
func cleaned(t *testing.T, f *Factory) LogEntry {
	t.Helper()
	e := retroEntries(t, f, 1)[0]
	waitFor(t, "the clean-up to end", func() bool { return retroState(f).Clean == nil })
	return e
}

// The turn lists every member's notes, the Lead's too, with id, date, text
// and rules marked, and asks for about 10.
func TestTheRetroListsEveryMembersNotes(t *testing.T) {
	f, log, _ := retroRig(t, retroReply(""))
	putNotes(t, f, "lead", 1)
	putNotes(t, f, "builder", 3, 2)
	ns := f.Notes("builder")
	ns[0].Until, ns[2].Proposed = "T-9", true
	store.WriteJSON(f.notesPath("builder"), ns)
	f.RetroNow()
	cleaned(t, f)
	p := retroPrompts(t, log)[0]
	for _, want := range []string{
		"Aim at about 10 per member", "how to run and test things, standing wishes of the owner, traps no code shows, and what an open task needs", "what a finished task changed",
		"### lead (Lead): 1 note\n\n- N-1, 2026-12-20: lead note 1\n", "### analyst (Analyst): 0 notes", "### builder (Builder): 3 notes\n\n- N-2, 2026-12-20 (the owner's rule): builder note 2\n",
		"- N-1, 2026-12-20 (until T-9 is merged): builder note 1\n", "- N-3, 2026-12-20 (proposed as a rule; the owner decides): builder note 3\n",
		`"notes": {"builder": {"remove": ["N-3", "N-7"], "add": [`,
	} {
		if !strings.Contains(p, want) {
			t.Errorf("the turn lacks %q:\n%s", want, p)
		}
	}
	// An answer without a part for the notes changes and says nothing.
	if len(noteCopies(t, f)) != 0 || said(f, "cleaned up") || len(f.Notes("builder")) != 3 {
		t.Error("cleaned up without being asked")
	}
}

// Beyond the limit the newest notes are left out, the turn says how many,
// and rules and other members' notes are still listed.
func TestTheListOfNotesHasALimit(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement", "reviewer:review")
	for _, m := range []string{"lead", "analyst", "builder"} {
		ns := putNotes(t, f, m, 100, 100)
		for i := range ns {
			ns[i].Text = strings.Repeat("é", 1900)
		}
		store.WriteJSON(f.notesPath(m), ns)
	}
	putNotes(t, f, "reviewer", 2)
	text, listed := f.notesList()
	if n := utf8.RuneCountInString(text); n > cleanListMax || n < cleanListMax-2000 {
		t.Errorf("the list has %d characters", n)
	}
	for _, m := range []string{"lead", "analyst", "builder"} {
		n := len(listed[m])
		if n < 30 || listed[m]["N-100"] == "" || listed[m]["N-1"] == "" || listed[m]["N-99"] != "" {
			t.Errorf("%s: %d listed", m, n)
		}
		if want := fmt.Sprintf("The newest %d are not listed here, because the list is full. They stay.", 100-n); !strings.Contains(text, want) {
			t.Errorf("%s: the list does not say %q", m, want)
		}
	}
	if len(listed["reviewer"]) != 2 {
		t.Error("the reviewer's notes are not listed")
	}
	if !strings.Contains(text, strings.Repeat("é", cleanNoteMax-1)+"…\n") {
		t.Error("a long note is not cut at the limit")
	}
}

// A member with 100 notes ends with what the answer keeps: a copy first,
// then removed and added in one step, with no card. A rule named for removal
// and notes not named stay. The chat and the entry have the same figures.
func TestTheRetroCleansUpNotes(t *testing.T) {
	f, _, _ := retroRig(t, cleanReply(`{"builder": {"remove": `+idsUpTo(1, 95)+`, "add": ["Run make.", "Mind the lock."]}, "lead": {"remove": ["n-1"]}}`, proposal(taskChange)))
	old := putNotes(t, f, "builder", 100, 7)
	putNotes(t, f, "lead", 2)
	f.RetroNow()
	e := cleaned(t, f)
	ns := f.Notes("builder")
	if got := noteIDs(ns); got != "N-7 N-96 N-97 N-98 N-99 N-100 N-101 N-102" || !ns[0].Rule || ns[6].Text != "Run make." || ns[7].Text != "Mind the lock." || ns[6].At == "" {
		t.Fatalf("builder %+v", ns)
	}
	if got := noteIDs(f.Notes("lead")); got != "N-2" {
		t.Fatalf("lead %s", got)
	}
	dirs := noteCopies(t, f)
	if len(dirs) != 1 {
		t.Fatalf("copies %v", dirs)
	}
	var kept []Note
	if _, err := store.ReadJSON(filepath.Join(dirs[0], "builder.json"), &kept); err != nil || !reflect.DeepEqual(kept, old) {
		t.Fatalf("the copy: %v, %d notes", err, len(kept))
	}
	figures := "Notes per member: Lead: 2, now 1; Analyst: 0, unchanged; Builder: 100, now 8. The copy from before is in .rig-roll/backups/" + filepath.Base(dirs[0]) + "/."
	if !strings.Contains(e.Why, figures) || !strings.Contains(e.Why, "N-7 stays, because rules") || !strings.Contains(e.Why, "1. File the task") {
		t.Errorf("the entry: %s", e.Why)
	}
	if !said(f, "Retro 1 cleaned up the notes. "+figures+" To put a member's notes back,") {
		t.Error("the owner was not told the figures")
	}
	if got := toldLead(f); !strings.Contains(got, "Builder: N-7 stays, because rules and proposed rules are the owner's") {
		t.Errorf("the Lead was told %q", got)
	}
	if n := len(retroCards(f)); n != 1 { // the proposal's
		t.Errorf("%d cards", n)
	}
	// Putting the copy back is copying the file.
	b, _ := os.ReadFile(filepath.Join(dirs[0], "builder.json"))
	if err := os.WriteFile(f.notesPath("builder"), b, 0o644); err != nil || !reflect.DeepEqual(f.Notes("builder"), old) {
		t.Errorf("not put back: %v", err)
	}
}

// A note added while the turn waited stays, also when it took the id of a
// note the turn listed.
func TestANoteAddedMeanwhileStays(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: retroMatch, DelayMs: 1500,
		Reply: cleanReply(`{"builder": {"remove": ["N-1", "N-3"], "add": ["Sum."]}, "analyst": {"remove": ["N-1", "N-2"]}}`)})
	f := open(t, dir)
	putNotes(t, f, "builder", 3)
	putNotes(t, f, "analyst", 1)
	f.RetroNow()
	for _, do := range []func() error{
		func() error { return f.RemoveNote("builder", "N-3") },
		func() error { _, err := f.AddNoteWith("builder", "Took the id.", "", false); return err },
		func() error { _, err := f.AddNoteWith("analyst", "New.", "", false); return err },
	} {
		if err := do(); err != nil {
			t.Fatal(err)
		}
	}
	cleaned(t, f)
	ns := f.Notes("builder")
	if noteIDs(ns) != "N-2 N-3 N-4" || ns[1].Text != "Took the id." || ns[2].Text != "Sum." {
		t.Fatalf("builder %+v", ns)
	}
	// N-2 was not in the analyst's list, so nothing of the analyst changed.
	if got := noteIDs(f.Notes("analyst")); got != "N-1 N-2" {
		t.Fatalf("analyst %s", got)
	}
	if got := toldLead(f); !strings.Contains(got, "N-3 stays, because a new note has that id now") || !strings.Contains(got, `the turn listed no note "N-2"`) {
		t.Errorf("told %q", got)
	}
}

// A part that cannot be carried out changes no note of that member; the
// proposals and the other members' parts go through, and the Lead is told.
func TestABadNotesPartStopsNothingElse(t *testing.T) {
	const good = `"lead": {"remove": ["N-1"]}`
	bad := func(part string) string { return `{"builder": ` + part + `, ` + good + `}` }
	block := cleanReply(`{"builder": {"remove": ["N-1"}}`, proposal(taskChange))
	for name, c := range map[string]struct {
		reply, told string
		lead        string // the Lead's notes after it
	}{
		"an unknown id":    {cleanReply(bad(`{"remove": ["N-1", "N-400"]}`), proposal(taskChange)), `the turn listed no note "N-400"`, "N-2"},
		"a wrong shape":    {cleanReply(bad(`["N-1"]`), proposal(taskChange)), "could not be read", "N-2"},
		"a misspelt add":   {cleanReply(bad(`{"remove": ["N-1"], "new": ["x"]}`), proposal(taskChange)), `unknown field "new"`, "N-2"},
		"an empty note":    {cleanReply(bad(`{"remove": ["N-1"], "add": [" "]}`), proposal(taskChange)), "empty or longer", "N-2"},
		"a long note":      {cleanReply(bad(`{"remove": ["N-1"], "add": ["`+strings.Repeat("x", 4001)+`"]}`), proposal(taskChange)), "empty or longer", "N-2"},
		"too many notes":   {cleanReply(bad(`{"add": ["`+strings.Repeat(`x", "`, 98)+`x"]}`), proposal(taskChange)), "it would have 101 notes, and 100 is the most", "N-2"},
		"no such member":   {cleanReply(`{"painter": {"remove": ["N-1"]}, `+good+`}`, proposal(taskChange)), `"painter", because the team has no such member`, "N-2"},
		"not by member":    {cleanReply(`["N-1"]`, proposal(taskChange)), "the whole notes part", "N-1 N-2"},
		"broken json":      {block, "the whole notes part", "N-1 N-2"},
		"broken and first": {"```json\n{\"notes\": {\"builder\": [}, \"last\": \"None.\", \"proposals\": [" + proposal(taskChange) + "]}\n```", "the whole notes part", "N-1 N-2"},
	} {
		t.Run(name, func(t *testing.T) {
			f, _, _ := retroRig(t, c.reply)
			putNotes(t, f, "builder", 2)
			putNotes(t, f, "lead", 2)
			f.RetroNow()
			e := cleaned(t, f)
			if len(retroCards(f)) != 1 || !strings.Contains(e.Why, "The last retro's proposals: None.") {
				t.Errorf("%d cards, entry %q", len(retroCards(f)), e.Why)
			}
			if got := noteIDs(f.Notes("builder")); got != "N-1 N-2" {
				t.Errorf("builder %s", got)
			}
			if got := noteIDs(f.Notes("lead")); got != c.lead {
				t.Errorf("lead %s, want %s", got, c.lead)
			}
			if got := toldLead(f); !strings.Contains(got, c.told) || !strings.Contains(e.Why, "Left out of the notes clean-up: ") {
				t.Errorf("told %q, entry %q", got, e.Why)
			}
			if n := len(noteCopies(t, f)); (n == 1) != (c.lead == "N-2") {
				t.Errorf("%d copies", n)
			}
		})
	}
	if _, err := parseRetro("```json\n{\"proposals\": [}, \"notes\": {}}\n```"); err == nil {
		t.Error("broken proposals were read")
	}
}

// Without a copy no note changes, and the owner reads why.
func TestNoCopyNoCleanUp(t *testing.T) {
	f, _, _ := retroRig(t, cleanReply(`{"builder": {"remove": ["N-1"]}}`, proposal(taskChange)))
	putNotes(t, f, "builder", 2)
	if err := os.WriteFile(filepath.Join(f.dir, "backups"), []byte("in the way"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.RetroNow()
	e := cleaned(t, f)
	const why = "No note was changed, because the copy of the notes could not be saved first"
	if noteIDs(f.Notes("builder")) != "N-1 N-2" || !said(f, why) || said(f, "cleaned up the notes") || !strings.Contains(e.Why, why) || len(retroCards(f)) != 1 {
		t.Fatalf("notes %s, entry %q", noteIDs(f.Notes("builder")), e.Why)
	}
	// The same fault at the next retro is said again.
	if _, err := f.RetroNow(); err != nil {
		t.Fatal(err)
	}
	retroEntries(t, f, 2)
	waitFor(t, "the second clean-up to end", func() bool { return retroState(f).Clean == nil })
	for _, want := range []string{"Retro 1: " + why, "Retro 2: " + why} {
		if !said(f, want) {
			t.Errorf("the owner was not told %q", want)
		}
	}
}

// Wherever a stop of the hub cuts the clean-up, the next start ends it: each
// change once, one message, one entry, and the copy is of the notes before.
func TestARestartEndsTheCleanUp(t *testing.T) {
	for _, step := range []string{"copy lead", "copy builder", "write lead", "write analyst", "write builder", "log", "say", "end"} {
		t.Run(step, func(t *testing.T) {
			dir := project(t, linear, "analyst:spec", "builder:implement")
			pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: cleanReply(`{"builder": {"remove": ["N-1", "N-2", "N-3"], "add": ["Sum."]}, "lead": {"remove": ["N-1"], "add": ["Lead's."]}, "analyst": {"add": ["First."]}}`, proposal(taskChange))})
			hit := make(chan bool, 1)
			cleanCut = func(s string) bool {
				if s == step {
					hit <- true
				}
				return s == step
			}
			t.Cleanup(func() { cleanCut = nil })
			f := open(t, dir)
			old := map[string][]Note{"builder": putNotes(t, f, "builder", 3, 2), "lead": putNotes(t, f, "lead", 1)}
			f.RetroNow()
			<-hit
			f.Close()
			cleanCut = nil
			g := heldOpen(t, dir)
			if retroState(g).Clean != nil {
				t.Fatal("the clean-up still waits")
			}
			for member, want := range map[string]string{"builder": "builder note 2|Sum.", "lead": "Lead's.", "analyst": "First."} {
				var texts []string
				for _, n := range g.Notes(member) {
					texts = append(texts, n.Text)
				}
				if got := strings.Join(texts, "|"); got != want {
					t.Errorf("%s has %q, want %q", member, got, want)
				}
			}
			dirs := noteCopies(t, g)
			if len(dirs) != 1 {
				t.Fatalf("copies %v", dirs)
			}
			for _, member := range []string{"builder", "lead", "analyst"} {
				var ns []Note
				if ok, err := store.ReadJSON(filepath.Join(dirs[0], member+".json"), &ns); !ok || err != nil || len(ns) != len(old[member]) || len(ns) > 0 && !reflect.DeepEqual(ns, old[member]) {
					t.Errorf("the copy of %s: %v %+v", member, err, ns)
				}
			}
			e := retroEntries(t, g, 1)[0]
			if !strings.Contains(e.Why, "Lead: 1, now 1; Analyst: 0, now 1; Builder: 3, now 2.") {
				t.Errorf("entry %q", e.Why)
			}
			n := 0
			for _, ev := range g.Since(0) {
				if strings.Contains(ev.Text, "cleaned up the notes") {
					n++
				}
			}
			if n != 1 || len(retroCards(g)) != 1 || strings.Count(toldLead(g), "N-2 stays") != 1 {
				t.Errorf("%d messages, %d cards, told %q", n, len(retroCards(g)), toldLead(g))
			}
		})
	}
}

// The clean-up restarts no Pi and cuts no stage: a stage that runs meanwhile
// ends as it began, and the members' next turns run on the same Pi.
func TestTheCleanUpRestartsNoPiAndCutsNoStage(t *testing.T) {
	log := pitest.Use(t,
		pitest.Rule{Match: retroMatch, Reply: cleanReply(`{"builder": {"remove": ["N-1"], "add": ["Sum."]}, "lead": {"remove": ["N-1"]}}`)},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 8000})
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	n := &noteTeam{Factory: f, t: t, log: log, prompts: map[string]string{}}
	putNotes(t, f, "builder", 2)
	putNotes(t, f, "lead", 2)
	n.turn("builder")
	n.turn("lead")
	f.RetroNow()
	cleaned(t, f)
	for _, m := range []string{"builder", "lead"} {
		if again, _ := n.turn(m); again {
			t.Errorf("%s's Pi started again", m)
		}
	}
	if noteIDs(f.Notes("builder")) != "N-2 N-3" || noteIDs(f.Notes("lead")) != "N-2" {
		t.Error("the notes were not cleaned up")
	}
	// And once more while a stage runs.
	putNotes(t, f, "builder", 2)
	putNotes(t, f, "lead", 2)
	id, err := f.Say("lead", "Add a file", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the build stage", func() bool { return len(sentTo(t, log, `Stage \"build\"`)) == 1 })
	if _, err := f.RetroNow(); err != nil {
		t.Fatal(err)
	}
	retroEntries(t, f, 2)
	waitFor(t, "the clean-up to end", func() bool { return retroState(f).Clean == nil })
	if noteIDs(f.Notes("builder")) != "N-2 N-3" {
		t.Error("the notes were not cleaned up")
	}
	if laneOfTask(f, id) != LaneBuilding || !f.Member("builder").Busy() {
		t.Fatalf("the stage does not run any more: %s", laneOfTask(f, id))
	}
	waitFor(t, "the stage's end", func() bool { return laneOfTask(f, id) != LaneBuilding })
	if got := len(sentTo(t, log, `Stage \"build\"`)); got != 1 {
		t.Errorf("the stage was sent %d times", got)
	}
}

// Rules do not count towards the 100 notes: the owner's Yes on a rule works
// on a full list, and a plain note is refused in words that help.
func TestAFullListTakesARule(t *testing.T) {
	f, _, _ := retroRig(t, retroReply("", proposal(ruleChange)))
	f.RetroNow()
	retroEntries(t, f, 1)
	putNotes(t, f, "builder", 100)
	if _, err := f.AddNote("builder", "one more"); err == nil || !strings.Contains(err.Error(), "not counting the owner's rules") || !strings.Contains(err.Error(), "delete some in Settings, Notes") {
		t.Fatalf("a note too many: %v", err)
	}
	if err := f.Answer(retroCards(f)[0].ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if ns := f.Notes("builder"); len(ns) != 101 || !ns[100].Rule {
		t.Fatalf("%d notes", len(ns))
	}
	f.RemoveNote("builder", "N-1")
	if _, err := f.AddNote("builder", "the hundredth"); err != nil {
		t.Fatalf("99 notes and a rule: %v", err)
	}
}

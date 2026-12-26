package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun"
	"rigroll/internal/pirun/pitest"
)

// What a team of one must not say. Quoted labels and the Settings section are
// real ones on the page, so they stay.
var someoneElse = regexp.MustCompile(`\b(Lead|Builder|builder|Reviewer|reviewer|[Mm]embers?)\b|Lead only`)

func saysSomeoneElse(s string) bool {
	for _, label := range []string{"The Lead may do without asking", "Tell the Lead", "Settings, Members"} {
		s = strings.ReplaceAll(s, label, "")
	}
	if someoneElse.MatchString(s) {
		return true
	}
	return slices.ContainsFunc(toolSaid.FindAllString(s, -1), func(n string) bool { return slices.Contains(aloneDrops, n) })
}

// strs gives every string in a value, as the page gets it.
func strs(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var x any
	json.Unmarshal(b, &x)
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			out = append(out, v)
		case []any:
			for _, e := range v {
				walk(e)
			}
		case map[string]any:
			for k, e := range v {
				if k != "prompt" { // what the agent is asked, not the owner
					walk(e)
				}
			}
		}
	}
	walk(x)
	return out
}

func TestTheToolsOfATeamOfOneNameNoOneElse(t *testing.T) {
	t.Setenv("RIGROLL_SKIP", strings.Join(aloneDrops, ","))
	t.Setenv("RIGROLL_GOALS", "1")
	all := extRunAs(t, true, strings.Join(extraOrder, ","), `process.env.RIGROLL_CAN_REBUILD = "1"; mod.default(pi);
const walk = (name, v) => { if (typeof v === "string") console.log(name + ": " + v);
  else if (v && typeof v === "object") for (const x of Object.values(v)) walk(name, x); };
for (const t of Object.values(tools)) walk(t.name, t);`)
	for _, n := range []string{"task_edit: ", "hub_rebuild: ", "goal_split: ", "design: "} {
		if !strings.Contains(all, n) {
			t.Errorf("not registered: %s", n)
		}
	}
	for _, l := range strings.Split(all, "\n") {
		if saysSomeoneElse(l) {
			t.Error(l)
		}
	}
}

// ownerReads gives every line of a task and the team that the owner reads:
// all but the prompts to the agent and what the fake agent said.
func ownerReads(t *testing.T, f *Factory, id string) []string {
	t.Helper()
	it := *item(t, f, id)
	blocks := it.Blocks
	it.Blocks = nil
	for _, b := range blocks {
		if b.Who != "solo" && b.To != "solo" {
			it.Blocks = append(it.Blocks, b)
		}
	}
	it.Run = nil // the agent's: its request, notes and hand-overs
	var out []string
	for _, v := range []any{it, f.Summary(), f.Board(), f.Items()} {
		out = append(out, strs(t, v)...)
	}
	return out
}

func TestATaskOfATeamOfOneNamesNoOneElse(t *testing.T) {
	for _, auto := range []bool{false, true} {
		t.Run(map[bool]string{false: "asking", true: "auto"}[auto], func(t *testing.T) {
			dir := soloTeam(t, "")
			task := dir + "/.rig-roll/tasks/T-1/"
			pitest.Use(t,
				pitest.Rule{Match: "VERDICT: accept", Reply: "Fine.\n1: met – seen in the diff\nVERDICT: accept"},
				pitest.Rule{Match: "Make the check pass", Reply: "Fixed it.", Write: &pitest.Write{Path: task + "new.txt", Text: "new\n"}},
				pitest.Rule{Match: `Stage "work"`, Reply: "Built it.", Write: &pitest.Write{Path: task + "other.txt", Text: "other\n"}},
				pitest.Rule{Match: "CRITERIA:", Reply: "CRITERIA:\n1. new.txt is there"},
			)
			f := openTeam(t, dir)
			t.Cleanup(f.Close)
			check := "test -f new.txt"
			if err := f.PatchConfig(ConfigPatch{Auto: &auto, Check: &check}); err != nil {
				t.Fatal(err)
			}
			read := map[string]bool{}
			look := func() {
				for _, s := range append(ownerReads(t, f, "T-1"), notes(f)...) { // and the chat's own notes
					read[s] = true
				}
			}
			f.Say("solo", "Add a file", "")
			d := cardShown(t, f, "T-1", "merge") // its check failed: there is no new.txt
			look()
			if err := f.Answer(d.ID, "other", "Make the check pass"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the card with the check fixed", func() bool { p := pending(item(t, f, "T-1")); return p != nil && p.ID != d.ID })
			d = pending(item(t, f, "T-1"))
			look()
			os.WriteFile(filepath.Join(dir, "new.txt"), []byte("the owner's\n"), 0o644)
			git(t, dir, "add", "new.txt")
			git(t, dir, "commit", "-q", "-m", "the owner's")
			if err := f.Answer(d.ID, "yes", ""); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the card after the clash", func() bool { p := pending(item(t, f, "T-1")); return p != nil && p.ID != d.ID })
			look()
			if err := f.Answer(pending(item(t, f, "T-1")).ID, "no", ""); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "ended", func() bool { return item(t, f, "T-1").State == "done" })
			look()
			for s := range read {
				t.Log(s)
				if saysSomeoneElse(s) {
					t.Errorf("says: %s", s)
				}
			}
		})
	}
}

func TestATeamOfOneIsToldHowToInstallAnExtra(t *testing.T) {
	fakeOwnerPi(t, false, false)
	f := openTeam(t, soloTeam(t, "  extras: [web, design]\n"))
	t.Cleanup(f.Close)
	info := roleInfo(t, f, "solo")
	missing := info.Missing
	for _, r := range info.Offered {
		if saysSomeoneElse(r.Text) {
			t.Error(r.Text)
		}
	}
	_, err := f.Design("solo", "status", "", "", nil)
	if err == nil {
		t.Fatal("design ran")
	}
	if len(missing) != 2 {
		t.Fatalf("missing: %v", missing)
	}
	for _, s := range append(missing, err.Error()) {
		if !strings.HasSuffix(s, "The owner installs it with Install on the Tools and skills page, under Extras.") || saysSomeoneElse(s) {
			t.Error(s)
		}
	}
}

// What rig-roll says of a Builder comes with a stage for one (implement), and
// a team of one has none: two open tasks on one page file, with no screenshot
// and a base that moved and clashes, say nothing of it.
func TestATeamOfOneHasNoWordsAboutSendingBack(t *testing.T) {
	dir := soloTeam(t, "")
	work := func(id, title string) pitest.Rule {
		return pitest.Rule{Match: "# " + id + ": " + title + "\n\nStage", Reply: "Built it.",
			Write: &pitest.Write{Path: dir + "/.rig-roll/tasks/" + id + "/internal/web/page.html", Text: id + "\n"}}
	}
	work1, work2 := work("T-1", "Change the page"), work("T-2", "Edit it too")
	pitest.Use(t,
		pitest.Rule{Match: "VERDICT: accept", Reply: "Fine.\n1: met – seen in the diff\nVERDICT: accept"},
		pitest.Rule{Match: "CRITERIA:", Reply: "CRITERIA:\n1. the page is there"},
		work1, work2,
	)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	off, check := false, "true"
	if err := f.PatchConfig(ConfigPatch{Auto: &off, Check: &check}); err != nil {
		t.Fatal(err)
	}
	f.Say("solo", "Change the page", "")
	cardShown(t, f, "T-1", "merge")
	f.Say("solo", "Edit it too", "")
	// T-2 changes the same file, so it waits for T-1 to merge.
	waitFor(t, "T-2 behind T-1", func() bool { return item(t, f, "T-2").Summary == "Waiting for the merge of T-1 first." })
	os.MkdirAll(filepath.Join(dir, "internal", "web"), 0o755)
	os.WriteFile(filepath.Join(dir, "internal", "web", "page.html"), []byte("the owner's\n"), 0o644)
	git(t, dir, "add", "internal")
	git(t, dir, "commit", "-q", "-m", "the owner's")
	back, err := f.Recheck("T-1")
	if err != nil || back {
		t.Fatalf("recheck: %v %v", back, err)
	}
	waitFor(t, "checked again", func() bool { return !item(t, f, "T-1").Checking })
	for _, id := range []string{"T-1", "T-2"} {
		if it := item(t, f, id); len(f.branchFiles(it)) == 0 {
			t.Errorf("%s changed no file", id)
		}
		for _, s := range append(ownerReads(t, f, id), notes(f)...) {
			if saysSomeoneElse(s) {
				t.Errorf("%s says: %s", id, s)
			}
		}
	}
}

// A stage that waits for its own question names the agent too.
func TestAStageQuestionOfATeamOfOneNamesNoOneElse(t *testing.T) {
	dir := soloTeam(t, "")
	stage := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: "waited for your question", Reply: "Built it after the answer."},
		pitest.Rule{Match: `Stage "work"`, Reply: "Waiting.", Until: stage.File},
		pitest.Rule{Match: "CRITERIA:", Reply: "CRITERIA:\n1. it is built"},
	)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	setAuto(t, f, true)
	f.Say("solo", "Build it", "")
	said := func(part string) bool { b, _ := os.ReadFile(log); return strings.Contains(string(b), part) }
	waitFor(t, "the stage", func() bool { return said(`Stage \"work\" of the blueprint`) })
	if _, err := f.AskOwner("solo", "Which name?", nil, ""); err != nil {
		t.Fatal(err)
	}
	d := askCard(t, f, "T-1")
	stage.Open()
	waitFor(t, "the wait", func() bool { return strings.HasPrefix(item(t, f, "T-1").Summary, "Waiting for ") })
	info := f.Summary()
	for _, s := range append(ownerReads(t, f, "T-1"), strs(t, info)...) {
		if saysSomeoneElse(s) {
			t.Errorf("says: %s", s)
		}
	}
	if _, err := f.LeadAnswer(d.ID, "yes", "", false); err != nil { // team_card
		t.Fatal(err)
	}
	waitFor(t, "the answer", func() bool { return said("Solo answered your question") })
}

// The words change for a team of one only, and only rig-roll's own.
func TestOnlyATeamOfOneGoesByName(t *testing.T) {
	alone := openTeam(t, soloTeam(t, ""))
	t.Cleanup(alone.Close)
	dir := webTeam(t)
	pitest.Use(t)
	two := openTeam(t, dir)
	t.Cleanup(two.Close)
	for in, want := range map[string]string{
		"The Lead decides, so ask the Lead.":           "Solo decides, so ask Solo.",
		"a late Lead answer":                           "a late answer from Solo",
		"waiting on Lead: criteria":                    "waiting on Solo: criteria",
		`See "The Lead may do without asking" for it.`: `See "The Lead may do without asking" for it.`,
	} {
		if got := alone.Named(in); got != want {
			t.Errorf("alone: %q", got)
		}
		if got := two.Named(in); got != in {
			t.Errorf("a team: %q", got)
		}
	}
}

// rig-roll's guard against the owner's extensions speaks in the chat too.
func TestATeamOfOneIsNamedWhenItsSessionIsKept(t *testing.T) {
	f := openTeam(t, soloTeam(t, ""))
	t.Cleanup(f.Close)
	f.chatMember("solo").onEvent(pirun.Event{Type: "extension_ui_request", Line: []byte(`{"method":"notify","message":"rig-roll kept this member's session: an extension tried to replace or branch it."}`)})
	want := ": rig-roll kept Solo's session: an extension tried to replace or branch it."
	if got := notes(f); !slices.ContainsFunc(got, func(s string) bool { return strings.HasSuffix(s, want) }) {
		t.Errorf("notes: %q", got)
	}
}

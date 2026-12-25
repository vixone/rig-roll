package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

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
			d := mergeCard(t, f, "T-1") // its check failed: there is no new.txt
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

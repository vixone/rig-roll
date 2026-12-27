package hub

// A handed-over clean-up that comes back as a list (T-382, design 8.13).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

const slop = "package a\n\nfunc used() {}\n\n// old is called by nothing.\nfunc old() {\n\tused()\n}\n\n// API is what other programs call.\nfunc API() {}\n"

func finding(file string, from, to int, what, action string) string {
	return fmt.Sprintf(`{"type":"dead code","file":%q,"from":%d,"to":%d,"what":%q,"proof":"grep finds no caller","action":%q,"risk":"low","lines":%d}`,
		file, from, to, what, action, to-from+1)
}

// listOn has the copy of f that works on task add findings to the list "all".
func listOn(t *testing.T, f *factory.Factory, task string, findings ...string) {
	t.Helper()
	req := []byte(`{"action":"add","list":"all","findings":[` + strings.Join(findings, ",") + `]}`)
	waitFor(t, "a copy on "+task+" to list", func() bool {
		for c, id := range f.BusyWith() {
			if id == task {
				_, err := f.JunkList(c, req)
				return err == nil
			}
		}
		return false
	})
}

func listFile(f *factory.Factory) string {
	return filepath.Join(f.Project, ".rig-roll", "cleanup", "all.json")
}

func readList(t *testing.T, f *factory.Factory) (l map[string]any, findings []map[string]any) {
	t.Helper()
	b, err := os.ReadFile(listFile(f))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	all, _ := l["findings"].([]any)
	for _, x := range all {
		findings = append(findings, x.(map[string]any))
	}
	return l, findings
}

func writeList(t *testing.T, f *factory.Factory, l map[string]any) {
	t.Helper()
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(listFile(f)), 0o755)
	if err := os.WriteFile(listFile(f), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// listedBack fails unless A's task id ended as listed with the list on it and
// nothing about it says trouble.
func listedBack(t *testing.T, a *factory.Factory, id string) {
	t.Helper()
	waitFor(t, id+" listed", func() bool { return item(t, a, id).Ended == factory.EndListed })
	it := item(t, a, id)
	if it.Lane != factory.LaneDone || it.Branch != "" || it.Away.Trouble != "" || it.Away.Told != "" || !strings.HasPrefix(it.Summary, "Listed: ") {
		t.Fatalf("%s: %s %q %q %+v", id, it.Lane, it.Branch, it.Summary, it.Away)
	}
	if !said(it, it.Away.Name+" "+it.Away.Task+" listed junk code there") || !said(it, "Handed back to A "+id) || !said(it, "# Clean-up all") {
		t.Fatalf("%s's story: %+v", id, it.Blocks)
	}
	for _, words := range []string{"had nothing to do", "changed nothing", "take it back"} {
		if said(it, words) {
			t.Fatalf("%s's story says %q: %+v", id, words, it.Blocks)
		}
	}
}

func noBranches(t *testing.T, f *factory.Factory) {
	t.Helper()
	waitFor(t, "the helper branches to go", func() bool { return gitIn(t, f.Project, "branch", "--list", "rig-roll/*") == "" })
}

func TestAHandedCleanUpComesBackAsTheTeamsOwnList(t *testing.T) {
	for _, auto := range []bool{false, true} {
		t.Run(fmt.Sprintf("auto %v", auto), func(t *testing.T) {
			work, check := pitest.NewGate(t), pitest.NewGate(t)
			h, a, b := crewHub(t, false, nil)
			// The Pis start later, so they take these rules and this log.
			log := pitest.Use(t,
				pitest.Rule{Match: "rig-roll: the clean-up", Reply: "Noted."},
				pitest.Rule{Match: `Stage "work"`, Reply: "Listed it.", Until: work.File},
				pitest.Rule{Match: `Stage "build"`, Reply: "Checked.", Until: check.File},
				pitest.Rule{Match: "Write a short report", Reply: "Report: listed."},
			)
			other := !auto
			for f, on := range map[*factory.Factory]*bool{a: &auto, b: &other} {
				if err := f.PatchConfig(factory.ConfigPatch{Auto: on}); err != nil {
					t.Fatal(err)
				}
			}
			commitFile(t, a.Project, "a.go", slop)

			// A has a list of this name already: one finding of its own, and one
			// that B's find will name too.
			mine := func(id, file string, from, to int, what, text string) map[string]any {
				return map[string]any{"holds": id == "F1", "why": "seen", "checkedBy": "reviewer-9", "id": id, "type": "dead code", "file": file, "from": from, "to": to, "what": what, "proof": "mine",
					"action": "delete", "risk": "low", "lines": to - from + 1, "text": text, "by": "builder-1", "task": "T-9"}
			}
			one := mine("F1", "newer.txt", 1, 1, "kept from before", "newer than the clone")
			two := mine("F2", "a.go", 3, 3, "used is empty", "func used() {}")
			delete(two, "holds")
			delete(two, "why")
			delete(two, "checkedBy")
			writeList(t, a, map[string]any{"name": "all", "tasks": []string{"T-9"}, "findings": []any{
				one, two,
			}})

			id := keptTask(t, a, "Find the junk")
			if _, err := a.CreateTaskIn("lead", "Check the list", "Check the list all.", "", factory.LaneWaiting, id); err != nil {
				t.Fatal(err)
			}
			const next = "T-2"
			hand(t, h, id)
			listOn(t, b, "T-1",
				finding("a.go", 5, 8, "old does nothing", "delete"),
				finding("a.go", 10, 11, "API is public", "keep"),
				finding("a.go", 3, 3, "used is empty", "delete"),
				finding("a.go", 1, 1, "a bare package line", "delete"),
			)
			// As a second look there would leave it; and the last by a copy and task
			// that A has too.
			l, fs := readList(t, b)
			for _, i := range []int{0, 2, 3} {
				fs[i]["holds"], fs[i]["why"], fs[i]["checkedBy"] = true, "no caller anywhere", "reviewer-1"
			}
			fs[3]["by"], fs[3]["task"] = "builder-1", next
			writeList(t, b, l)
			work.Open()

			listedBack(t, a, id)
			noBranches(t, b)
			if theirs := item(t, b, "T-1"); theirs.Ended != factory.EndListed || theirs.Branch != "" {
				t.Fatalf("B's task = %s %q %q", theirs.Lane, theirs.Ended, theirs.Branch)
			}
			_, got := readList(t, a)
			var rows []string
			for _, x := range got {
				rows = append(rows, fmt.Sprintf("%v %v by %v/%v checked %v %v fix %v", x["id"], x["what"], x["by"], x["task"], x["holds"], x["checkedBy"], x["fix"]))
			}
			want := []string{
				"F1 kept from before by builder-1/T-9 checked true reviewer-9 fix <nil>",
				"F2 used is empty by builder-1/T-9 checked true B reviewer-1 fix <nil>",
				"F3 old does nothing by B worker-1/ checked true B reviewer-1 fix <nil>",
				"F4 API is public by B worker-1/ checked <nil> <nil> fix <nil>",
				"F5 a bare package line by B builder-1/ checked true B reviewer-1 fix <nil>",
			}
			if strings.Join(rows, "\n") != strings.Join(want, "\n") {
				t.Fatalf("A's list:\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
			}
			shown, err := a.JunkList("lead", []byte(`{"action":"show","list":"all"}`))
			if err != nil || !strings.Contains(shown, "old does nothing") || !strings.Contains(shown, "no caller anywhere") || !strings.Contains(shown, "## Stays") {
				t.Fatalf("show: %v\n%s", err, shown)
			}

			// The check task that needed it goes on, and a copy named as the
			// finder there may check.
			waitFor(t, "the check task to start", func() bool { return a.BusyWith()["builder-1"] == next })
			var out string
			waitFor(t, "the check", func() bool {
				out, err = a.JunkList("builder-1", []byte(`{"action":"check","list":"all","verdicts":[{"id":"F5","holds":false,"why":"Go needs it"}]}`))
				return err == nil
			})
			if !strings.Contains(out, "Checked 1.") {
				t.Fatal(out)
			}
			out, err = a.JunkList("builder-1", []byte(`{"action":"add","list":"all","findings":[`+finding("a.go", 10, 11, "API has no caller", "delete")+`]}`))
			if err != nil || !strings.Contains(out, "it was judged to stay") {
				t.Fatalf("add of what stays: %v\n%s", err, out)
			}
			out, err = a.JunkList("lead", []byte(`{"action":"file","list":"all","groups":[{"title":"Drop old","ids":["F3"]}]}`))
			if err != nil || !strings.Contains(out, "T-3 Clean-up: Drop old") {
				t.Fatalf("file: %v\n%s", err, out)
			}

			// Only A's Lead is told, by A's own auto mode.
			mode := "Auto mode is off"
			if auto {
				mode = "Auto mode is on"
			}
			var notes []string
			waitFor(t, "the note", func() bool {
				notes = promptsWith(log, "rig-roll: the clean-up all is listed on "+id)
				return len(notes) > 0
			})
			if len(notes) != 1 || !strings.Contains(notes[0], mode) {
				t.Fatalf("notes, want one with %q: %v", mode, notes)
			}
		})
	}
}

func TestAHandedCleanUpSurvivesARestartAndComesOnce(t *testing.T) {
	work := pitest.NewGate(t)
	h, a, b := crewHub(t, false, []pitest.Rule{
		{Match: `Stage "work"`, Reply: "Listed it.", Until: work.File},
		{Match: "Write a short report", Reply: "Report: listed."},
	})
	home, aDir := h.opt.Home, a.Project
	commitFile(t, a.Project, "a.go", slop)
	id := keptTask(t, a, "Find the junk")
	hand(t, h, id)
	listOn(t, b, "T-1", finding("newer.txt", 1, 1, "stale words", "keep"), finding("a.go", 5, 8, "unused", "delete"))

	// A cannot be opened while B finishes, so the list is still on its way.
	h.Close()
	def := filepath.Join(factory.DefDir(aDir), "factory.yaml")
	good, err := os.ReadFile(def)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(def, []byte("broken: ["), 0o644)
	h = startHub(t, crewOptions(home))
	b = h.Factory("b")
	work.Open()
	waitFor(t, "B to finish", func() bool { return item(t, b, "T-1").Ended == factory.EndListed })
	h.Close()
	os.WriteFile(def, good, 0o644)

	// As a stop between the list's save and the task's would leave A: one of
	// the findings is there already.
	l, fs := readList(t, b)
	one := fs[0]
	one["id"], one["by"], one["task"] = "F1", "B "+one["by"].(string), ""
	delete(one, "session")
	l["findings"], l["tasks"] = []any{one}, []string{id}
	writeList(t, a, l)

	h = startHub(t, crewOptions(home))
	a = h.Factory("a")
	listedBack(t, a, id)
	if _, got := readList(t, a); len(got) != 2 || got[0]["what"] != "stale words" || got[1]["what"] != "unused" {
		t.Fatalf("A's list: %+v", got)
	}
	stays, err := os.ReadFile(filepath.Join(a.Project, ".rig-roll", "cleanup", "stays.jsonl"))
	if err != nil || strings.Count(string(stays), "\n") != 1 {
		t.Fatalf("stays: %v\n%s", err, stays)
	}
}

func TestAHandedCleanUpWithCommitsComesBackForReview(t *testing.T) {
	work := pitest.NewGate(t)
	rules := crewRules(0)
	rules[0].Until = work.File
	h, a, b := crewHub(t, false, rules)
	id := keptTask(t, a, "Find the junk and drop it")
	hand(t, h, id)
	listOn(t, b, "T-1", finding("newer.txt", 1, 1, "stale words", "delete"))
	work.Open()
	waitFor(t, "A's merge card", func() bool { return mergeCardOf(item(t, a, id)) != "" })
	if show := gitIn(t, a.Project, "show", item(t, a, id).Branch+":parser.txt"); show != "parser" {
		t.Fatalf("parser.txt = %q", show)
	}
	if _, err := os.Stat(listFile(a)); err == nil {
		t.Fatal("the list came along with a branch")
	}
}

func TestAHandedGoalThatOnlyListsComesBackListed(t *testing.T) {
	split, build, last := pitest.NewGate(t), pitest.NewGate(t), pitest.NewGate(t)
	g := &givingTeam{t: t, split: split, build: build, lead: pitest.NewGate(t)}
	rules := []pitest.Rule{
		{Match: "a team you gave work to", Until: g.lead.File},
		{Match: "rig-roll: the clean-up", Reply: "Noted."},
		{Match: "Add p4 part", Reply: "Listed.", Until: last.File},
	}
	for _, k := range []string{"p1", "p2", "p3"} {
		rules = append(rules, pitest.Rule{Match: "Add " + k + " part", Reply: "Listed.", Until: build.File})
	}
	g.log = pitest.Use(t, append(rules, swarmRules(split, build)...)...)
	g.h = startHub(t, swarmOptions(t.TempDir()))
	project := repo(t)
	commitFile(t, project, "a.go", slop)
	if _, err := g.h.Create(CreateRequest{Name: "A", Project: project, Template: "workers"}); err != nil {
		t.Fatal(err)
	}
	g.a = g.h.Factory("a")
	out, err := g.h.MakeCrew("a", CrewRequest{Name: "Crew", Template: "swarm", Prompt: "Build what you are given."})
	if err != nil {
		t.Fatal(err)
	}
	g.crew = g.h.Factory(out.ID)
	if _, err := g.h.Hand("a", "Crew", nil, "Find the junk", "Find the junk code"); err != nil {
		t.Fatal(err)
	}
	g.id = "T-1"
	g.planned()
	pieces := item(t, g.crew, "T-1").Goal.Pieces
	for i, at := range [][2]int{{1, 1}, {3, 3}, {5, 8}} {
		listOn(t, g.crew, pieces[i].Task, finding("a.go", at[0], at[1], fmt.Sprintf("junk %d", i+1), "delete"))
	}
	build.Open()
	listOn(t, g.crew, pieces[3].Task, finding("a.go", 10, 11, "junk 4", "delete"))
	last.Open()

	listedBack(t, g.a, g.id)
	noBranches(t, g.a)
	noBranches(t, g.crew)
	if _, got := readList(t, g.a); len(got) != 4 {
		t.Fatalf("A's list: %+v", got)
	}
}

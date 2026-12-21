package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestCheckTitle(t *testing.T) {
	for _, c := range []struct {
		in, want string
		ok       bool
	}{
		{"Tasks: the Lead titles each one", "Tasks: the Lead titles each one", true},
		{"  Top bar: one switch with words  ", "Top bar: one switch with words", true},
		{"Lanes: a lane field for every task (design)", "", true},
		{"Gizmo: a new area is allowed", "", true},
		{"the Lead titles each one", "", false},
		{"tasks: lower case area", "", false},
		{"Tasks:no space", "", false},
		{"Tasks: " + strings.Repeat("x", 44), "", false}, // 51 characters
		{"Tasks: " + strings.Repeat("é", 43), "", true},  // 50 characters, more bytes
		{"", "", false},
	} {
		got, err := checkTitle(c.in)
		if (err == nil) != c.ok {
			t.Errorf("%q: err %v", c.in, err)
		}
		if c.want != "" && got != c.want {
			t.Errorf("%q: got %q", c.in, got)
		}
	}
	_, err := checkTitle("Tasks: " + strings.Repeat("x", 44))
	if err == nil || !strings.Contains(err.Error(), "51 characters; at most 50") {
		t.Fatalf("plain words: %v", err)
	}
	_, err = checkTitle("no area")
	if err == nil || !strings.Contains(err.Error(), "does not start with an area") {
		t.Fatalf("plain words: %v", err)
	}
}

func TestParseTitle(t *testing.T) {
	for in, want := range map[string]string{
		"SIZE: normal": "",
		"CRITERIA:\n1. a\nSIZE: normal\nTITLE: Tasks: x": "Tasks: x",
		"**Title:** Chat: a wider box":                   "Chat: a wider box",
		"TITLE: \"Docs: the readme\"":                    "Docs: the readme",
		"TITLE: Hub: old\nthen\nTITLE: Hub: new":         "Hub: new",
	} {
		if got := parseTitle(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	// The criteria end before a TITLE: line.
	if cs, _ := parseCriteria("CRITERIA:\n1. a\nTITLE: Tasks: x"); strings.Join(cs, "|") != "a" {
		t.Fatalf("criteria %q", cs)
	}
}

// The rule's text lives once in the code: title.go.
func TestTheTitleConventionHasOneHome(t *testing.T) {
	n := 0
	var where []string
	filepath.Walk("..", func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || strings.HasSuffix(p, "_test.go") || !(strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".html")) {
			return nil
		}
		b, _ := os.ReadFile(p)
		if c := strings.Count(string(b), "what is different when it is done"); c > 0 {
			n += c
			where = append(where, p)
		}
		return nil
	})
	if n != 1 || !strings.HasSuffix(where[0], "title.go") {
		t.Fatalf("the rule is written %d times: %v", n, where)
	}
	// The size prompt, the brief prompt and the Lead's prompt use it.
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	it := &Item{ID: "T-1", Title: "Make it", Run: &Run{Request: "Make it"}}
	f.mu.Lock()
	size, brief := f.sizePrompt(it), f.briefPrompt(it)
	f.mu.Unlock()
	lead := f.composePrompt(f.member("lead"), f.work)
	for name, p := range map[string]string{"size": size, "brief": brief, "lead": lead} {
		if !strings.Contains(p, titleConvention) {
			t.Errorf("the %s prompt lacks the rule", name)
		}
	}
	if !strings.Contains(size, "TITLE: <title>") || !strings.Contains(size, `Its present title is "Make it"`) {
		t.Fatalf("size prompt:\n%s", size)
	}
}

// A TITLE: line in the size reply renames the task, and the work items and
// brief.md take the new title.
func TestTheSizeTurnTitlesTheTask(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "One file.\nCRITERIA:\n1. new.txt exists\nSIZE: small\nTITLE: Tasks: a new file exists"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "please could you add a file called new.txt to the project", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	c := item(t, f, "T-1")
	if c.Title != "Tasks: a new file exists" || strings.Join(criteriaOf(c), "|") != "new.txt exists" || c.Run.Route != "small" {
		t.Fatalf("title %q criteria %q route %q", c.Title, criteriaOf(c), c.Run.Route)
	}
	if len(c.Edits) != 1 || c.Edits[0].Title != "please could you add a file called new.txt to the project" || c.Edits[0].By != "the Lead" {
		t.Fatalf("history %+v", c.Edits)
	}
	b, _ := os.ReadFile(f.briefPath("T-1"))
	if !strings.HasPrefix(string(b), "# T-1: Tasks: a new file exists, the brief\n") {
		t.Fatalf("brief.md:\n%s", b)
	}
	ws := workItems(f, "T-1", "builder")
	if len(ws) == 0 || ws[0].Title != "Build for Tasks: a new file exists" {
		t.Fatalf("work items %+v", ws)
	}
}

func TestASizeReplyWithoutATitleKeepsIt(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "One file.\nCRITERIA:\n1. new.txt exists\nSIZE: small"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	if c := item(t, f, "T-1"); c.Title != "Add a file" || len(c.Edits) != 0 {
		t.Fatalf("title %q edits %+v", c.Title, c.Edits)
	}
}

// A title that breaks the rule is refused and asked for once more.
func TestABadTitleIsAskedForOnceMore(t *testing.T) {
	for _, c := range []struct {
		name, first, again, want string
	}{
		{"long", "Tasks: " + strings.Repeat("x", 44), "TITLE: Tasks: a new file exists", "Tasks: a new file exists"},
		{"no area", "a new file exists", "**TITLE:** Tasks: a new file exists", "Tasks: a new file exists"},
		{"bad twice", "a new file exists", "TITLE: still no area", "Add a file"},
		{"no line the second time", "a new file exists", "Sorry.", "Add a file"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
			log := pitest.Use(t,
				pitest.Rule{Match: "rig-roll did not take the title", Reply: c.again},
				pitest.Rule{Match: "Is this small?", Reply: "CRITERIA:\n1. new.txt exists\nSIZE: small\nTITLE: " + c.first},
				pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
			)
			f := open(t, dir)
			f.Say("lead", "Add a file", "")
			waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
			it := item(t, f, "T-1")
			if it.Title != c.want || it.Run.Route != "small" || len(it.Run.Criteria) != 1 {
				t.Fatalf("title %q route %q", it.Title, it.Run.Route)
			}
			prompts, _ := leadPrompts(t, log)
			if countIn(prompts, "Is this small?") != 1 || countIn(prompts, "rig-roll did not take the title") != 1 {
				t.Fatalf("%d size turns, %d title turns", countIn(prompts, "Is this small?"), countIn(prompts, "rig-roll did not take the title"))
			}
			for _, p := range prompts {
				if strings.Contains(p, "rig-roll did not take the title") && !strings.Contains(p, titleConvention) {
					t.Fatalf("the second ask lacks the rule:\n%s", p)
				}
			}
			kept := false
			for _, b := range it.Blocks {
				kept = kept || strings.Contains(b.Text, "was refused twice, so it keeps its title")
			}
			if kept != (c.want == "Add a file") {
				t.Fatalf("the refusal line shown: %v", kept)
			}
		})
	}
}

// A started task's title changes through the Lead's task_edit and the
// owner's Edit, with its open work items and brief.md; its text does not.
func TestAStartedTaskCanBeRenamed(t *testing.T) {
	f, _ := heldQueue(t)
	f.mu.Lock()
	t1 := f.items["T-1"]
	t1.Run.Step, t1.Run.Request = "work", "Make alpha"
	f.items["W-1"] = &Item{ID: "W-1", Kind: "work", Parent: "T-1", Member: "builder", State: "open", Title: "Build for Task T-1"}
	f.items["W-2"] = &Item{ID: "W-2", Kind: "work", Parent: "T-1", Member: "analyst", State: "done", Title: "Understand for Task T-1"}
	f.saveItem(f.items["W-1"])
	f.saveItem(f.items["W-2"])
	f.writeBrief(t1, "")
	f.mu.Unlock()

	// Text stays locked, and the refusal says the title can change.
	_, err := f.EditTask("lead", "T-1", "", "Make zeta", "")
	if err == nil || !strings.Contains(err.Error(), "T-1 has already started, so its text is locked. Its title can still be changed.") {
		t.Fatalf("text edit: %v", err)
	}
	if _, err := f.EditTask("lead", "T-1", "Tasks: alpha made", "Make zeta", ""); err == nil {
		t.Fatal("title and text on a started task were taken")
	}
	// The Lead's title must follow the rule.
	if _, err := f.EditTask("lead", "T-1", "alpha made", "", ""); err == nil || !strings.Contains(err.Error(), "does not start with an area") {
		t.Fatalf("bad title: %v", err)
	}
	out, err := f.EditTask("lead", "T-1", "Tasks: alpha made", "", "")
	if err != nil || !strings.Contains(out, `Renamed T-1 to "Tasks: alpha made"`) {
		t.Fatalf("%q %v", out, err)
	}
	it := item(t, f, "T-1")
	if it.Title != "Tasks: alpha made" || it.Run.Request != "Make alpha" || len(it.Edits) != 1 || it.Edits[0].Title != "Task T-1" {
		t.Fatalf("task %q %q %+v", it.Title, it.Run.Request, it.Edits)
	}
	if w := item(t, f, "W-1"); w.Title != "Build for Tasks: alpha made" {
		t.Fatalf("open work item %q", w.Title)
	}
	if w := item(t, f, "W-2"); w.Title != "Understand for Task T-1" {
		t.Fatalf("a finished work item changed: %q", w.Title)
	}
	b, _ := os.ReadFile(f.briefPath("T-1"))
	if !strings.HasPrefix(string(b), "# T-1: Tasks: alpha made, the brief\n") {
		t.Fatalf("brief.md:\n%s", b)
	}

	// The owner may type any title.
	if _, err := f.EditTaskByOwner("T-1", "my own words", ""); err != nil {
		t.Fatal(err)
	}
	if it, w := item(t, f, "T-1"), item(t, f, "W-1"); it.Title != "my own words" || w.Title != "Build for my own words" || it.Run.Request != "Make alpha" {
		t.Fatalf("owner rename: %q %q", it.Title, w.Title)
	}
	if _, err := f.EditTaskByOwner("T-1", "", "Make zeta"); err == nil || !strings.Contains(err.Error(), "Its title can still be changed") {
		t.Fatalf("owner text edit: %v", err)
	}
	// A finished task is not renamed.
	if _, err := f.EditTaskByOwner("T-6", "Tasks: done", ""); err == nil || !strings.Contains(err.Error(), "finished") {
		t.Fatalf("finished: %v", err)
	}
}

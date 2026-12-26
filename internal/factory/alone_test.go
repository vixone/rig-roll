package factory

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
)

// soloTeam is the Solo template on a repository; the worker's settings are
// replaced when front is given.
func soloTeam(t *testing.T, front string) string {
	t.Helper()
	dir := template(t, "solo", true)
	if front != "" {
		os.WriteFile(filepath.Join(DefDir(dir), "workers", "solo", "worker.md"),
			[]byte("---\nworkerRole: foreman\nx-rig-roll:\n"+front+"---\n## Role\n\nYou work alone.\n"), 0o644)
	}
	return dir
}

var (
	othersSaid = regexp.MustCompile(`(?i)\b(reviewer|member|members|copy|copies)\b`)
	// Every tool name with an underscore: all that aloneDrops can lose.
	toolSaid = regexp.MustCompile(`\b[a-z]+_[a-z_]+\b`)
)

func knownTool(name string) bool {
	all := slices.Concat(TeamToolNames, LeadToolNames, GoalToolNames, WebToolNames, []string{"hub_rebuild", "team_new"}, extraToolNames(extraOrder))
	return slices.Contains(all, name)
}

// The prompt of an agent alone names only tools it has, and nothing of a
// Reviewer, other members or copies.
func TestAnAgentAloneHearsOnlyOfWhatItHas(t *testing.T) {
	everything := "  tools: [read, grep, find, ls]\n  extras: [browser, checks, git, design, writing, web, shell]\n"
	for _, c := range []struct {
		name, front     string
		auto, container bool
		web             bool
	}{
		{name: "as the template", web: true},
		{name: "auto, in Docker", auto: true, container: true, web: true},
		{name: "no web", auto: true},
		{name: "a tool list and every extra", front: everything, auto: true, web: true},
		{name: "a tool list, no web and no design", front: everything},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeOwnerPi(t, false, c.web)
			dir := soloTeam(t, c.front)
			f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, CanRebuild: true, Container: c.container, Env: func(string) []string { return nil }})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(f.Close)
			f.mu.Lock()
			f.st.Config.Auto = c.auto
			prompt := f.composePrompt(f.member("solo"), f.work)
			extras := f.extrasOn("solo")
			f.mu.Unlock()
			t.Setenv("RIGROLL_SKIP", strings.Join(aloneDrops, ","))
			t.Setenv("RIGROLL_CAN_REBUILD", "1")
			has := strings.Split(extRunAs(t, true, strings.Join(extras, ","),
				`console.log(Object.keys(tools).join(","));`), ",")
			// extRunAs clears the flag for the other cases; ask again with it.
			has = append(has, "hub_rebuild")
			for _, d := range aloneDrops {
				if slices.Contains(has, d) {
					t.Errorf("registered: %s", d)
				}
			}
			for _, keep := range []string{"ask_owner", "send_file", "note_add", "log_search", "log_add", "task_create", "task_edit", "task_move", "task_list", "task_stop", "team_schedule", "team_task", "team_card"} {
				if !slices.Contains(has, keep) {
					t.Errorf("not registered: %s", keep)
				}
			}
			if c.web && slices.Contains(extras, "web") {
				has = append(has, WebToolNames...)
			}
			for _, n := range toolSaid.FindAllString(prompt, -1) {
				if knownTool(n) && !slices.Contains(has, n) {
					t.Errorf("the prompt names %s, which it does not have", n)
				}
			}
			if said := othersSaid.FindAllStringIndex(prompt, -1); said != nil {
				for _, at := range said {
					t.Errorf("the prompt says: …%s…", prompt[max(at[0]-80, 0):min(at[1]+40, len(prompt))])
				}
			}
			for _, want := range []string{"the only agent of the factory", "## Your role as Lead", "- team_task, team_card:", "- task_create:", "## Your tools from rig-roll", "## What you can do", "Merges go through rig-roll's merge card"} {
				if !strings.Contains(prompt, want) {
					t.Errorf("the prompt misses %q", want)
				}
			}
			if strings.Contains(prompt, "task-writing") {
				t.Error("the prompt names the skill task-writing")
			}
		})
	}
}

// The rule follows the seats: a second one brings the tools and the text
// back at the Lead's next session, and they go again with the last one.
func TestASecondSeatBringsTheTeamToolsBack(t *testing.T) {
	fakeOwnerPi(t, false, false)
	dir := soloTeam(t, "  extras: [writing]\n")
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	f.SetTools("solo", []ToolInfo{{Name: "message_member", Active: true}, {Name: "task_create", Active: true}})

	// next says hello and gives the Pi arguments once they are as wanted.
	next := func(what string, alone bool) {
		t.Helper()
		hello(t, f, "solo")
		var args string
		waitFor(t, what, func() bool {
			args = piArgs(t, dir, "solo")
			return strings.Contains(args, `"skip":"`+strings.Join(aloneDrops, ",")+`"`) == alone
		})
		if strings.Contains(args, "task-writing") == alone {
			t.Errorf("%s: the skill: %s", what, args)
		}
		f.mu.Lock()
		p := f.composePrompt(f.member("solo"), f.work)
		f.mu.Unlock()
		for _, s := range []string{"message_member", "The members:", "team_read", "When the Reviewer's verdict"} {
			if strings.Contains(p, s) == alone {
				t.Errorf("%s: %q in the prompt: %v", what, s, !alone)
			}
		}
		info := roleInfo(t, f, "solo")
		var tools []string
		for _, x := range info.Tools {
			tools = append(tools, x.Name)
		}
		if slices.Contains(tools, "message_member") == alone || !slices.Contains(tools, "task_create") {
			t.Errorf("%s: Settings lists the tools %v", what, tools)
		}
		if slices.Contains(info.Skills, "task-writing") == alone {
			t.Errorf("%s: Settings lists the skills %v", what, info.Skills)
		}
	}
	next("alone", true)

	builder := filepath.Join(DefDir(dir), "workers", "builder")
	os.MkdirAll(builder, 0o755)
	os.WriteFile(filepath.Join(builder, "worker.md"), []byte("---\nworkerRole: implement\n---\n## Role\n\nYou build.\n"), 0o644)
	if err := f.Reload(); err != nil {
		t.Fatal(err)
	}
	next("with a Builder", false)

	if _, err := f.RemoveSeat("owner", "builder", ""); err != nil {
		t.Fatal(err)
	}
	next("alone again", true)
}

// A Lead with other members keeps what it had.
func TestALeadWithMembersKeepsItsTools(t *testing.T) {
	fakeOwnerPi(t, true, true)
	dir := webTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	hello(t, f, "lead")
	args := piArgs(t, dir, "lead")
	if !strings.Contains(args, `"skip":""`) || !strings.Contains(args, "task-writing") {
		t.Errorf("the Lead's args: %s", args)
	}
	for _, n := range append(slices.Clone(TeamToolNames), LeadToolNames...) {
		if !strings.Contains(args, n) {
			t.Errorf("not allowed: %s", n)
		}
	}
	f.mu.Lock()
	p := f.composePrompt(f.member("lead"), f.work)
	f.mu.Unlock()
	for _, s := range []string{leadBlock, "The members:", "- message_member:", "- card_answer:", "- team_read:", "- extra_install:", "another member of the team makes the changes", "rig-roll refuses, in plain words"} {
		if !strings.Contains(p, s) {
			t.Errorf("the Lead's prompt misses %q", s)
		}
	}
}

// Every turn rig-roll can give an agent alone asks only for tools it has.
func TestAnAgentAloneIsAskedOnlyForToolsItHas(t *testing.T) {
	dir := soloTeam(t, "")
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	s := f.def.Blueprint.Root.Stages[0]
	for _, auto := range []bool{false, true} {
		f.mu.Lock()
		f.st.Config.Auto = auto
		card := func(kind, to string) *Decision { return &Decision{ID: "D-1", Kind: kind, To: to, Question: "?"} }
		it := &Item{ID: "T-9", Title: "A thing", Branch: "rig-roll/T-9", Run: &Run{Request: "Do it.", Stage: s.Name, From: "solo", Handover: "Done.",
			Criteria: []Criterion{{Text: "it works"}}, Visits: map[string]int{s.Name: 1}, Base: "main"}}
		failed := f.failedCard(it, "git said no")
		failed.ID = "D-2"
		it.Decisions = []*Decision{card("ask", "lead"), card("merge", "lead")}
		f.items[it.ID] = it
		clash := *it
		run := *it.Run
		run.Conflict = &ConflictFix{Target: "main", Files: []string{"a.go"}, Problem: "markers left"}
		clash.Run = &run
		turns := map[string]string{
			"conflict":      f.conflictPrompt(&clash, s, &Item{ID: "S-2", Member: "solo"}),
			"after a clash": f.merger() + " merged it",
			"brief":         f.briefPrompt(it),
			"stage":         f.stagePrompt(it, s, &Item{ID: "S-1", Member: "solo"}),
			"gate":          f.gatePrompt(it, s, ofs.Gate{Name: "ok", Prompt: "Is it right?"}),
			"route":         f.routePrompt(it, s.Name, nil),
			"report":        f.reportPrompt(it),
			"accept":        f.acceptPrompt(it),
			"card":          f.cardPrompt(it, card("ask", "lead")),
			"merge card":    f.cardPrompt(it, card("merge", "lead")),
			"diverged card": f.cardPrompt(it, card("diverged", "lead")),
			"failed merge":  f.cardPrompt(it, failed),
			"stuck":         f.stuckText(it, card("merge", "lead"), "No check ran.", time.Now()),
			"task_list":     strings.Join(f.cardsList(), "\n"),
			"backlog":       f.judgeAsk([]*Item{it}),
		}
		delete(f.items, it.ID)
		f.mu.Unlock()
		turns["retro"] = f.retroPrompt(Retro{}, now(), "## Solo\n\nN-1: a note\n") // takes f.mu itself
		for name, p := range turns {
			for _, n := range toolSaid.FindAllString(p, -1) {
				if slices.Contains(aloneDrops, n) {
					t.Errorf("%s turn, auto %v, asks for %s", name, auto, n)
				}
			}
			if strings.Contains(p, "Reviewer") || strings.Contains(p, "to the Builder") || strings.Contains(p, "the Builder merged") {
				t.Errorf("%s turn, auto %v:\n%s", name, auto, p)
			}
		}
		if !strings.Contains(turns["task_list"], "answer it with team_card") || !strings.Contains(turns["stuck"], "answer the card (team_card)") {
			t.Errorf("auto %v: %q %q", auto, turns["task_list"], turns["stuck"])
		}
	}
}

// With auto mode on, a chat message still ends at the merge card: criteria,
// the work, the check and the Lead's own judgement.
func TestAnAgentAloneTakesATaskToTheMergeCard(t *testing.T) {
	dir := soloTeam(t, "")
	pitest.Use(t,
		pitest.Rule{Match: "VERDICT: accept", Reply: "Fine.\n1: met – seen in the diff\nVERDICT: accept"},
		pitest.Rule{Match: `Stage "work"`, Reply: "Built it.", Write: &pitest.Write{Path: dir + "/.rig-roll/tasks/T-1/new.txt", Text: "new\n"}},
		pitest.Rule{Match: "CRITERIA:", Reply: "CRITERIA:\n1. new.txt is there"},
	)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	auto, check := true, "test -f new.txt"
	if err := f.PatchConfig(ConfigPatch{Auto: &auto, Check: &check}); err != nil {
		t.Fatal(err)
	}
	f.Say("solo", "Add a file", "")
	cardShown(t, f, "T-1", "merge")
	c := item(t, f, "T-1").Run.Criteria
	if len(c) != 1 || c[0].Mark != "met" {
		t.Errorf("criteria: %+v", c)
	}
}

package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
	"rigroll/internal/usage"
)

const (
	runLine  = "- Run go test ./... before you hand over."
	keepLine = "- Keep changes small."
	rule1    = "- Run the tests at most once per stage."
	rule2    = "- Never run the whole suite."
	answer2  = "- Answer the owner quickly."
)

// slimProject is a team whose Builder and Lead have prompts with doubled
// lines.
func slimProject(t *testing.T) string {
	t.Helper()
	dir := project(t, linear, "analyst:spec", "builder:implement")
	for name, c := range map[string][2]string{
		"lead":    {"foreman", "## Role\n\nYou are lead.\n\n## What it does\n\n- Answer the owner.\n" + answer2 + "\n"},
		"builder": {"implement", "## Role\n\nYou are builder.\n\n## What it does\n\n" + runLine + "\n" + keepLine + "\n\n## Rules\n\n" + rule1 + "\n" + rule2 + "\n"},
	} {
		if err := os.WriteFile(filepath.Join(DefDir(dir), "workers", name, "worker.md"), []byte("---\nworkerRole: "+c[0]+"\n---\n"+c[1]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func slimReply(prompts string, proposals ...string) string {
	return "```json\n{\"proposals\": [" + strings.Join(proposals, ", ") + "], \"last\": \"None.\", \"prompts\": " + prompts + "}\n```"
}

func cut(section, old, new string) string {
	return fmt.Sprintf(`{"section": %q, "old": %s, "new": %s, "why": "a later rule overrides it"}`, section, quoted(old), quoted(new))
}

func builderCuts(cuts ...string) string {
	return `{"builder": {"cut": [` + strings.Join(cuts, ", ") + `]}}`
}

var doesCut = builderCuts(cut("does", runLine, ""))

func prompt(t *testing.T, f *Factory, member string) string {
	t.Helper()
	b, err := os.ReadFile(f.workerPath(member))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// slimmed waits for the retro's entry and the end of its writing.
func slimmed(t *testing.T, f *Factory, n int) LogEntry {
	t.Helper()
	es := retroEntries(t, f, n)
	waitFor(t, "the cuts to end", func() bool { r := retroState(f); return r.Clean == nil && r.Slim == nil })
	return es[0]
}

func promptCopies(t *testing.T, f *Factory) []string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(f.dir, "backups", "prompts-*"))
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}

func TestTheRetroShowsEachSeatsPromptAndUses(t *testing.T) {
	f := heldOpen(t, slimProject(t))
	skill := filepath.Join(t.TempDir(), "guide", "SKILL.md")
	os.MkdirAll(filepath.Dir(skill), 0o755)
	if err := os.WriteFile(skill, []byte("---\nname: guide\ndescription: How to guide.\n---\nGuide.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	ms := f.st.Members["builder"]
	if ms == nil {
		ms = &MemberState{}
		f.st.Members["builder"] = ms
	}
	ms.Skills = map[string]string{"guide": skill}
	ms.Tools = []ToolInfo{{Name: "bash", Description: "Run a command.", Active: true}, {Name: "edit", Description: "Edit.", Active: true}, {Name: "grep", Active: false}}
	f.mu.Unlock()
	at := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	dir := filepath.Join(f.dir, "sessions")
	os.MkdirAll(dir, 0o755)
	lines := `{"type":"message","timestamp":"` + at + `","message":{"role":"assistant","content":[{"type":"toolCall","name":"read","arguments":{"path":"` + filepath.ToSlash(skill) + `"}}],"usage":{"input":1,"cost":{"total":0.1}}}}` + "\n" +
		`{"type":"message","timestamp":"` + at + `","message":{"role":"toolResult","toolName":"bash","content":[]}}` + "\n" +
		`{"type":"message","timestamp":"` + at + `","message":{"role":"user","content":"hi"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "2026-12-01T00-00-00-000Z_test-builder-1.jsonl"), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	list, sums := f.slimList(retro{}, now())
	_, builder, _ := strings.Cut(list, "### builder (")
	for _, want := range []string{
		"What it does (does) ", "Rules (rules) ", "- rig-roll's text: ",
		"guide (", "used 1×)", "bash (", "edit (", "not used)",
		"#### builder: What it does\n\n" + runLine + "\n" + keepLine,
	} {
		if !strings.Contains(builder, want) {
			t.Errorf("the builder's part has no %q:\n%s", want, builder)
		}
	}
	if strings.Contains(list, "grep") || strings.Contains(list, rule1) {
		t.Error("an inactive tool, or the Rules a second time")
	}
	for _, want := range []string{"### lead (", "#### lead: What it does", "Rare use alone is no reason", "only a change to rig-roll shortens it", "Cutting nothing is a valid answer", "not known before its first start", "### What the last retro cut\n\nNothing."} {
		if !strings.Contains(list, want) {
			t.Errorf("no %q in the list", want)
		}
	}
	if len(sums["builder"]) != len(Sections) {
		t.Errorf("sums %v", sums)
	}
	// A summary from before rig-roll noted reads says nothing about skills.
	old := usage.Session{ID: "test-builder", Last: time.Now().Add(-time.Hour), Results: []usage.Result{}}
	if err := store.WriteJSON(filepath.Join(f.dir, usageArchive, "2026-12-01T00-00-00-000Z_test-builder.json"), old); err != nil {
		t.Fatal(err)
	}
	list, _ = f.slimList(retro{}, now())
	if !strings.Contains(list, "used at least 1×)") {
		t.Errorf("with an old summary:\n%s", list)
	}
	os.Remove(filepath.Join(dir, "2026-12-01T00-00-00-000Z_test-builder-1.jsonl"))
	if list, _ = f.slimList(retro{}, now()); !strings.Contains(list, "uses not known)") || strings.Contains(list, "used 1×)") {
		t.Errorf("with only an old summary:\n%s", list)
	}
}

// The Builder's line goes, and a tool and a skill are off, with no card and
// without its Pi starting again.
func TestARetroCutsAMembersPromptWithoutACardOrARestart(t *testing.T) {
	reply := slimReply(`{"builder": {"cut": [`+cut("does", runLine, "")+`], "off": [{"skill": "slop-check", "why": "it cleans up nothing here"}]}}`, proposal(taskChange))
	log := pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: reply})
	f := openTeam(t, slimProject(t))
	t.Cleanup(f.Close)
	n := &noteTeam{Factory: f, t: t, log: log, prompts: map[string]string{}}
	n.turn("builder")
	f.RetroNow()
	e := slimmed(t, f, 1)
	if again, _ := n.turn("builder"); again {
		t.Error("the Builder's Pi started again")
	}
	got := prompt(t, f, "builder")
	if strings.Contains(got, runLine) || !strings.Contains(got, keepLine) || !strings.HasPrefix(got, "---\nworkerRole: implement\n---\n") {
		t.Errorf("prompt:\n%s", got)
	}
	f.mu.Lock()
	composed, off := f.composePrompt(f.member("builder"), f.work), f.toolsOff("builder")
	f.mu.Unlock()
	if strings.Contains(composed, runLine) || !slices.Contains(off, "skill:slop-check") {
		t.Errorf("off %v, composed:\n%s", off, composed)
	}
	if len(retroCards(f)) != 1 { // the proposal's
		t.Errorf("%d cards", len(retroCards(f)))
	}
	dirs := promptCopies(t, f)
	if len(dirs) != 1 {
		t.Fatalf("copies %v", dirs)
	}
	if b, err := os.ReadFile(filepath.Join(dirs[0], "builder.md")); err != nil || !strings.Contains(string(b), runLine) {
		t.Errorf("the copy: %v %s", err, b)
	}
	for _, want := range []string{"Prompts, in estimated tokens: ", "Builder ", "→", "Cut at once: Builder: cut from What it does: “" + runLine + "”; Builder: switched off the skill slop-check."} {
		if !strings.Contains(e.Why, want) {
			t.Errorf("no %q in the entry:\n%s", want, e.Why)
		}
	}
	msgs := 0
	for _, ev := range f.Since(0) {
		if strings.HasPrefix(ev.Text, "Retro 1, the prompts.") {
			msgs++
			for _, want := range []string{"Builder: about ", " → ", "cut from What it does", "To put something back", ".rig-roll/backups/prompts-"} {
				if !strings.Contains(ev.Text, want) {
					t.Errorf("no %q in the message:\n%s", want, ev.Text)
				}
			}
		}
	}
	if msgs != 1 {
		t.Errorf("%d messages", msgs)
	}
	if r := retroState(f); len(r.Cuts) != 2 || !r.Cuts[0].Done || r.Cuts[0].ID != "K-1-1" {
		t.Errorf("cuts %+v", r.Cuts)
	}
}

func TestNoCopyNoPromptCut(t *testing.T) {
	dir := slimProject(t)
	pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: slimReply(doesCut)})
	f := open(t, dir)
	if err := os.WriteFile(filepath.Join(f.dir, "backups"), []byte("in the way"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := prompt(t, f, "builder")
	f.RetroNow()
	e := slimmed(t, f, 1)
	const why = "nothing changed, because the copy could not be saved first"
	if prompt(t, f, "builder") != before || !said(f, why) || said(f, "To put something back") || !strings.Contains(e.Why, why) {
		t.Errorf("entry %q", e.Why)
	}
	if r := retroState(f); r.Cuts[0].Done || r.Cuts[0].Failed == "" {
		t.Errorf("cuts %+v", r.Cuts)
	}
}

func TestARestartEndsThePromptCut(t *testing.T) {
	for _, step := range []string{"prompts copy", "prompts write builder", "prompts say", "log", "say", "end"} {
		t.Run(step, func(t *testing.T) {
			dir := slimProject(t)
			pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: slimReply(doesCut, proposal(taskChange))})
			hit := make(chan bool, 1)
			cleanCut = func(s string) bool {
				if s == step {
					hit <- true
				}
				return s == step
			}
			t.Cleanup(func() { cleanCut = nil })
			f := open(t, dir)
			f.RetroNow()
			<-hit
			f.Close()
			cleanCut = nil
			g := heldOpen(t, dir)
			if r := retroState(g); r.Clean != nil || r.Slim != nil {
				t.Fatal("the cut still waits")
			}
			if strings.Contains(prompt(t, g, "builder"), runLine) {
				t.Error("not cut")
			}
			dirs := promptCopies(t, g)
			if len(dirs) != 1 {
				t.Fatalf("copies %v", dirs)
			}
			if b, _ := os.ReadFile(filepath.Join(dirs[0], "builder.md")); !strings.Contains(string(b), runLine) {
				t.Errorf("the copy is not from before:\n%s", b)
			}
			retroEntries(t, g, 1)
			msgs := 0
			for _, ev := range g.Since(0) {
				if strings.HasPrefix(ev.Text, "Retro 1, the prompts.") {
					msgs++
				}
			}
			if msgs != 1 || len(retroCards(g)) != 1 {
				t.Errorf("%d messages, %d cards", msgs, len(retroCards(g)))
			}
		})
	}
}

// Each part that cannot be read costs neither of the others.
func TestABadPromptsPartCostsNothingElse(t *testing.T) {
	bad := func(part string) string { return slimReply(`{"builder": `+part+`}`, proposal(taskChange)) }
	note := `{"lead": {"remove": ["N-1"]}}`
	both := func(notes, prompts string, proposals string) string {
		return "```json\n{\"proposals\": " + proposals + ", \"notes\": " + notes + ", \"prompts\": " + prompts + "}\n```"
	}
	good := "[" + proposal(taskChange) + "]"
	for name, c := range map[string]struct {
		reply, told string
		cards       int
		cut, notes  bool
	}{
		"broken prompts":   {both(note, `{"builder": {"cut": [}`, good), "the whole prompts part", 1, false, true},
		"broken notes":     {both(`{"lead": {"remove": ["N-1"}}`, doesCut, good), "", 1, true, false},
		"broken proposals": {both(note, doesCut, "[}"), "", 0, true, true},
		"no proposals":     {"```json\n{\"notes\": " + note + ", \"prompts\": " + doesCut + "}\n```", "", 0, true, true},
		"unknown tool":     {bad(`{"cut": [` + cut("does", runLine, "") + `], "off": [{"tool": "nosuch", "why": "x"}]}`), `it has no tool "nosuch"`, 1, false, false},
		"unknown skill":    {bad(`{"off": [{"skill": "nosuch", "why": "x"}]}`), `it has no skill "nosuch"`, 1, false, false},
		"longer new":       {bad(`{"cut": [` + cut("does", keepLine, keepLine+" Very small.") + `]}`), "new has to be shorter than old", 1, false, false},
		"not whole lines":  {bad(`{"cut": [` + cut("does", "Run go test", "") + `]}`), "exactly once", 1, false, false},
		"no why":           {bad(`{"cut": [{"section": "does", "old": ` + quoted(runLine) + `, "new": ""}]}`), "a cut needs old and why", 1, false, false},
		"unknown field":    {bad(`{"cuts": []}`), `unknown field "cuts"`, 1, false, false},
		"no such member":   {slimReply(`{"painter": {}}`, proposal(taskChange)), `"painter", because the team has no such member`, 1, false, false},
		"an emptied file":  {slimReply(`{"analyst": {"cut": [`+cut("role", "You are analyst.", "")+`]}}`, proposal(taskChange)), "no prompt at all", 1, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := slimProject(t)
			pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: c.reply})
			f := open(t, dir)
			putNotes(t, f, "lead", 2)
			before := prompt(t, f, "builder")
			f.RetroNow()
			e := slimmed(t, f, 1)
			if got := prompt(t, f, "builder"); (got != before) != c.cut {
				t.Errorf("cut %v:\n%s", c.cut, got)
			}
			if got := noteIDs(f.Notes("lead")); (got == "N-2") != c.notes {
				t.Errorf("notes %s", got)
			}
			if n := len(retroCards(f)); n != c.cards {
				t.Errorf("%d cards, entry %q", n, e.Why)
			}
			if c.told != "" && (!strings.Contains(toldLead(f), c.told) || !strings.Contains(e.Why, "Left out of the prompt cuts: ") || !said(f, c.told)) {
				t.Errorf("told %q, entry %q", toldLead(f), e.Why)
			}
		})
	}
}

func TestASectionChangedSinceTheTurnIsNotCut(t *testing.T) {
	dir := slimProject(t)
	gate := pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: slimReply(doesCut), Until: gate.File})
	f := open(t, dir)
	f.RetroNow()
	waitFor(t, "the turn", func() bool { return len(sentTo(t, log, retroMatch)) == 1 })
	changed := strings.Replace(prompt(t, f, "builder"), keepLine, "- Keep changes tiny.", 1)
	if err := os.WriteFile(f.workerPath("builder"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	gate.Open()
	e := slimmed(t, f, 1)
	if prompt(t, f, "builder") != changed || !strings.Contains(e.Why, "section does changed") {
		t.Errorf("entry %q", e.Why)
	}
}

func cutsDecision(t *testing.T, f *Factory) *Decision {
	t.Helper()
	for _, d := range retroCards(f) {
		if d.Action == cutsCard {
			return d
		}
	}
	t.Fatal("no card about prompts")
	return nil
}

func decisionNow(f *Factory, id string) Decision {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, d := f.findDecision(id)
	return *d
}

func TestRulesAndTheLeadsPromptChangeOnlyByTheOwnersYes(t *testing.T) {
	reply := slimReply(`{"builder": {"cut": [`+cut("rules", rule1, "")+`]}, "lead": {"cut": [`+cut("does", answer2, "")+`]}}`, proposal(taskChange))
	for _, answer := range []string{"yes", "stale", "no"} {
		t.Run(answer, func(t *testing.T) {
			dir := slimProject(t)
			log := pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: reply})
			f := open(t, dir)
			auto := true
			if err := f.PatchConfig(ConfigPatch{Auto: &auto}); err != nil {
				t.Fatal(err)
			}
			builder, lead := prompt(t, f, "builder"), prompt(t, f, "lead")
			f.RetroNow()
			e := slimmed(t, f, 1)
			if prompt(t, f, "builder") != builder || prompt(t, f, "lead") != lead || len(retroCards(f)) != 2 {
				t.Fatalf("changed without a Yes, or %d cards", len(retroCards(f)))
			}
			d := cutsDecision(t, f)
			if d.Question != "Shorten Lead's prompt and Builder's Rules as the details show?" || d.Why == "" || d.Yes == "" || d.No == "" || d.Answer != "" {
				t.Errorf("card %+v", d)
			}
			for _, want := range []string{rule1, answer2, "(none: the lines go)", "Why: a later rule overrides it"} {
				if !strings.Contains(strings.Join(d.Evidence, "\n"), want) {
					t.Errorf("no %q in %q", want, d.Evidence)
				}
			}
			if !strings.Contains(e.Why, "for the owner: ") {
				t.Errorf("entry %q", e.Why)
			}
			if answer == "stale" {
				builder = strings.Replace(builder, rule1, rule1+" Or twice.", 1)
				if err := os.WriteFile(f.workerPath("builder"), []byte(builder), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			yes := "yes"
			if answer == "no" {
				yes = "no"
			}
			if err := f.Answer(d.ID, yes, ""); err != nil {
				t.Fatal(err)
			}
			result := decisionNow(f, d.ID).Result
			changed := !strings.Contains(prompt(t, f, "builder"), rule1+"\n") && !strings.Contains(prompt(t, f, "lead"), answer2)
			switch answer {
			case "yes":
				if !changed || !strings.Contains(result, "Written as the card shows") || len(promptCopies(t, f)) != 1 {
					t.Errorf("result %q", result)
				}
			case "stale":
				if prompt(t, f, "builder") != builder || prompt(t, f, "lead") != lead || !strings.Contains(result, "Nothing was written") || len(promptCopies(t, f)) != 0 {
					t.Errorf("result %q", result)
				}
			case "no":
				if prompt(t, f, "builder") != builder || prompt(t, f, "lead") != lead || !strings.Contains(result, "Nothing was changed") {
					t.Errorf("result %q", result)
				}
				if _, err := f.RetroNow(); err != nil {
					t.Fatal(err)
				}
				slimmed(t, f, 2)
				p := promptsMarked(t, log, "· retro]")
				if last := p[len(p)-1]; !strings.Contains(last, "cut the prompt of Lead and Builder (retro 1)") || !strings.Contains(last, "The owner said No") {
					t.Errorf("the next turn:\n%s", last)
				}
			}
		})
	}
}

// The next retro shows what was cut, and the Lead can put it back where it
// stood.
func TestAPromptCutIsPutBack(t *testing.T) {
	dir := slimProject(t)
	log := pitest.Use(t,
		pitest.Rule{Match: "Retro 2.", Reply: slimReply(`{"builder": {"back": ["K-1-1", "K-1-2"]}}`)},
		pitest.Rule{Match: retroMatch, Reply: slimReply(`{"builder": {"cut": [` + cut("does", runLine, "") + `, ` + cut("does", keepLine, "- Small.") + `]}}`)})
	f := open(t, dir)
	before := ParseSections(prompt(t, f, "builder"))
	f.RetroNow()
	slimmed(t, f, 1)
	if _, err := f.RetroNow(); err != nil {
		t.Fatal(err)
	}
	e := slimmed(t, f, 2)
	p := promptsMarked(t, log, "· retro]")
	for _, want := range []string{"- K-1-1, Builder: cut from What it does: “" + runLine + "”.", "Now: Made.", "before its cuts, ", "since the last retro, and "} {
		if last := p[len(p)-1]; !strings.Contains(last, want) {
			t.Errorf("no %q in the second turn:\n%s", want, last)
		}
	}
	if got := ParseSections(prompt(t, f, "builder")); got["does"] != before["does"] || got["rules"] != before["rules"] {
		t.Errorf("not as before: %q, entry %q", got["does"], e.Why)
	}
}

// Lines cut next to each other come back in their order, whatever order the
// answer names them.
func TestCutsPutBackTogetherKeepTheLinesOrder(t *testing.T) {
	const a, b, c, d = "- First step.", "- Second step.", "- Third step.", "- Fourth step."
	for name, cuts := range map[string][2]string{
		"the one below next":   {b, c},
		"the one above next":   {b, a},
		"the two from the top": {a, b},
	} {
		t.Run(name, func(t *testing.T) {
			dir := slimProject(t)
			body := "---\nworkerRole: implement\n---\n## Role\n\nYou are builder.\n\n## What it does\n\n" + strings.Join([]string{a, b, c, d}, "\n") + "\n"
			if err := os.WriteFile(filepath.Join(DefDir(dir), "workers", "builder", "worker.md"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			pitest.Use(t,
				pitest.Rule{Match: "Retro 2.", Reply: slimReply(`{"builder": {"back": ["K-1-1", "K-1-2"]}}`)},
				pitest.Rule{Match: retroMatch, Reply: slimReply(builderCuts(cut("does", cuts[0], ""), cut("does", cuts[1], "")))})
			f := open(t, dir)
			before := ParseSections(prompt(t, f, "builder"))["does"]
			f.RetroNow()
			slimmed(t, f, 1)
			if _, err := f.RetroNow(); err != nil {
				t.Fatal(err)
			}
			e := slimmed(t, f, 2)
			if got := ParseSections(prompt(t, f, "builder"))["does"]; got != before {
				t.Errorf("got %q, want %q, entry %q", got, before, e.Why)
			}
		})
	}
}

// A Yes that a restart kept from being recorded still says what was not
// written.
func TestAFailedCardWriteIsSaidAfterARestart(t *testing.T) {
	dir := slimProject(t)
	pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: slimReply(builderCuts(cut("rules", rule1, "")))})
	f := open(t, dir)
	f.RetroNow()
	slimmed(t, f, 1)
	d := cutsDecision(t, f)
	if err := os.WriteFile(filepath.Join(f.dir, "backups"), []byte("in the way"), 0o644); err != nil {
		t.Fatal(err)
	}
	cleanCut = func(s string) bool { return s == "prompts say" }
	t.Cleanup(func() { cleanCut = nil })
	if err := f.Answer(d.ID, "yes", ""); err == nil {
		t.Fatal("the Yes was recorded")
	}
	f.Close()
	cleanCut = nil
	g := heldOpen(t, dir)
	if err := g.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if got := decisionNow(g, d.ID).Result; !strings.Contains(got, "nothing changed, because") || strings.Contains(got, "Written as the card shows") {
		t.Errorf("result %q", got)
	}
}

func TestAnAgentAloneGetsEveryCutOnTheCard(t *testing.T) {
	dir := soloTeam(t, "")
	path := filepath.Join(DefDir(dir), "workers", "solo", "worker.md")
	os.WriteFile(path, []byte("---\nworkerRole: foreman\n---\n## Role\n\nYou work alone.\n\n## What it does\n\n"+runLine+"\n"+keepLine+"\n"), 0o644)
	pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: slimReply(`{"solo": {"cut": [` + cut("does", runLine, "") + `]}}`)})
	f := open(t, dir)
	before := prompt(t, f, "solo")
	f.RetroNow()
	slimmed(t, f, 1)
	if d := cutsDecision(t, f); prompt(t, f, "solo") != before || strings.Contains(d.Why, "Lead") || len(promptCopies(t, f)) != 0 {
		t.Errorf("card %+v", d)
	}
}

// Copies of the prompts go after 90 days too; the newest stays.
func TestPromptCopiesGoAfterNinetyDaysButTheNewestStays(t *testing.T) {
	f, _ := team(t)
	b := func(name string) string { return filepath.Dir(put(t, f, "backups/"+name+"/lead.md", "x", 0)) }
	old, newest := b("prompts-20261001T000000Z-3"), b("prompts-20261120T000000Z-4")
	notes := b("notes-20261001T000000Z-3")
	at(t, time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC))
	want(t, tidy(t, f), "backups/prompts-20261001T000000Z-3")
	gone(t, old)
	there(t, newest, notes)
}

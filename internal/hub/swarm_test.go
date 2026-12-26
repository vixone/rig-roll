package hub

// The Swarm crew template: what its team starts with, and a goal's whole road
// with a stand-in model, one the owner gives it and one a linked team hands
// over.

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/gittest"
	"rigroll/internal/pirun/pitest"
)

func swarmOptions(home string) Options {
	opt := Options{Home: home, Order: []string{"workers", "swarm"}, Templates: map[string]fs.FS{}}
	for _, id := range opt.Order {
		opt.Templates[id] = os.DirFS("../../templates/" + id)
	}
	opt.Projects = filepath.Join(home, "projects")
	return opt
}

func swarmHub(t *testing.T, opt Options) *Hub {
	t.Helper()
	h, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	h.Start()
	return h
}

func repo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	dir := t.TempDir()
	gittest.Repo(t, dir)
	return dir
}

// startsWith says whether the team has the Swarm crew's limit and cap, or the
// usual ones.
func startsWith(t *testing.T, f *factory.Factory, swarm bool) {
	t.Helper()
	cfg := f.Config()
	limit := factory.DefaultSpendLimit
	if swarm {
		limit = 150
	}
	got := factory.DefaultSpendLimit
	if cfg.SpendLimit != nil {
		got = *cfg.SpendLimit
	}
	if got != limit {
		t.Errorf("%s: daily limit %v, want %v", f.Name, got, limit)
	}
	if swarm && (cfg.TeamCap == nil || *cfg.TeamCap != 11) {
		t.Errorf("%s: team cap %v, want 11", f.Name, cfg.TeamCap)
	}
}

func TestOnlyTheSwarmTemplateStartsWithAHigherLimit(t *testing.T) {
	pitest.Use(t)
	h := swarmHub(t, swarmOptions(t.TempDir()))
	for id, want := range map[string]float64{"swarm": 150, "workers": 0} {
		p, err := h.Preview(CreateRequest{Template: id})
		if err != nil || p.Limit != want || (p.LimitWhy != "") != (want != 0) {
			t.Errorf("preview of %s: limit %v %q %v", id, p.Limit, p.LimitWhy, err)
		}
		i := slices.IndexFunc(h.Templates(), func(x Template) bool { return x.ID == id })
		if got := h.Templates()[i].Limit; got != want {
			t.Errorf("template %s lists the limit %v", id, got)
		}
	}
	dir := repo(t)
	out, err := h.Create(CreateRequest{Name: "Swarm", Project: dir, Template: "swarm"})
	if err != nil {
		t.Fatal(err)
	}
	startsWith(t, h.Factory(out.ID), true)
	if !strings.Contains(strings.Join(out.Notes, " "), "The daily limit is $150.") {
		t.Errorf("notes %q", out.Notes)
	}
	def := h.Factory(out.ID).Def()
	if w := def.Workers["worker"]; len(def.Workers) != 2 || w.Lowest != 1 || w.Highest != 10 || !def.Goals {
		t.Errorf("members %d, worker %d to %d, goals %v", len(def.Workers), w.Lowest, w.Highest, def.Goals)
	}

	// A folder of the owner's own cannot raise the limit, and the card of a
	// builder chat names the template it was written from.
	swarm, _ := filepath.Abs("../../templates/swarm")
	imported := CreateRequest{Name: "Imported", Project: repo(t), SpecDir: swarm}
	if p, err := h.Preview(imported); err != nil || p.Limit != 0 {
		t.Errorf("preview of an import: %+v %v", p, err)
	}
	out, err = h.Create(imported)
	if err != nil {
		t.Fatal(err)
	}
	startsWith(t, h.Factory(out.ID), false)
	built := CreateRequest{Name: "Built", Project: repo(t), SpecDir: swarm, Builtin: "swarm", FitCap: true}
	if p, err := h.Preview(built); err != nil || p.Limit != 150 {
		t.Errorf("preview of a builder's card: %+v %v", p, err)
	}
	out, err = h.Create(built)
	if err != nil {
		t.Fatal(err)
	}
	startsWith(t, h.Factory(out.ID), true)

	// What the folder's earlier team saved stays.
	dir = repo(t)
	out, err = h.Create(CreateRequest{Name: "Earlier", Project: dir, Template: "workers"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Remove(out.ID); err != nil {
		t.Fatal(err)
	}
	again := CreateRequest{Name: "Later", Project: dir, Template: "swarm"}
	if p, err := h.Preview(again); err != nil || p.Limit != 0 {
		t.Errorf("preview over an earlier team: %+v %v", p, err)
	}
	out, err = h.Create(again)
	if err != nil {
		t.Fatal(err)
	}
	startsWith(t, h.Factory(out.ID), false)
}

// promptsWith are the prompts in the stand-in's log that hold text.
func promptsWith(log, text string) (out []string) {
	b, _ := os.ReadFile(log)
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, `"type":"prompt"`) && strings.Contains(line, text) {
			out = append(out, line)
		}
	}
	return out
}

// noReviewTurn fails unless the Lead judged the goal once, was told of no
// review there, and no review stage ran.
func noReviewTurn(t *testing.T, log string) {
	t.Helper()
	judged := promptsWith(log, "Then judge each criterion")
	// A handed goal's request says what the giving team does with the branch
	// (handed.go): that is the other team's review, not one of this goal.
	if len(judged) != 1 || strings.Contains(strings.ToLower(strings.Replace(judged[0], "they review, check and merge it", "", 1)), "review") {
		t.Errorf("%d report turns: %v", len(judged), judged)
	}
	if n := len(promptsWith(log, `Stage \"review\"`)); n != 0 {
		t.Errorf("%d review turns", n)
	}
}

// swarmRules are the stand-in's turns for a goal of four pieces, p4 needing
// p1. The split turn waits for split, p1 to p3 for build.
func swarmRules(split, build pitest.Gate) []pitest.Rule {
	rules := []pitest.Rule{
		{Match: "Split it into pieces", Reply: "Filed.", Until: split.File},
		{Match: "Then judge each criterion", Reply: "Report: the four parts are built.\n1: met – seen.\n2: met – seen.\n3: met – seen.\n4: met – seen."},
	}
	for i := 4; i >= 1; i-- {
		k := fmt.Sprintf("p%d", i)
		r := pitest.Rule{Match: "Add " + k + " part", Reply: "Built it.", Write: &pitest.Write{Path: k + ".txt", Text: k + "\n"}}
		if i < 4 {
			r.Until = build.File
		}
		rules = append(rules, r)
	}
	return rules
}

// fileSplit files the pieces and returns the plan card that asks about them.
func fileSplit(t *testing.T, f *factory.Factory, split pitest.Gate) string {
	t.Helper()
	filePieces(t, f, split)
	return cardOf(t, f, "T-1", "plan")
}

// filePieces waits for the Lead's split turn on the goal T-1 and files the
// four pieces. A goal no team handed over then starts by itself: a swarm
// crew is on auto mode.
func filePieces(t *testing.T, f *factory.Factory, split pitest.Gate) {
	t.Helper()
	var pieces []factory.Piece
	for i := 1; i <= 4; i++ {
		k := fmt.Sprintf("p%d", i)
		p := factory.Piece{Key: k, Title: "Add " + k + " part", What: "Write " + k + ".txt.", Done: k + ".txt holds a line.", Files: []string{k + ".txt"}}
		if i == 4 {
			p.Needs = []string{"p1"}
		}
		pieces = append(pieces, p)
	}
	waitFor(t, "the split turn", func() bool {
		_, err := f.GoalSplit("lead", "T-1", pieces)
		return err == nil
	})
	split.Next()
}

func cardOf(t *testing.T, f *factory.Factory, id, kind string) string {
	t.Helper()
	var card string
	waitFor(t, "the "+kind+" card of "+id, func() bool {
		for _, d := range item(t, f, id).Decisions {
			if d.Kind == kind && d.Answer == "" && !d.Withdrawn {
				card = d.ID
			}
		}
		return card != ""
	})
	return card
}

func yes(t *testing.T, f *factory.Factory, card string) {
	t.Helper()
	if err := f.AnswerWith(card, "yes", "", false); err != nil {
		t.Fatal(err)
	}
}

// pieces waits until the goal's pieces stand as said: p1 to p3 at work side
// by side, and p4 not started, since it needs p1.
func atWorkSideBySide(t *testing.T, f *factory.Factory) {
	t.Helper()
	var ids []string
	waitFor(t, "p1 to p3 at work and p4 waiting", func() bool {
		goal := item(t, f, "T-1")
		if goal.Goal == nil || len(goal.Goal.Pieces) != 4 || goal.Goal.Pieces[3].Task == "" {
			return false
		}
		ids = nil
		for _, p := range goal.Goal.Pieces {
			ids = append(ids, p.Task)
		}
		for _, id := range ids[:3] {
			if item(t, f, id).Lane != "work" {
				return false
			}
		}
		return true
	})
	if p4 := item(t, f, ids[3]); p4.Lane != factory.LaneBlocked || !slices.Contains(p4.Needs, ids[0]) {
		t.Fatalf("p4 is in %s and needs %v", p4.Lane, p4.Needs)
	}
}

// hasParts fails unless ref in dir holds the four pieces' files.
func hasParts(t *testing.T, dir, ref string) {
	t.Helper()
	for i := 1; i <= 4; i++ {
		k := fmt.Sprintf("p%d", i)
		if got := gitIn(t, dir, "show", ref+":"+k+".txt"); got != k {
			t.Errorf("%s:%s.txt = %q", ref, k, got)
		}
	}
}

func TestAGoalGivenToASwarmCrewGoesToOneMergeCardAndTheMerge(t *testing.T) {
	split, build := pitest.NewGate(t), pitest.NewGate(t)
	report := pitest.NewGate(t)
	rules := swarmRules(split, build)
	rules[1].Until = report.File // the Lead's report turn
	log := pitest.Use(t, rules...)
	h := swarmHub(t, swarmOptions(t.TempDir()))
	out, err := h.Create(CreateRequest{Name: "Swarm", Project: repo(t), Template: "swarm"})
	if err != nil {
		t.Fatal(err)
	}
	f := h.Factory(out.ID)
	if s := f.Def().Blueprint.Root.Stages; len(s) != 1 || s[0].Name != "work" || len(s[0].To) != 1 || s[0].To[0].Stage != "end" {
		t.Fatalf("stages %v", s)
	}
	// The check notes which of the goal's parts each of its runs saw.
	ran := filepath.Join(t.TempDir(), "ran")
	check := "echo $(ls p*.txt) >>'" + ran + "'"
	if err := f.PatchConfig(factory.ConfigPatch{Check: &check}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Build the whole thing", "")
	filePieces(t, f, split)
	atWorkSideBySide(t, f)
	runsBefore, _ := os.ReadFile(ran)
	build.Open()
	waitFor(t, "the Lead's report turn", func() bool { return len(promptsWith(log, "Then judge each criterion")) == 1 })
	after, _ := os.ReadFile(ran)
	// p4's own check and the goal's saw all four parts; the goal's is last.
	if n := strings.Count(string(after)[len(runsBefore):], "p1.txt p2.txt p3.txt p4.txt\n"); n < 2 {
		t.Errorf("checks before the report: %q", after)
	}
	for _, d := range item(t, f, "T-1").Decisions {
		if d.Kind == "merge" {
			t.Error("a merge card before the Lead judged")
		}
	}
	report.Open()
	card := cardOf(t, f, "T-1", "merge")
	for _, d := range item(t, f, "T-1").Decisions {
		if d.ID == card && (d.Check == nil || !d.Check.OK || d.Check.Command != check) {
			t.Errorf("the card's check %+v", d.Check)
		}
	}
	if r := item(t, f, "T-1").Report; !strings.HasPrefix(r, "Report: the four parts are built.") {
		t.Errorf("report %q", r)
	}
	noReviewTurn(t, log)
	yes(t, f, card)
	waitFor(t, "the merge", func() bool { return item(t, f, "T-1").Ended == factory.EndMerged })
	hasParts(t, f.Project, "HEAD")
	merges := 0
	for _, d := range item(t, f, "T-1").Decisions {
		if d.Kind == "merge" {
			merges++
		}
	}
	if merges != 1 {
		t.Errorf("%d merge cards", merges)
	}
}

// givingTeam is a hub with the team A, a Swarm crew made for it, and one goal
// that A's Lead handed to the crew, with the owner's Yes.
type givingTeam struct {
	t            *testing.T
	h            *Hub
	a, crew      *factory.Factory
	id           string
	split, build pitest.Gate
	lead         pitest.Gate // holds A's Lead at its turn on a card of the crew
	log          string
}

func handGoal(t *testing.T) *givingTeam {
	t.Helper()
	g := &givingTeam{t: t, split: pitest.NewGate(t), build: pitest.NewGate(t), lead: pitest.NewGate(t)}
	lead := pitest.Rule{Match: "a team you gave work to", Until: g.lead.File}
	g.log = pitest.Use(t, append([]pitest.Rule{lead}, swarmRules(g.split, g.build)...)...)
	g.h = swarmHub(t, swarmOptions(t.TempDir()))
	if _, err := g.h.Create(CreateRequest{Name: "A", Project: repo(t), Template: "workers"}); err != nil {
		t.Fatal(err)
	}
	g.a = g.h.Factory("a")
	out, err := g.h.MakeCrew("a", CrewRequest{Name: "Crew", Template: "swarm", Prompt: "Build what you are given."})
	if err != nil {
		t.Fatal(err)
	}
	g.crew = g.h.Factory(out.ID)
	startsWith(t, g.crew, true)
	said, err := g.h.Hand("a", "Crew", nil, "The whole thing", "Build the whole thing")
	if err != nil {
		t.Fatal(err)
	}
	words := strings.Fields(said) // "T-1 is with Crew as T-1."
	i := slices.IndexFunc(words, func(w string) bool { return strings.HasPrefix(w, "T-") })
	if i < 0 {
		t.Fatalf("Hand said %q", said)
	}
	g.id = words[i]
	return g
}

func (g *givingTeam) says(words string) {
	g.t.Helper()
	waitFor(g.t, "A's task to say "+words, func() bool { return strings.Contains(item(g.t, g.a, g.id).Summary, words) })
}

// planned answers the crew's plan card and waits until its pieces are at work.
func (g *givingTeam) planned() {
	g.t.Helper()
	card := fileSplit(g.t, g.crew, g.split)
	g.says("waits on your Lead") // the plan goes to A's Lead; the owner answers it first
	yes(g.t, g.crew, card)
	g.lead.Open()
	atWorkSideBySide(g.t, g.crew)
	// The line before the Yes starts like the one after it, so wait for the card's words to go.
	waitFor(g.t, "A's task to stop saying a card waits on its Lead", func() bool {
		return !strings.Contains(item(g.t, g.a, g.id).Summary, "waits on your Lead")
	})
}

// merged waits for the work to come back and merges it in A.
func (g *givingTeam) merged() {
	g.t.Helper()
	card := cardOf(g.t, g.a, g.id, "merge")
	for _, d := range item(g.t, g.crew, "T-1").Decisions {
		if d.Kind == "merge" {
			g.t.Errorf("a merge card in the crew: %q", d.Question)
		}
	}
	if got := gitIn(g.t, g.crew.Project, "ls-tree", "--name-only", "HEAD"); strings.Contains(got, "p1.txt") {
		g.t.Errorf("merged in the crew: %s", got)
	}
	hasParts(g.t, g.a.Project, item(g.t, g.a, g.id).Branch)
	if !slices.ContainsFunc(item(g.t, g.a, g.id).Blocks, func(b factory.Block) bool { return strings.Contains(b.Text, "Report: the four parts are built.") }) {
		g.t.Error("the goal came back without its report")
	}
	noReviewTurn(g.t, g.log)
	yes(g.t, g.a, card)
	waitFor(g.t, "A's merge", func() bool { return item(g.t, g.a, g.id).Ended == factory.EndMerged })
	hasParts(g.t, g.a.Project, "HEAD")
}

func TestAHandedGoalComesBackAsOneBranchAndTheGivingTeamMergesIt(t *testing.T) {
	g := handGoal(t)
	g.planned()
	g.build.Open()
	g.merged()
}

func TestAHandedGoalSurvivesARestart(t *testing.T) {
	g := handGoal(t)
	g.planned()
	home := g.h.opt.Home
	g.h.Close()
	g.h = swarmHub(t, swarmOptions(home))
	g.a, g.crew = g.h.Factory("a"), g.h.Factory("crew")
	g.build.Open()
	g.merged()
	if _, ok := g.crew.Item("T-6"); ok {
		t.Error("the goal or a piece was made twice")
	}
}

func (g *givingTeam) piecesStopped() {
	g.t.Helper()
	for _, p := range item(g.t, g.crew, "T-1").Goal.Pieces[:3] {
		waitFor(g.t, "piece "+p.Task+" to stop", func() bool { return item(g.t, g.crew, p.Task).Lane == factory.LaneStopped })
	}
}

func TestStoppingAHandedGoalIsSaidInTheGivingTeam(t *testing.T) {
	g := handGoal(t)
	g.planned()
	if err := g.crew.SetItemState("T-1", "done"); err != nil {
		t.Fatal(err)
	}
	g.piecesStopped()
	g.says("Crew T-1 was stopped.")
}

func TestAHandedGoalTakenBackStopsInTheCrew(t *testing.T) {
	g := handGoal(t)
	g.planned()
	if _, err := g.a.MoveLaneByOwner(g.id, factory.LaneBacklog, factory.HandMove{Seen: factory.LaneHanded}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the crew to stop", func() bool { return item(t, g.crew, "T-1").Lane == factory.LaneStopped })
	g.piecesStopped()
	waitFor(t, "A to be done with the crew", func() bool { return item(t, g.a, g.id).Away == nil })
}

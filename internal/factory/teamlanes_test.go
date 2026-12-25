package factory

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
)

// The lanes of the tests' usual blueprints (reviewed, buildReview, linear):
// the stages understand, build and review. Lanes are those of a team with
// all three.
const (
	LanePlanning  = "understand"
	LaneBuilding  = "build"
	LaneReviewing = "review"
)

var (
	testDef   = defOf("lead", "understand:analyst:spec", "build:builder:implement", "review:reviewer:review")
	testLanes = teamLanes(testDef, true)
	Lanes     = laneIDs(testLanes)
)

// defOf is a definition with these stages, each stage:worker:role.
func defOf(lead string, stages ...string) *ofs.Factory {
	root := &ofs.Scope{}
	def := &ofs.Factory{Foreman: lead, Workers: map[string]*ofs.Worker{}, Blueprint: &ofs.Blueprint{Worker: lead, Root: root}}
	if lead != "" {
		def.Workers[lead] = &ofs.Worker{Name: lead, Role: "foreman"}
	}
	for _, s := range stages {
		p := strings.Split(s, ":")
		def.Workers[p[1]] = &ofs.Worker{Name: p[1], Role: p[2]}
		root.Stages = append(root.Stages, &ofs.Stage{Name: p[0], Worker: p[1]})
	}
	if len(root.Stages) > 0 {
		root.Start = []ofs.Edge{{Stage: root.Stages[0].Name}}
	}
	return def
}

func laneIDs(lanes []teamLane) (ids []string) {
	for _, l := range lanes {
		ids = append(ids, l.ID)
	}
	return
}

// template makes a project that runs one of rig-roll's own templates, with
// git or without.
func template(t *testing.T, name string, withGit bool) string {
	t.Helper()
	dir := project(t, linear, "analyst:spec", "builder:implement")
	if !withGit {
		os.RemoveAll(filepath.Join(dir, ".git"))
	}
	src := filepath.Join("..", "..", "templates", name)
	if name == "factory" {
		src = filepath.Join("..", "..", "factory")
	}
	os.RemoveAll(DefDir(dir))
	if err := os.CopyFS(DefDir(dir), os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	pitest.Use(t)
	return dir
}

// The lanes of each template, as the design lists them (§2.1), with who
// works each stage and what kind each lane is.
func TestTheLanesOfEachTemplate(t *testing.T) {
	const three = "backlog:park waiting:line blocked:park understand:work:analyst build:work:builder review:work:reviewer lead:ask owner:ask merging:merge done:end stopped:end"
	for _, c := range []struct {
		name string
		git  bool
		want string
		lead string
	}{
		{"factory", true, three, "Waiting on the Lead"},
		{"starter", true, three, "Waiting on the Lead"},
		{"debug", true, "backlog:park waiting:line blocked:park investigate:work:investigator fix:work:fixer lead:ask owner:ask merging:merge done:end stopped:end", "Waiting on the Lead"},
		{"solo", true, "backlog:park waiting:line blocked:park work:work:solo lead:ask owner:ask merging:merge done:end stopped:end", "Waiting on Solo"},
		{"starter", false, strings.Replace(three, " merging:merge", "", 1), "Waiting on the Lead"},
	} {
		f := heldOpen(t, template(t, c.name, c.git))
		var got []string
		names := map[string]BoardLane{}
		for _, l := range f.Board().Lanes {
			s := l.ID + ":" + l.Kind
			if l.Role != "" {
				s += ":" + l.Role
			}
			got = append(got, s)
			names[l.ID] = l
			if l.Fold != (l.ID == LaneBacklog || l.ID == LaneDone || l.ID == LaneStopped) {
				t.Errorf("%s: %s folded %v", c.name, l.ID, l.Fold)
			}
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s, git %v:\n%s\nwant\n%s", c.name, c.git, s, c.want)
		}
		if n := names[LaneLead].Name; n != c.lead {
			t.Errorf("%s: the Lead's lane is %q, want %q", c.name, n, c.lead)
		}
		if c.name == "solo" && (names["work"].Name != "Work" || names["work"].Acts != "Solo") {
			t.Errorf("Solo's stage: %+v", names["work"])
		}
	}
}

func TestATeamWithNoLeadHasNoLeadLane(t *testing.T) {
	ids := laneIDs(teamLanes(defOf("", "build:builder:implement"), true))
	if want := "backlog waiting blocked handed build owner merging done stopped"; strings.Join(ids, " ") != want {
		t.Fatalf("%v", ids)
	}
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "No Lead")
	hand(t, f, id, LaneBuilding, HandMove{})
	f.mu.Lock()
	lead := f.def.Foreman
	f.def.Foreman = ""
	if to := f.movesFrom(LaneBuilding); strings.Join(to, " ") != "understand review owner merging stopped" {
		t.Errorf("from build: %v", to)
	}
	for _, step := range []string{"size", "gates", "route", "report"} {
		if l := f.laneOfStep(f.items[id], step, "build"); l != LaneBuilding {
			t.Errorf("the %s step is in %s", step, l)
		}
	}
	f.mu.Unlock()
	if _, err := f.MoveLaneByOwner(id, "lead", HandMove{Seen: LaneBuilding}); err == nil || err.Error() != "This team has no Lead." {
		t.Errorf("a move to the Lead: %v", err)
	}
	f.mu.Lock()
	f.def.Foreman = lead
	f.mu.Unlock()
}

// Without git a run ends where it would merge, and no hand moves there.
func TestAProjectWithNoGitHasNoMergingLane(t *testing.T) {
	f := heldOpen(t, template(t, "starter", false))
	id := newTask(f, "No git")
	hand(t, f, id, "build", HandMove{})
	if _, err := f.MoveLaneByOwner(id, "merging", HandMove{Seen: "build"}); err == nil || err.Error() != "This project has no git, so nothing is merged." {
		t.Fatalf("a move to the merge: %v", err)
	}
	f.mu.Lock()
	if to := f.movesFrom("build"); strings.Join(to, " ") != "understand review lead owner done stopped" {
		t.Errorf("from build: %v", to)
	}
	it := f.items[id]
	f.advance(it, "report", "build")
	f.advance(it, "merge", "build")
	if it.Lane != LaneLead || !f.inLine(it) {
		t.Errorf("at the merge step it is in %s, in line %v", it.Lane, f.inLine(it))
	}
	f.mu.Unlock()
	f.step(id)
	if x := item(t, f, id); x.Lane != LaneDone || x.State != "done" {
		t.Fatalf("it ended in %s, %s", x.Lane, x.State)
	}
	if moves := movesText(t, f); strings.Contains(moves, `"to":"merging","who":"rig-roll"`) {
		t.Error("it went through Merging")
	}
}

// The table for any team gives the answers the table of three fixed lanes
// gave (copied here as it was before this change).
func TestTheTableGivesTheAnswersOfTheThreeFixedLanes(t *testing.T) {
	old := map[string][]string{
		"backlog":   {"waiting", "handed", "done"},
		"waiting":   {"backlog", "blocked", "handed", "planning", "building", "reviewing", "lead", "owner", "stopped"},
		"blocked":   {"waiting", "owner", "stopped"},
		"planning":  {"building", "reviewing", "lead", "owner", "merging", "stopped"},
		"building":  {"planning", "reviewing", "lead", "owner", "merging", "stopped"},
		"reviewing": {"planning", "building", "lead", "owner", "merging", "stopped"},
		"lead":      {"planning", "building", "reviewing", "owner", "merging", "done", "stopped"},
		"owner":     {"planning", "building", "reviewing", "lead", "merging", "waiting", "stopped"},
		"merging":   {"planning", "building", "reviewing", "lead", "owner", "done", "stopped"},
		"stopped":   {"backlog", "waiting", "blocked", "planning", "building", "reviewing", "lead", "owner", "merging", "done"},
		"done":      nil,
		// Added with hand-overs (T-266).
		"handed": {"waiting", "backlog", "planning", "building", "reviewing", "lead", "owner", "merging", "done", "stopped"},
	}
	f := &Factory{def: defOf("lead", "planning:analyst:spec", "building:builder:implement", "reviewing:reviewer:review"), git: true}
	if n := len(teamLanes(f.def, true)); n != len(old) {
		t.Fatalf("%d lanes, want %d", n, len(old))
	}
	for from, want := range old {
		if got := f.movesFrom(from); !reflect.DeepEqual(got, want) {
			t.Errorf("%s goes to %v, want %v", from, got, want)
		}
	}
}

// A stage called as a lane of the frame, and two that differ only in case,
// get lanes of their own.
func TestAStageNamedLikeAFrameLane(t *testing.T) {
	lanes := teamLanes(defOf("lead", "Done:a:implement", "build:b:implement", "Build:c:implement"), true)
	if got := strings.Join(laneIDs(lanes)[4:7], " "); got != "Done-stage build Build-stage" {
		t.Fatal(got)
	}
	if stageLane(lanes, "Done") != "Done-stage" || lanes[4].Name != "Done-stage" {
		t.Fatalf("%+v", lanes[4])
	}
}

// A lane is typed in any case; one that is not the team's is refused with
// the lanes there are.
func TestALaneIsTypedInAnyCase(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Case")
	if _, err := f.MoveLaneByOwner(id, " Build ", HandMove{Seen: "Waiting", Stage: "build"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.MoveLaneByOwner(id, "Review", HandMove{Seen: "BUILD", Stage: "build"}); err == nil || err.Error() != "build is a stage of Build, not of Review." {
		t.Fatalf("%v", err)
	}
	if _, err := f.MoveLaneByOwner(id, "building", HandMove{Seen: "build"}); err == nil || err.Error() != `There is no lane "building". The lanes are: `+strings.Join(Lanes, ", ")+"." {
		t.Fatalf("%v", err)
	}
}

// A task whose stage leaves the blueprint is not stranded: it stays in line,
// and every way out of a work lane is open to it.
func TestATaskInALaneThatIsGoneCanGoOn(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Gone")
	hand(t, f, id, LaneReviewing, HandMove{})
	f.mu.Lock()
	root := f.def.Blueprint.Root
	root.Stages = root.Stages[:2]
	it := f.items[id]
	if !f.inLine(it) || !f.laneAllowed(it.Lane, LaneBuilding) {
		t.Errorf("in line %v, may go %v", f.inLine(it), f.movesFrom(it.Lane))
	}
	f.mu.Unlock()
	hand(t, f, id, LaneBuilding, HandMove{})
}

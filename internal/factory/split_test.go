package factory

import (
	"os"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

const splitTitle = "## Splitting work to go faster"

// fromTemplate is a git project whose team is the definition in dir.
func fromTemplate(t *testing.T, dir string) string {
	t.Helper()
	p := project(t, linear)
	os.RemoveAll(DefDir(p))
	if err := os.CopyFS(DefDir(p), os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	return p
}

// splitText is the splitting section of a member's prompt, or "".
func splitText(t *testing.T, f *Factory, member string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.composePrompt(f.member(member), f.work)
	_, rest, ok := strings.Cut(p, splitTitle)
	if !ok {
		return ""
	}
	if strings.Contains(rest, splitTitle) {
		t.Fatalf("%s is told twice", member)
	}
	rest, _, _ = strings.Cut(rest, "## Role")
	return rest
}

func checkRules(t *testing.T, name, got string) {
	t.Helper()
	for _, want := range []string{
		"at the same time",
		"Use needs only when a part cannot be built or tested without another part's code",
		"the same places in the same files",
		"could not be merged alone with the project still working",
		"too small",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%s: the Lead is not told %q:\n%s", name, want, got)
		}
	}
}

func TestEveryLeadThatCanRunSeveralTasksSplitsWork(t *testing.T) {
	pitest.Use(t)
	teams := map[string]string{
		"starter": fromTemplate(t, "../../templates/starter"),
		"workers": fromTemplate(t, "../../templates/workers"),
		"debug":   fromTemplate(t, "../../templates/debug"),
		"factory": fromTemplate(t, "../../factory"),
		// A team made earlier, with its own words for its Lead.
		"existing": project(t, linear, "analyst:spec", "builder:implement:1:3"),
	}
	for name, dir := range teams {
		f := open(t, dir)
		got := splitText(t, f, f.def.Foreman)
		checkRules(t, name, got)
		for _, want := range []string{"Before you file work, and at the start of each task", "file them all at once with task_create", "plan, review and check"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: the Lead is not told %q:\n%s", name, want, got)
			}
		}
		for member := range f.def.Workers {
			if member != f.def.Foreman && splitText(t, f, member) != "" {
				t.Errorf("%s: %s is told to split", name, member)
			}
		}
	}
}

func TestASwarmLeadSplitsOnlyWithGoalSplit(t *testing.T) {
	pitest.Use(t)
	f := open(t, fromTemplate(t, "../../templates/swarm"))
	got := splitText(t, f, "lead")
	checkRules(t, "swarm", got)
	if !strings.Contains(got, "goal_split") || !strings.Contains(got, "Never file a goal's parts with task_create.") || strings.Count(got, "task_create") != 1 {
		t.Errorf("a swarm's Lead is told:\n%s", got)
	}
}

func TestALeadThatRunsOneTaskAtATimeIsNotToldToSplit(t *testing.T) {
	pitest.Use(t)
	noGit := fromTemplate(t, "../../templates/starter")
	if err := os.RemoveAll(noGit + "/.git"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		dir string
		at  int // "Tasks started at once" in Settings; 0 leaves it
	}{
		"solo":             {fromTemplate(t, "../../templates/solo"), 0},
		"solo, limit 3":    {fromTemplate(t, "../../templates/solo"), 3},
		"research":         {fromTemplate(t, "../../templates/research"), 0},
		"no git":           {noGit, 0},
		"one builder":      {project(t, linear, "analyst:spec", "builder:implement"), 0},
		"limit of one":     {fromTemplate(t, "../../templates/starter"), 1},
		"swarm, limit one": {fromTemplate(t, "../../templates/swarm"), 1},
	} {
		f := open(t, c.dir)
		if c.at > 0 {
			f.mu.Lock()
			f.st.Config.TasksAtOnce = &c.at
			f.mu.Unlock()
		}
		if got := splitText(t, f, f.def.Foreman); got != "" {
			t.Errorf("%s: told to split:\n%s", name, got)
		}
	}
}

// The second session cannot file tasks: told to split, it would narrow a
// task's criteria to one part and nothing would file the others. Where the
// Lead splits, it leaves a task of several parts to the Lead.
func TestTheSecondSessionIsNotToldToSplit(t *testing.T) {
	pitest.Use(t)
	for team, passes := range map[string]bool{"starter": true, "workers": true, "swarm": false, "solo": false} {
		f := open(t, fromTemplate(t, "../../templates/"+team))
		f.mu.Lock()
		p := f.composePrompt(f.aside, f.work)
		f.mu.Unlock()
		if strings.Contains(p, splitTitle) || strings.Contains(p, "task_create") {
			t.Errorf("%s: the second session is told to split:\n%s", team, p)
		}
		for _, want := range []string{"cannot file or split tasks", "cover all that the task asks for"} {
			if !strings.Contains(p, want) {
				t.Errorf("%s: the second session is not told %q", team, want)
			}
		}
		if got := strings.Contains(p, passText); got != passes {
			t.Errorf("%s: told to leave several parts to the Lead: %v", team, got)
		}
	}
}

func TestASecondSessionLeavesATaskOfSeveralPartsToTheLead(t *testing.T) {
	asideNow(t)
	long := pitest.NewGate(t)
	dir := project(t, linear, "analyst:spec", "builder:implement:1:3")
	log := pitest.Use(t,
		pitest.Rule{Match: "LONGTALK", Reply: "The long answer.", Until: long.File},
		// "Once" is once for each Pi: the Lead's own takes it on the first
		// message below, the second session's on the size turn.
		pitest.Rule{Match: "A new task starts.", Reply: "**" + passText + ".**", Once: true},
		pitest.Rule{Match: "Is this small?", Reply: asideSize},
	)
	f := open(t, dir)
	f.queueLeadNote("", "note", "PRIME: A new task starts.", "", false, nil)
	waitFor(t, "the first message", func() bool { return sentWith(t, log, "PRIME") == 1 })
	longTurn(t, f, log)
	f.Say(f.Lead(), "Second thing", "")
	waitFor(t, "the turn put back", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return slices.ContainsFunc(f.st.LeadQueue, func(x *LeadTurn) bool { return x.Main && !x.Running })
	})
	long.Next()
	waitFor(t, "T-2 sized", func() bool { return item(t, f, "T-2").Title == "Lead: sized beside" })
	if got := sentTo(t, log, "Is this small?"); !slices.Equal(got, []string{"test-lead-2.1", "test-lead"}) {
		t.Fatalf("the size turn went to %v", got)
	}
}

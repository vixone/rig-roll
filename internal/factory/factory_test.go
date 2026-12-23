package factory

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

func TestMain(m *testing.M) { pitest.Main(m) }

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(worktree.Env(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// project makes a git project with a factory definition in .rig-roll/factory.
func project(t *testing.T, blueprint string, workers ...string) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	git(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "first")
	def := DefDir(dir)
	os.MkdirAll(def, 0o755)
	os.WriteFile(filepath.Join(def, "factory.yaml"), []byte("schemaVersion: \"0.1\"\nname: Test\nrepositories:\n  - owner: any\n    name: any\nworkerDefaults:\n  model: included\nblueprint:\n  worker: lead\n"+blueprint), 0o644)
	for _, w := range append([]string{"lead:foreman"}, workers...) {
		// name:role, or name:role:lowest or name:role:lowest:highest for a
		// role with several copies.
		parts := strings.Split(w, ":")
		name, role := parts[0], parts[1]
		front := "workerRole: " + role + "\n"
		if len(parts) > 2 {
			hi := parts[len(parts)-1]
			front += "x-rig-roll:\n  scale:\n    lowest: " + parts[2] + "\n    highest: " + hi + "\n"
		}
		os.MkdirAll(filepath.Join(def, "workers", name), 0o755)
		os.WriteFile(filepath.Join(def, "workers", name, "worker.md"), []byte("---\n"+front+"---\n## Role\n\nYou are "+name+".\n"), 0o644)
	}
	return dir
}

func open(t *testing.T, dir string) *Factory {
	t.Helper()
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func item(t *testing.T, f *Factory, id string) *Item {
	t.Helper()
	it, ok := f.Item(id)
	if !ok {
		t.Fatalf("no item %s", id)
	}
	return it
}

func pending(it *Item) *Decision {
	for _, d := range it.Decisions {
		if d.Answer == "" && !d.Withdrawn {
			return d
		}
	}
	return nil
}

const linear = `  start:
    to: understand
  stages:
    understand:
      worker: analyst
      prompt: Read the project.
      to: build
    build:
      worker: builder
      prompt: Build it.
      to: end
`

func TestLinearRunMergesOnYes(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t,
		pitest.Rule{Match: `Stage "understand"`, Reply: "Plan: add a file."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: "Write a short report", Reply: "Added new.txt."},
	)
	f := open(t, dir)
	id, err := f.Say("lead", "Add a file\nwith more detail", "")
	if err != nil || id != "T-1" {
		t.Fatalf("id %q err %v", id, err)
	}
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	c := item(t, f, "T-1")
	if c.Title != "Add a file" || c.State != "waiting" || !strings.HasPrefix(c.Branch, "rig-roll/T-1-add-a-file") {
		t.Fatalf("conversation %+v", c)
	}
	if fi := item(t, f, "F-1"); fi.State != "done" || fi.Parent != "T-1" || fi.Summary != "Plan: add a file." {
		t.Fatalf("F-1 %+v", fi)
	}
	if ti := item(t, f, "S-1"); ti.State != "done" || ti.Member != "builder" {
		t.Fatalf("S-1 %+v", ti)
	}
	// The change is on the branch in the worktree, not in the owner's checkout.
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); err == nil {
		t.Fatal("the checkout was changed before the merge")
	}
	if git(t, dir, "status", "--porcelain") != "" {
		t.Fatalf("the checkout is not clean: %s", git(t, dir, "status", "--porcelain"))
	}
	if err := f.Answer(pending(c).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	// The result comes as the run lets go, a moment after the task is done:
	// until then the summary still says working.
	waitFor(t, "done", func() bool { it := item(t, f, "T-1"); return it.State == "done" && it.Result != nil })
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); err != nil {
		t.Fatal("not merged into the checkout")
	}
	if s := f.Summary(); s.Status != "idle" || s.Done != 1 {
		t.Fatalf("summary %+v", s)
	}
}

// Without a member who implements, nobody can fix a conflict: the task
// stays in Merging with a card that says what git said (T-130), and only
// the owner's No ends it unmerged.
func TestRefusedMergeChangesNothing(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:spec")
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Change the readme", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	// The owner changes the same line meanwhile.
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("from the owner\n"), 0o644)
	git(t, dir, "commit", "-q", "-am", "owner")
	head := git(t, dir, "rev-parse", "HEAD")
	f.Answer(pending(item(t, f, "T-1")).ID, "yes", "")
	waitFor(t, "failed card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Failed })
	c := item(t, f, "T-1")
	if c.State == "done" || c.Ended != "" || c.Lane != LaneMerging {
		t.Fatalf("a refused merge left state %q ended %q lane %q", c.State, c.Ended, c.Lane)
	}
	if !strings.Contains(c.Blocks[len(c.Blocks)-1].Text, "nothing was changed") || !strings.Contains(pending(c).Evidence[0], "same lines") {
		t.Fatalf("block %q card %v", c.Blocks[len(c.Blocks)-1].Text, pending(c).Evidence)
	}
	if git(t, dir, "rev-parse", "HEAD") != head || git(t, dir, "status", "--porcelain") != "" {
		t.Fatal("the checkout changed after a refused merge")
	}
	f.Answer(pending(c).ID, "no", "")
	waitFor(t, "done", func() bool { it := item(t, f, "T-1"); return it.State == "done" && it.Result != nil })
	if c := item(t, f, "T-1"); c.Ended != EndNotMerged || c.Result.Merged || c.Lane != LaneDone {
		t.Fatalf("after No: ended %q lane %q result %+v", c.Ended, c.Lane, c.Result)
	}
	if git(t, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+item(t, f, "T-1").Branch) == "" {
		t.Fatal("the branch is gone")
	}
}

const gated = `  start:
    to: understand
  stages:
    understand:
      worker: analyst
      prompt: Read the project.
      gates:
        plan-approval:
          prompt: Ask the owner to approve the plan.
          outputs: approved or rejected
      to: build
    build:
      worker: builder
      prompt: Build it.
      to: end
`

func TestGatePausesAndResumesAcrossRestart(t *testing.T) {
	dir := project(t, gated, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "The blueprint has a gate here", Reply: "QUESTION: Start building?\n- One file changes\n- Tests pass\nASK: yes"},
	)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Do the thing", "")
	waitFor(t, "gate card", func() bool { return pending(item(t, f, "T-1")) != nil })
	d := pending(item(t, f, "T-1"))
	if d.Kind != "gate" || d.Question != "Start building?" || len(d.Evidence) != 3 || d.Evidence[2] != "The answer should be: approved or rejected" {
		t.Fatalf("decision %+v", d)
	}
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), "The form of the owner's answer: approved or rejected") {
		t.Fatal("the Lead's gate prompt does not name the gate's outputs")
	}
	if s := f.Summary(); s.Status != "waiting" || len(s.Waiting) != 1 {
		t.Fatalf("summary %+v", s)
	}
	f.Close()
	if _, err := os.Stat(filepath.Join(dir, ".rig-roll", "items", "S-1.json")); err == nil {
		t.Fatal("build ran before the owner answered")
	}

	f = open(t, dir)
	if pending(item(t, f, "T-1")) == nil {
		t.Fatal("the card did not survive the restart")
	}
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	if item(t, f, "S-1").State != "done" {
		t.Fatal("build did not run after Yes")
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "the owner said yes") {
		t.Fatal("the builder was not told the gate's answer")
	}
}

func TestGateOtherIsTheAnswer(t *testing.T) {
	dir := project(t, gated, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "The blueprint has a gate here", Reply: "QUESTION: Who is it for?\n- Customers\n- The team\nASK: yes"},
	)
	f := open(t, dir)
	f.Say("lead", "Write an update", "")
	waitFor(t, "gate card", func() bool { return pending(item(t, f, "T-1")) != nil })
	if err := f.Answer(pending(item(t, f, "T-1")).ID, "other", "Customers"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	c := item(t, f, "T-1")
	if c.Run.Visits["understand"] != 1 {
		t.Fatalf("the stage ran again: visits %v", c.Run.Visits)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "the owner answered: Customers") {
		t.Fatal("the next stage was not told the owner's answer")
	}
}

func TestGateNoEndsTheRun(t *testing.T) {
	dir := project(t, gated, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: "The blueprint has a gate here", Reply: "QUESTION: Go?\nASK: yes"})
	f := open(t, dir)
	f.Say("lead", "Do the thing", "")
	waitFor(t, "gate card", func() bool { return pending(item(t, f, "T-1")) != nil })
	f.Answer(pending(item(t, f, "T-1")).ID, "no", "")
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	if _, ok := f.Item("S-1"); ok {
		t.Fatal("build ran after No")
	}
}

const branching = `  start:
    to: triage
  stages:
    triage:
      worker: analyst
      prompt: Decide.
      to:
        - stage: quick
          when: the change is small
        - stage: careful
          when: the change is large
    quick:
      worker: builder
      prompt: Quick fix.
      to: end
    careful:
      worker: reviewer
      prompt: Careful work.
      to: end
`

func TestConditionalEdgeFollowsTheLead(t *testing.T) {
	dir := project(t, branching, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t, pitest.Rule{Match: "Choose where the run goes next", Reply: "It is large.\nNEXT: careful"})
	f := open(t, dir)
	f.Say("lead", "Big change", "")
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	if _, ok := f.Item("S-1"); ok {
		t.Fatal("took the quick path")
	}
	if r := item(t, f, "R-1"); r.Member != "reviewer" {
		t.Fatalf("R-1 %+v", r)
	}
}

func TestUnusableRouteAsksTheOwner(t *testing.T) {
	dir := project(t, branching, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t, pitest.Rule{Match: "Choose where the run goes next", Reply: "Not sure."}, pitest.Rule{Match: "did not end with a usable line", Reply: "Still not sure."})
	f := open(t, dir)
	f.Say("lead", "Change", "")
	waitFor(t, "route card", func() bool { return pending(item(t, f, "T-1")) != nil })
	d := pending(item(t, f, "T-1"))
	if d.Kind != "route" || len(d.Choices) != 2 {
		t.Fatalf("decision %+v", d)
	}
	f.Answer(d.ID, "other", "quick")
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	if _, ok := f.Item("S-1"); !ok {
		t.Fatal("the owner's choice was not followed")
	}
}

const loop = `  start:
    to: revise
  stages:
    revise:
      worker: analyst
      prompt: Revise.
      to:
        - stage: revise
          when: it needs another pass
        - stage: end
          when: it is good
`

func TestVisitLimitAsksTheOwner(t *testing.T) {
	dir := project(t, loop, "analyst:spec")
	pitest.Use(t, pitest.Rule{Match: "Choose where the run goes next", Reply: "Again.\nNEXT: revise"})
	f := open(t, dir)
	f.Say("lead", "Polish it", "")
	waitFor(t, "limit card", func() bool { return pending(item(t, f, "T-1")) != nil })
	d := pending(item(t, f, "T-1"))
	if d.Kind != "limit" {
		t.Fatalf("decision %+v", d)
	}
	n := 0
	for _, s := range f.Items() {
		if s.Member == "analyst" {
			n++
		}
	}
	if n != VisitLimit {
		t.Fatalf("%d visits before the card, want %d", n, VisitLimit)
	}
	f.Answer(d.ID, "no", "")
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
}

func TestStopAndContinue(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "understand"`, Reply: "never", DelayMs: 60000, Once: true})
	f := open(t, dir)
	f.Say("lead", "Long job", "")
	waitFor(t, "analyst working", func() bool { return f.Member("analyst").Busy() })
	if err := f.Stop("analyst"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stopped", func() bool { return strings.HasPrefix(item(t, f, "T-1").Summary, "Stopped at understand") })
	pitest.Use(t) // the stop took its folder, so a new Pi goes on
	if _, err := f.Say("lead", "Carry on, but keep it short", "T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	if _, ok := f.Item("S-1"); !ok {
		t.Fatal("the run did not continue to build")
	}
}

func TestConversationsQueue(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: "# T-1", Reply: "slow", DelayMs: 400})
	f := open(t, dir)
	f.Say("lead", "First", "")
	waitFor(t, "first running", func() bool { return f.Member("analyst").Busy() })
	f.Say("lead", "Second", "")
	if s := item(t, f, "T-2").Summary; !strings.HasPrefix(s, "Queued") {
		t.Fatalf("T-2 summary %q", s)
	}
	waitFor(t, "both done", func() bool { return item(t, f, "T-1").State == "done" && item(t, f, "T-2").State == "done" })
	f1, f2 := item(t, f, "F-1"), item(t, f, "F-2")
	if f1.Parent != "T-1" || f2.Parent != "T-2" {
		t.Fatalf("order: F-1 for %s, F-2 for %s", f1.Parent, f2.Parent)
	}
}

func TestInterruptedStageIsSentAgain(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "You were interrupted", Reply: "Picked up again."}, pitest.Rule{Match: `Stage "understand"`, Reply: "slow", DelayMs: 60000})
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Job", "")
	waitFor(t, "analyst working", func() bool { return f.Member("analyst").Busy() })
	f.Close()
	f = open(t, dir)
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "You were interrupted, continue.") {
		t.Fatal("the interrupted stage was not sent again")
	}
	if it := item(t, f, "T-1"); it.Run.Visits["understand"] != 1 {
		t.Fatalf("the resent stage counted as %d visits", it.Run.Visits["understand"])
	}
}

func TestMemberRemembersAcrossRestart(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	f.Say("analyst", "Count the files", "")
	waitFor(t, "answer", func() bool { return lastText(f, "analyst") == "Done: Count the files" })
	f.Close()
	f = open(t, dir)
	f.Say("analyst", "What did you just do?", "")
	waitFor(t, "recall", func() bool { return lastText(f, "analyst") == "I last worked on: Count the files" })
	// History survives too.
	if n := len(f.Since(0)); n < 2 {
		t.Fatalf("only %d events after restart", n)
	}
}

func lastText(f *Factory, member string) string {
	var t string
	for _, e := range f.Since(0) {
		if e.Kind == "text" && e.Member == member {
			t = e.Text
		}
	}
	return t
}

func TestModelChangeSurvivesRestart(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, DefaultModel: "anthropic/claude-haiku-4-5"})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := f.LiveModel("analyst"); got != "anthropic/claude-haiku-4-5" {
		t.Fatalf("live model %q", got)
	}
	m := "anthropic/claude-sonnet-4-5"
	if err := f.PatchMember("analyst", MemberPatch{Model: &m}); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.LiveModel("analyst"); got != m {
		t.Fatalf("live model after change %q", got)
	}
	f.Close()
	f = open(t, dir)
	if got, _ := f.LiveModel("analyst"); got != m {
		t.Fatalf("live model after restart %q", got)
	}
}

func TestPromptSectionsRoundTrip(t *testing.T) {
	sec := map[string]string{"role": "You lead.", "does": "- Plan\n- Report", "never": "- Never merge", "report": "Short.", "done": "Tests pass.", "facts": "Go project."}
	body := FormatSections(sec)
	got := ParseSections(body)
	for k, v := range sec {
		if got[k] != v {
			t.Fatalf("%s: %q want %q", k, got[k], v)
		}
	}
	if FormatSections(got) != body {
		t.Fatal("not unchanged after a second round")
	}
	if p := ParseSections("Plain text\nwith no headings"); p["does"] != "Plain text\nwith no headings" || len(p) != 1 {
		t.Fatalf("plain body %q", p)
	}
	if strings.Contains(FormatSections(map[string]string{"role": "x"}), "Project facts") {
		t.Fatal("empty section written")
	}
	// Front matter is kept exactly.
	dir := t.TempDir()
	p := filepath.Join(dir, "worker.md")
	os.WriteFile(p, []byte("---\nworkerRole: spec   # keep me\nmodel: x\n---\nold body\n"), 0o644)
	if err := WritePrompt(p, body); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), "---\nworkerRole: spec   # keep me\nmodel: x\n---\n## Role") {
		t.Fatalf("file %q", b)
	}
}

func TestNotGitWorksInTheFolder(t *testing.T) {
	dir := t.TempDir()
	def := DefDir(dir)
	os.MkdirAll(filepath.Join(def, "workers", "lead"), 0o755)
	os.MkdirAll(filepath.Join(def, "workers", "analyst"), 0o755)
	os.WriteFile(filepath.Join(def, "factory.yaml"), []byte("schemaVersion: \"0.1\"\nname: T\nrepositories:\n  - owner: any\n    name: any\nworkerDefaults:\n  model: included\nblueprint:\n  worker: lead\n  start:\n    to: a\n  stages:\n    a:\n      worker: analyst\n      prompt: Look.\n      to: end\n"), 0o644)
	os.WriteFile(filepath.Join(def, "workers", "lead", "worker.md"), []byte("---\nworkerRole: foreman\n---\nLead.\n"), 0o644)
	os.WriteFile(filepath.Join(def, "workers", "analyst", "worker.md"), []byte("---\nworkerRole: spec\n---\nLook.\n"), 0o644)
	pitest.Use(t)
	f := open(t, dir)
	if f.Git() || f.WorkDir() != dir {
		t.Fatal("expected to work in the folder itself")
	}
	f.Say("lead", "Look around", "")
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
}

// sessionsOf lists the session ids a fake Pi was prompted in, per member
// prefix, in order.
func promptedSessions(t *testing.T, log string) []string {
	t.Helper()
	b, _ := os.ReadFile(log)
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		id, rest, ok := strings.Cut(line, " ")
		if ok && strings.Contains(rest, `"type":"prompt"`) {
			if len(out) == 0 || out[len(out)-1] != id {
				out = append(out, id)
			}
		}
	}
	return out
}

func TestWorkersGetASessionPerConversation(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	f.Say("lead", "First", "")
	waitFor(t, "T-1", func() bool { return item(t, f, "T-1").State == "waiting" || item(t, f, "T-1").State == "done" })
	f.Say("lead", "Second", "")
	waitFor(t, "T-2", func() bool { return item(t, f, "T-2").State == "waiting" || item(t, f, "T-2").State == "done" })
	got := strings.Join(promptedSessions(t, log), " ")
	for _, want := range []string{"test-analyst-T-1", "test-builder-T-1", "test-analyst-T-2", "test-builder-T-2", "test-lead"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no prompt in session %s: %s", want, got)
		}
	}
	if strings.Contains(got, "test-lead-C-") {
		t.Fatalf("the Lead changed session: %s", got)
	}
	// A message about S-1 goes back to the builder's session for T-1.
	f.Say("builder", "One more thing", "S-1")
	waitFor(t, "reply", func() bool { return strings.HasSuffix(strings.Join(promptedSessions(t, log), " "), "test-builder-T-1") })
}

func TestFreshStartAtTheLimit(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: "NOTE: I was reporting on T-1."})
	f := open(t, dir)
	one := 1500  // the fake reports 1,000 more tokens per turn
	off := false // the Lead's turns here are counted; no size question, one brief turn
	if err := f.PatchConfig(ConfigPatch{HandoverAt: &one, Route: &off}); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"T-1", "T-2", "T-3"} {
		f.Say("lead", "Request "+strconv.Itoa(i), "")
		waitFor(t, id, func() bool { s := item(t, f, id).State; return s == "waiting" || s == "done" })
	}
	got := strings.Join(promptedSessions(t, log), " ")
	if !strings.Contains(got, "test-lead.1") {
		t.Fatalf("the Lead never started fresh: %s", got)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".rig-roll", "run", "lead.prompt.md"))
	if !strings.Contains(string(b), "NOTE: I was reporting on T-1.") {
		t.Fatalf("the handover note is not in the new session's prompt:\n%s", b)
	}
	// Each task costs a brief turn and a report turn (no size turn with the
	// route off), so the Lead starts fresh several times.
	if lead := f.Members()[0]; !strings.HasPrefix(lead.Session, "test-lead.") {
		t.Fatalf("lead session %q", lead.Session)
	}
}

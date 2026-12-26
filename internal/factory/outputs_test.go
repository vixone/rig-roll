package factory

import (
	"strings"
	"testing"

	"rigroll/internal/ofs"
)

// described has one stage that sets the blueprint's own words for it
// (displayName, description, inputs, outputs) and one that sets none.
const described = `  start:
    to: understand
  stages:
    understand:
      worker: analyst
      displayName: Understand the ask
      description: Reads the project and writes a plan.
      inputs: The owner's request and the repository.
      outputs: A numbered plan with the files to change.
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

func stageOf(t *testing.T, f *Factory, name string) *ofs.Stage {
	t.Helper()
	for _, s := range f.def.Blueprint.Root.Stages {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no stage %q", name)
	return nil
}

func briefFor(t *testing.T, f *Factory, stage string) string {
	t.Helper()
	it := &Item{ID: "T-9", Title: "A task", Kind: "task", State: "open", Branch: "rig-roll/T-9-a-task", Run: &Run{Request: "Do the thing."}}
	wi := &Item{ID: "S-9", Kind: "work", Member: stageOf(t, f, stage).Worker, Parent: "T-9"}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stagePrompt(it, stageOf(t, f, stage), wi)
}

func TestTheStageBriefNamesTheBlueprintsWords(t *testing.T) {
	f, _ := held(t, described, "analyst:spec", "builder:implement")
	b := briefFor(t, f, "understand")
	for _, want := range []string{
		"The blueprint calls this stage: Understand the ask\n\n",
		"Reads the project and writes a plan.\n\n",
		"## What this stage takes in\n\nThe owner's request and the repository.\n\n",
		"## What your hand-over must contain\n\nA numbered plan with the files to change.\n\n",
	} {
		if !strings.Contains(b, want) {
			t.Errorf("brief lacks %q:\n%s", want, b)
		}
	}
	// In order: name and description before the stage's work, inputs
	// before the owner's ask, outputs just before the closing line.
	order := []string{"Understand the ask", "Reads the project", "## What this stage does", "## What this stage takes in", "## What the owner asked", "## What your hand-over must contain", "The stage is done when"}
	at := -1
	for _, w := range order {
		i := strings.Index(b, w)
		if i <= at {
			t.Fatalf("%q out of order in:\n%s", w, b)
		}
		at = i
	}
}

// A stage that sets none of the four gets the brief without their sections.
func TestABareStageGetsNoExtraSections(t *testing.T) {
	f, _ := held(t, described, "analyst:spec", "builder:implement")
	b := briefFor(t, f, "build")
	work := f.workOf(&Item{ID: "T-9", Branch: "rig-roll/T-9-a-task"})
	for _, want := range []string{
		"Work on the branch rig-roll/T-9-a-task in " + work + " and commit your changes there.",
		"Build it.", "Do the thing.",
	} {
		if !strings.Contains(b, want) {
			t.Errorf("brief lacks %q:\n%s", want, b)
		}
	}
	for _, no := range []string{"The blueprint calls this stage", "## What this stage takes in", "## What your hand-over must contain"} {
		if strings.Contains(b, no) {
			t.Errorf("brief has %q:\n%s", no, b)
		}
	}
}

func gateOf(t *testing.T, f *Factory, stage string) (*ofs.Stage, ofs.Gate) {
	s := stageOf(t, f, stage)
	if len(s.Gates) != 1 {
		t.Fatalf("stage %q gates %+v", stage, s.Gates)
	}
	return s, s.Gates[0]
}

func TestTheGateNamesItsOutputs(t *testing.T) {
	f, _ := held(t, described, "analyst:spec", "builder:implement")
	it := &Item{ID: "T-9", Title: "A task", Run: &Run{Request: "Do the thing.", Handover: "The plan."}}

	s, g := gateOf(t, f, "understand")
	p := f.gatePrompt(it, s, g)
	if !strings.Contains(p, "When it applies: always, once the stage's work is done\nThe form of the owner's answer: approved or rejected\n") {
		t.Fatalf("gate prompt lacks the outputs:\n%s", p)
	}
	_, ev, _, _ := parseGate("QUESTION: Approve?\n- One\n- Two\nASK: yes", g)
	if len(ev) != 3 || ev[2] != "The answer should be: approved or rejected" {
		t.Fatalf("card evidence %q", ev)
	}
	// The Lead's facts are cut at six; the outputs line comes after them.
	_, ev, _, _ = parseGate("QUESTION: Approve?\n- 1\n- 2\n- 3\n- 4\n- 5\n- 6\n- 7\nASK: yes", g)
	if len(ev) != 7 || ev[5] != "6" || ev[6] != "The answer should be: approved or rejected" {
		t.Fatalf("capped evidence %q", ev)
	}

	// A gate without outputs adds no line to the prompt or the evidence. The
	// schema asks every gate for outputs; a blank one counts as none.
	g = ofs.Gate{Name: "plain", Prompt: "Ask the owner whether to go on.", Outputs: "  "}
	p = f.gatePrompt(it, s, g)
	if strings.Contains(p, "The form of the owner's answer") {
		t.Fatalf("gate prompt names outputs:\n%s", p)
	}
	_, ev, _, _ = parseGate("QUESTION: Go on?\n- One\n- Two\nASK: yes", g)
	if len(ev) != 2 || ev[0] != "One" || ev[1] != "Two" {
		t.Fatalf("card evidence %q", ev)
	}
}

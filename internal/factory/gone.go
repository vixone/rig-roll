package factory

import (
	"fmt"

	"rigroll/internal/worktree"
)

// A saved task keeps the name of its stage. When that stage is taken out of
// the blueprint (T-168), the task goes on as after a hand move to the Lead
// (lanes.go): from the blueprint's start, on its own branch. A stage with a
// new name counts as gone.

// goneStage says whether the run's next step needs a stage the blueprint no
// longer has. The steps that need none (the report, the merge, a clash fix,
// the end of a small task) go on as they are. Call with f.mu held.
func (f *Factory) goneStage(it *Item) bool {
	r := it.Run
	if r.Stage == "" || f.stageOf(r.Stage) != nil {
		return false
	}
	switch r.Step {
	case "work":
		return true
	case "gates", "route":
		return !(r.Step == "gates" && r.Conflict != nil) && !r.Declined && r.Route != "small"
	}
	return false
}

// tellGoneStages says it on every unfinished task whose stage is gone, when
// the definition was read: a task that waits or is blocked shows it at once.
// The tasks stay where they are. Call with f.mu held.
func (f *Factory) tellGoneStages() {
	for _, it := range f.items {
		if isTask(it) && it.State != "done" && f.tellGone(it) {
			f.saveItem(it)
		}
	}
}

// tellGone says once on the task that its stage is gone and what happens
// next. Call with f.mu held; the caller saves when it says true.
func (f *Factory) tellGone(it *Item) bool {
	r := it.Run
	if !f.goneStage(it) {
		r.GoneTold = "" // it is back, or the task went on
		return false
	}
	if r.GoneTold == r.Stage {
		return false
	}
	r.GoneTold = r.Stage
	next := "it starts again at " + f.def.Blueprint.Root.Start[0].Stage
	if conditional(f.def.Blueprint.Root.Start) {
		next = f.named("the Lead chooses where it starts again")
		if !f.leadLike() {
			next = "you choose where it starts again"
		}
	}
	kept := "hand-overs"
	if it.Branch != "" {
		kept = "branch and hand-overs"
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("The stage %s is no longer in the team. The task keeps its %s. When it goes on, %s.", r.Stage, kept, next), At: now()})
	return true
}

// reseatGone takes a task whose stage is gone on: to the blueprint's start,
// or where an answer it already has says. No turn of the task runs. Call
// with f.mu held; the caller saves.
func (f *Factory) reseatGone(it *Item) {
	r, gone := it.Run, it.Run.Stage
	f.tellGone(it)
	f.dropDrivenTurns(it.ID)
	f.releaseTask(it.ID)
	r.Notes = append(r.Notes, tellAnswers(it, f.named("The Lead"))...)
	toldAnswers(it)
	r.noAsk()
	r.Fresh = false
	if wi := f.items[r.WorkItem]; wi != nil && wi.State != "done" {
		wi.Summary = "Stopped: its stage is no longer in the team."
		f.setState(wi, "done")
		f.saveItem(wi)
	}
	if r.Conflict != nil {
		if f.git {
			worktree.AbortMerge(f.workOf(it))
		}
		r.dropConflict()
	}
	next := f.goneAnswers(it)
	if next == "end" {
		f.advance(it, "report", gone)
		return
	}
	r.Route = "" // a small task runs the whole blueprint now
	r.Notes = append(r.Notes, fmt.Sprintf("The stage %s, where this task was, is no longer in the team. Go on from what is on the branch.", gone))
	it.Summary = "Going on without the stage " + gone + ", which is no longer in the team."
	if next != "" {
		f.goTo(it, next)
		return
	}
	f.advance(it, "route", "")
}

// goneAnswers uses the answers the gone stage had not acted on: a No still
// ends the run ("end"), a stage named on a "where next" card is followed,
// and other words go with the run. Call with f.mu held.
func (f *Factory) goneAnswers(it *Item) string {
	r, next := it.Run, ""
	for _, d := range it.Decisions {
		if d.Answer == "" || d.Used || d.Gate == partsGate || d.Kind != "gate" && d.Kind != "limit" && d.Kind != "route" {
			continue
		}
		d.Used = true
		to := d.Text
		switch {
		case d.Answer == "no":
			r.Declined = r.Declined || d.Kind == "gate"
			to = "end"
		case d.Kind == "route" && d.Answer == "yes" && len(d.Choices) > 0:
			to = d.Choices[0]
		}
		said := map[string]string{"yes": "said yes", "no": "said no", "other": "answered: " + d.Text}[d.Answer]
		if d.Kind == "gate" {
			r.Answers = append(r.Answers, fmt.Sprintf("%s: the owner %s", d.Gate, said))
		}
		switch {
		case to == "end" && (d.Answer == "no" || d.Kind == "route"):
			next = "end"
		case d.Kind == "route" && f.stageOf(to) != nil:
			next = to
		case d.Kind != "gate" && d.Answer == "other":
			r.Notes = append(r.Notes, "The owner said: "+d.Text)
		}
	}
	return next
}

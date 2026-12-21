package factory

import (
	"fmt"
	"sort"
	"strings"
)

// Where each open task stands, in one place: the Lead's task_list, the
// page's list of tasks and the Team size list all read it, so the three
// always say the same thing (T-71).
//
// A task has started once its run left the "start" step. A started task is
// never "in line": it waits for something named (a member, the Lead, the
// merge, the owner) and it is served before any task that has not started.

// The phases of a task.
const (
	PhaseRunning    = "running"     // a member or rig-roll works on it now
	PhaseWaitsRole  = "waits-role"  // its next stage waits for a free copy
	PhaseWaitsLead  = "waits-lead"  // it waits for a turn or an answer of the Lead
	PhaseWaitsMerge = "waits-merge" // another task's merge goes first
	PhaseWaitsOwner = "waits-owner" // a card waits for the owner
	PhaseGoesOn     = "goes-on"     // started and ready: it goes on before any new task
	PhaseNotStarted = "not-started" // waiting in line to begin
	PhaseStopped    = "stopped"     // stopped, or stuck; nothing runs it by itself
)

// TaskPlace is where one open task stands.
type TaskPlace struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Phase string `json:"phase"`
	Short string `json:"short"` // a few words for a tag: "Waits for Reviewer"
	Text  string `json:"text"`  // the full line
	Line  int    `json:"line,omitempty"`
}

// started says whether a task's run has begun.
func started(it *Item) bool {
	return it != nil && it.Run != nil && it.Run.Step != "start"
}

// openTask says whether a task is a conversation that is not finished.
func openTask(it *Item) bool {
	return it != nil && it.Kind == "conversation" && it.Run != nil && it.State != "done" && it.Run.Step != "done"
}

// teamOwes says whether a started task that is not being driven waits for
// the team (a stage, the Lead, rig-roll's merge step) rather than for the
// owner or a stop. The caller holds f.mu.
func (f *Factory) teamOwes(it *Item) bool {
	if !started(it) || !openTask(it) || f.shared(it) {
		// A task in the shared worktree waits to run alone.
		return false
	}
	switch it.Run.Paused {
	case "":
		return f.mergeAhead(it) == ""
	case "decision":
		d := it.pending()
		return d != nil && d.To == "lead" && it.ownerPending() == nil
	}
	return false
}

// openTasks is how many tasks count against the limit on open tasks: those
// being driven, and the started ones the team still owes work. A task that
// waits only for the owner (a card, or another task's merge card) does not
// count, so the team is not idle while the owner is away. The caller
// holds f.mu.
func (f *Factory) openTasks() int {
	n := 0
	for id, it := range f.items {
		if it.Kind != "conversation" {
			continue
		}
		if f.isActive(id) || f.teamOwes(it) {
			n++
		}
	}
	return n
}

// taskPlace says where one open task stands; line is its place among the
// tasks that have not started (0 when it has started). The caller holds
// f.mu.
func (f *Factory) taskPlace(it *Item, line int) TaskPlace {
	p := TaskPlace{ID: it.ID, Title: it.Title, Text: it.Summary}
	r := it.Run
	switch {
	case r.Paused == "closed":
		p.Phase, p.Short, p.Text = PhaseStopped, "Stuck", "Stuck: closed, but its run is still open."
	case r.Paused == "stopped" || r.Paused == "declined":
		p.Phase, p.Short = PhaseStopped, "Stopped"
	case r.Paused == "blocked":
		p.Phase, p.Short = PhaseStopped, "Blocked"
	case r.Paused == "decision":
		d := it.pending()
		switch {
		case d == nil:
			p.Phase, p.Short, p.Text = PhaseStopped, "Stuck", "Stuck: its card is gone."
		case d.To == "lead" && it.ownerPending() == nil:
			p.Phase, p.Short, p.Text = PhaseWaitsLead, "Waits for the Lead", "Waiting for the Lead to answer "+d.ID+"."
		case d.Kind == "merge":
			p.Phase, p.Short, p.Text = PhaseWaitsOwner, "Waits for your merge", "Waiting for you: the merge card "+d.ID+"."
		default:
			p.Phase, p.Short, p.Text = PhaseWaitsOwner, "Waits for you", "Waiting for you: "+d.ID+", "+clip(firstLine(d.Question), 160)
		}
	case f.isActive(it.ID):
		role := ""
		for key, l := range f.lines {
			if inList(l, it.ID) {
				role = key
			}
		}
		switch lw := f.leadWaitOf(it.ID); {
		case role != "":
			p.Phase, p.Short = PhaseWaitsRole, "Waits for "+f.memberName(role)
			if !strings.HasPrefix(p.Text, "Waiting for") {
				p.Text = "Waiting for " + f.memberName(role) + "."
			}
		case strings.HasPrefix(lw, "Waiting for the Lead"):
			p.Phase, p.Short, p.Text = PhaseWaitsLead, "Waits for the Lead", lw
		case strings.HasPrefix(it.Summary, drainWait):
			p.Phase, p.Short = PhaseGoesOn, "Waits for the rebuild"
		default:
			p.Phase, p.Short = PhaseRunning, "Running: starting"
			if r.Step != "start" {
				p.Short = "Running: " + runWord(r)
			}
		}
	case !started(it):
		p.Phase, p.Line = PhaseNotStarted, line
		p.Short = fmt.Sprintf("In line %d", line)
		if line == 1 {
			p.Short = "Next in line"
		}
	case r.Step == "merge" && f.mergeAhead(it) != "":
		ahead := f.mergeAhead(it)
		p.Phase, p.Short, p.Text = PhaseWaitsMerge, "Waits for the merge of "+ahead, mergeWait(ahead)
	default:
		p.Phase, p.Short = PhaseGoesOn, "Goes on next"
		switch {
		case f.drain:
			p.Short, p.Text = "Waits for the rebuild", drainWait+" no new stage starts."
		case !strings.HasPrefix(p.Text, "Going back") && !strings.HasPrefix(p.Text, "Held"):
			p.Text = "Started: it goes on (" + runWord(r) + ") before any task that has not started."
		}
	}
	return p
}

// places is every open task in the order the page and the Lead read them:
// running, then started and waiting (oldest first), then the tasks that
// have not started, in the order they start. The caller holds f.mu.
func (f *Factory) places() []TaskPlace {
	var run, wait, line []TaskPlace
	seen := map[string]bool{}
	n := 0
	for _, id := range f.st.Queue {
		it := f.items[id]
		if !openTask(it) || started(it) || f.isActive(id) || it.Run.Paused != "" {
			continue
		}
		n++
		seen[id] = true
		line = append(line, f.taskPlace(it, n))
	}
	var rest []string
	for id, it := range f.items {
		if openTask(it) && !seen[id] {
			rest = append(rest, id)
		}
	}
	sort.Slice(rest, func(i, j int) bool { return idNum(rest[i]) < idNum(rest[j]) })
	for _, id := range rest {
		p := f.taskPlace(f.items[id], 0)
		switch p.Phase {
		case PhaseRunning:
			run = append(run, p)
		case PhaseNotStarted:
			// Not started, not in line and not driven: stuck, said below.
			p.Phase, p.Short, p.Line = PhaseStopped, "Stuck", 0
			wait = append(wait, p)
		default:
			wait = append(wait, p)
		}
	}
	return append(append(run, wait...), line...)
}

// placeOf is one task's place, as places says it. The caller holds f.mu.
func (f *Factory) placeOf(id string) (TaskPlace, bool) {
	for _, p := range f.places() {
		if p.ID == id {
			return p, true
		}
	}
	return TaskPlace{}, false
}

// Places is every open task's place, for the API and tests.
func (f *Factory) Places() []TaskPlace {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.places()
}

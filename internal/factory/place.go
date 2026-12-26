package factory

import (
	"fmt"
	"sort"
	"strings"
)

// Where each open task stands, in one place: the Lead's task_list, the
// page's list of tasks and the Scaling list all read it, so the three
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
	PhaseBacklog    = "backlog"     // kept for later; not open, not in line
	PhaseHanded     = "handed"      // a linked team has it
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

// openTask says whether a task is a conversation that is not finished. One
// in the Backlog is not open yet.
func openTask(it *Item) bool {
	return it != nil && it.Kind == "conversation" && it.Run != nil && it.State != "done" && it.Run.Step != "done" && !inBacklog(it)
}

// teamOwes says whether a started task that is not being driven waits for
// the team (a stage, the Lead, rig-roll's merge step) rather than for the
// owner or a stop. The caller holds f.mu.
func (f *Factory) teamOwes(it *Item) bool {
	// A task in the shared worktree waits to run alone.
	return started(it) && !f.shared(it) && f.inLine(it) && f.mergeAhead(it) == ""
}

// freesPlace says whether a task holds no place although it may be driven:
// it waits on the owner, or on the Lead after a stage (its gates, the choice
// of what comes next, the report, or a card the Lead holds). The Lead's
// first turns on a new task (size, brief, the first route) keep the place,
// so the whole line does not start at once; so does a stage the Lead works
// itself, which has a lane of its own. Without git, and in the shared folder, tasks take turns in one
// folder: nothing is freed. The caller holds f.mu.
func (f *Factory) freesPlace(it *Item) bool {
	if !f.git || f.shared(it) {
		return false
	}
	switch it.Lane {
	case LaneOwner:
		return true
	case LaneLead:
		return it.Run.Stage != ""
	}
	return false
}

// openTasks is how many tasks count against the limit on open tasks: those
// that hold the team (owed). The caller holds f.mu.
func (f *Factory) openTasks() int {
	n := 0
	for id, it := range f.items {
		if f.owed(id, it) {
			n++
		}
	}
	return n
}

// The limit on new tasks (T-111). The limit seats are the slotsRoles: the
// seats whose copies set how many tasks run at once. A new task starts only
// while fewer tasks than the limit seats' highest, or than the owner's
// own number when it is set in Settings (slots), have started and
// not yet got past the limit seats' last stage, and while no later seat has
// more than twice its highest waiting for it or at work on it. So an idle
// Builder takes the next task while others wait for the Reviewer or the
// merge, and begun work still cannot pile up in front of a later seat.
// Tasks that wait on the owner, or on the Lead after a stage, never count. Without git tasks share
// one folder, so every open task counts there, as before.

// stageIndex is a stage's place in the blueprint, in the order of its
// declaration; -1 when there is no such stage. The caller holds f.mu.
func (f *Factory) stageIndex(name string) int {
	if f.def.Blueprint == nil || f.def.Blueprint.Root == nil {
		return -1
	}
	for i, s := range f.def.Blueprint.Root.Stages {
		if s.Name == name {
			return i
		}
	}
	return -1
}

// limitLast is the place of the last stage a limit seat works; -1 when
// none does. The caller holds f.mu.
func (f *Factory) limitLast() int {
	last := -1
	if f.def.Blueprint == nil || f.def.Blueprint.Root == nil {
		return last
	}
	limit := map[string]bool{}
	for _, r := range f.slotsRoles() {
		limit[r.Name] = true
	}
	for i, s := range f.def.Blueprint.Root.Stages {
		if limit[s.Worker] {
			last = i
		}
	}
	return last
}

// owed says whether a task holds the team: driven now, or started and
// owed work by the team, and not waiting on the Lead or the owner
// (freesPlace). The caller holds f.mu.
func (f *Factory) owed(id string, it *Item) bool {
	return isTask(it) && !f.freesPlace(it) && (f.isActive(id) || f.teamOwes(it))
}

// pastStages says whether a run's step is past every stage: the report,
// the merge, rig-roll's check of a conflict fix, or the end.
func pastStages(step string) bool {
	switch step {
	case "report", "merge", "conflict", "goal", "goalsync", "done":
		return true
	}
	return false
}

// beforeStages says whether a run's step comes before its first stage.
func beforeStages(step string) bool {
	switch step {
	case "start", "restart", "size":
		return true
	}
	return false
}

// limitCount is how many tasks count against the limit seats' highest:
// those held by the team that have not got past the limit seats' last
// stage, or were sent back to it. The caller holds f.mu.
func (f *Factory) limitCount() int {
	last := f.limitLast()
	if !f.git || last < 0 {
		return f.openTasks()
	}
	n := 0
	for id, it := range f.items {
		if !f.owed(id, it) {
			continue
		}
		r := it.Run
		switch {
		case beforeStages(r.Step) || r.Stage == "":
			n++
		case pastStages(r.Step):
		default:
			if i := f.stageIndex(r.Stage); i < 0 || i <= last {
				n++
			}
		}
	}
	return n
}

// mostOf is the most copies a role may run now (mayRun, scaledown.go);
// copies still at work above it finish first. The caller holds f.mu.
func (f *Factory) mostOf(r *Role) int {
	var fixed *int
	if p := f.st.Pins[r.Name]; p != nil {
		fixed = &p.N
	}
	return mayRun(fixed, f.st.Config.NoScale, r.Lowest, r.Highest)
}

// laterFull is the first later seat (one whose stages all come after the
// limit seats' last) with more than twice its most copies of tasks waiting
// for it or at work on it, and that number; nil when there is none. The
// caller holds f.mu.
func (f *Factory) laterFull() (*Role, int) {
	last := f.limitLast()
	if !f.git || last < 0 {
		return nil, 0
	}
	first := map[string]int{}
	for i, s := range f.def.Blueprint.Root.Stages {
		if _, ok := first[s.Worker]; !ok {
			first[s.Worker] = i
		}
	}
	count := map[string]int{}
	for id, it := range f.items {
		if !f.owed(id, it) || beforeStages(it.Run.Step) || pastStages(it.Run.Step) {
			continue
		}
		if s := f.stageOf(it.Run.Stage); s != nil {
			count[s.Worker]++
		}
	}
	for _, r := range f.roles {
		i, ok := first[r.Name]
		if r.Name == f.def.Foreman || !ok || i <= last {
			continue
		}
		most := f.mostOf(r)
		if most < 1 {
			most = 1
		}
		if count[r.Name] > 2*most {
			return r, count[r.Name]
		}
	}
	return nil, 0
}

// newTaskHold says what keeps new tasks in line, with ahead more new tasks
// counted as begun: later is the later seat that is full, or nil when the
// limit seats are; n is how many tasks count there. held is false when a
// new task may start. The caller holds f.mu.
func (f *Factory) newTaskHold(ahead int) (later *Role, n int, held bool) {
	if n := f.limitCount(); n+ahead >= f.slots() {
		return nil, n, true
	}
	if r, k := f.laterFull(); r != nil {
		return r, k, true
	}
	return nil, 0, false
}

// taskPlace says where one open task stands; line is its place among the
// tasks that have not started (0 when it has started). The caller holds
// f.mu.
func (f *Factory) taskPlace(it *Item, line int) TaskPlace {
	p := TaskPlace{ID: it.ID, Title: it.Title, Text: it.Summary}
	r := it.Run
	asks, who := askWait(it)
	asks = f.named(asks)
	switch {
	case asks != "":
		// A stage waits for the answer to its member's question (asking.go).
		p.Phase, p.Short, p.Text = PhaseWaitsLead, f.named("Waits for the Lead"), asks
		if who == "you" {
			p.Phase, p.Short = PhaseWaitsOwner, "Waits for you"
		}
	case it.Lane == LaneStopped:
		p.Phase, p.Short = PhaseStopped, "Stopped"
	case it.Lane == LaneBlocked:
		p.Phase, p.Short = PhaseStopped, "Blocked"
	case it.Lane == LaneHanded && it.Away != nil:
		p.Phase, p.Short = PhaseHanded, "With "+it.Away.Name
		if it.Away.Trouble != "" {
			p.Short, p.Text = "Trouble at "+it.Away.Name, it.Away.Trouble
		}
	case f.stuckOf(it):
		p.Phase, p.Short, p.Text = PhaseStopped, "Stuck", "Stuck: its card is gone."
	case runCard(it) != nil:
		d := it.pending()
		switch {
		case d.To == "parent" && !d.Relayed && it.ownerPending() == nil:
			p.Phase, p.Short, p.Text = PhaseWaitsLead, "Waits for "+leadOf(d.Up), "Waiting for "+leadOf(d.Up)+" to answer "+d.ID+"."
		case d.To == "lead" && it.ownerPending() == nil:
			p.Phase, p.Short, p.Text = PhaseWaitsLead, f.named("Waits for the Lead"), f.named("Waiting for the Lead to answer ")+d.ID+"."
		case d.Kind == "merge":
			p.Phase, p.Short, p.Text = PhaseWaitsOwner, "Waits for your merge", "Waiting for you: the merge card "+d.ID+"."
		default:
			p.Phase, p.Short, p.Text = PhaseWaitsOwner, "Waits for you", "Waiting for you: "+d.ID+", "+ClipRunes(firstLine(d.Question), 160)
		}
	case f.isActive(it.ID):
		role := ""
		for _, r := range f.roles {
			if f.waitsForRole(r.Name, it.ID) {
				role = r.Name
			}
		}
		switch lw := f.leadWaitOf(it.ID); {
		case role != "":
			p.Phase, p.Short = PhaseWaitsRole, "Waits for "+f.memberName(role)
			if !strings.HasPrefix(p.Text, "Waiting for") {
				p.Text = "Waiting for " + f.memberName(role) + "."
			}
		case strings.HasPrefix(lw, f.named("Waiting for the Lead")):
			p.Phase, p.Short, p.Text = PhaseWaitsLead, f.named("Waits for the Lead"), lw
		case strings.HasPrefix(it.Summary, pauseWait):
			p.Phase, p.Short = PhaseGoesOn, "Paused"
		case strings.HasPrefix(it.Summary, drainWait):
			p.Phase, p.Short = PhaseGoesOn, "Waits for the rebuild"
		default:
			p.Phase, p.Short = PhaseRunning, "Running: starting"
			if r.Step != "start" {
				p.Short = "Running: " + f.named(runWord(r))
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
		p.Phase, p.Short, p.Text = PhaseWaitsMerge, "Waits for the merge of "+ahead, f.mergeWaitWords(it, ahead)
		if strings.HasPrefix(p.Text, togetherPrefix) {
			p.Short = "Checked together"
		}
	default:
		p.Phase, p.Short = PhaseGoesOn, "Goes on next"
		switch {
		case f.st.Pause != nil:
			p.Short, p.Text = "Paused", pauseSummary
		case f.drain:
			p.Short, p.Text = "Waits for the rebuild", drainWait+" no new stage starts."
		case !strings.HasPrefix(p.Text, "Going back") && !strings.HasPrefix(p.Text, "Held"):
			p.Text = "Started: it goes on (" + f.named(runWord(r)) + ") before any task that has not started."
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
	for i, it := range f.newLine() {
		seen[it.ID] = true
		line = append(line, f.taskPlace(it, i+1))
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

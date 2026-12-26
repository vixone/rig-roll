package factory

import (
	"errors"
	"fmt"
	"strings"
)

// MoveTask is the Lead's task_move: it changes the place of a task that
// waits in line. where is first, last, before or after; ref is the other
// task for before and after. It answers with the line in its new order.
func (f *Factory) MoveTask(member, id, where, ref string) (string, error) {
	if member != f.def.Foreman {
		return "", errors.New("Only the Lead can move tasks.")
	}
	return f.moveTask(f.Named("The Lead"), id, where, ref)
}

// MoveTaskByOwner is the owner's Run next, Move up and Move down on the page.
func (f *Factory) MoveTaskByOwner(id, where, ref string) (string, error) {
	return f.moveTask("You", id, where, ref)
}

func taskID(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

func (f *Factory) moveTask(who, id, where, ref string) (string, error) {
	id, ref, where = taskID(id), taskID(ref), strings.ToLower(strings.TrimSpace(where))
	f.mu.Lock()
	if err := f.canMove(id); err != nil {
		f.mu.Unlock()
		return "", err
	}
	var place string
	switch where {
	case "first":
		place = "to the front of the queue"
	case "last":
		place = "to the back of the queue"
	case "before", "after":
		if ref == "" {
			f.mu.Unlock()
			return "", fmt.Errorf("Say which task it goes %s.", where)
		}
		if ref == id {
			f.mu.Unlock()
			return "", fmt.Errorf("A task cannot go %s itself.", where)
		}
		if it := f.items[ref]; it == nil || it.Kind != "conversation" {
			err := f.noItem("task", ref)
			f.mu.Unlock()
			return "", err
		}
		if x := f.items[ref]; !f.inLine(x) || started(x) {
			f.mu.Unlock()
			return "", fmt.Errorf("Put it %s a task that is waiting in line.", where)
		}
		place = "to just " + where + " " + ref
	default:
		f.mu.Unlock()
		return "", errors.New("Say first, last, before or after.")
	}
	// Only its own rank changes, among the tasks that have not started.
	it := f.items[id]
	old := f.newLine()
	var others []*Item
	at := 0
	for _, x := range old {
		if x == it {
			continue
		}
		if x.ID == ref {
			at = len(others)
		}
		others = append(others, x)
	}
	switch where {
	case "first":
		at = 0
	case "last":
		at = len(others)
	case "after":
		at++
	}
	if at < len(old) && old[at] == it {
		list := f.queueList()
		f.mu.Unlock()
		return id + " is already there.\n\n" + list, nil
	}
	f.placeAt(it, others, at)
	f.tidyStarting()
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: who + " moved this " + place + ".", At: now()})
	f.saveItem(it)
	f.saveState()
	list := f.queueList()
	f.mu.Unlock()
	f.wakeEngine()
	f.changed()
	return "Moved " + id + " " + place + ".\n\n" + list, nil
}

// canMove says why a task cannot be moved, or nil. The caller holds f.mu.
func (f *Factory) canMove(id string) error {
	it := f.items[id]
	switch {
	case it == nil || it.Kind != "conversation":
		return f.noItem("task", id)
	case it.State == "done" || it.Run == nil || it.Run.Step == "done" || it.Run.Paused == "closed":
		return fmt.Errorf("%s is finished, so it cannot be moved.", id)
	case inBacklog(it):
		return errBacklog(id)
	case f.isActive(id):
		return fmt.Errorf("%s is running now. Only waiting tasks can be moved.", id)
	case started(it):
		return fmt.Errorf("%s has started, so it has no place in line: it goes on before every task that has not started. Only tasks that have not started can be moved.", id)
	case !f.inLine(it):
		return fmt.Errorf("%s is not waiting in line.", id)
	}
	return nil
}

// tidyStarting keeps "Starting." on the first task that will start, after
// the line changed. The caller holds f.mu.
func (f *Factory) tidyStarting() {
	var first *Item
	line := f.line()
	for _, it := range line {
		if waitingToStart(it.Summary) {
			first = it
			break
		}
	}
	moved := false
	for _, it := range line {
		if it != first && it.Summary == "Starting." {
			it.Summary = "Queued."
			if s := f.queuedText(it); s != "" {
				it.Summary = s
			}
			f.saveItem(it)
			moved = true
		}
	}
	if moved && first != nil && first.Summary != "Starting." {
		first.Summary = "Starting."
		f.saveItem(first)
	}
}

// QueueList is the Lead's task_list: the tasks running now and those
// waiting in line, in the order they start.
func (f *Factory) QueueList() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queueList()
}

// QueueListBacklog is task_list with backlog true: the same, and every
// task in the Backlog.
func (f *Factory) QueueListBacklog() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queueList() + "\n\n" + f.backlogList()
}

func (f *Factory) queueList() string {
	var b strings.Builder
	var run, wait, line []TaskPlace
	for _, p := range f.places() {
		switch p.Phase {
		case PhaseRunning:
			run = append(run, p)
		case PhaseNotStarted:
			line = append(line, p)
		case PhaseStopped:
			// Said under "Open, not in line" with what to do.
		default:
			wait = append(wait, p)
		}
	}
	if len(run) == 0 {
		b.WriteString("Running: nothing.\n")
	} else {
		var names []string
		for _, p := range run {
			names = append(names, fmt.Sprintf("%s %q (%s)", p.ID, p.Title, strings.TrimPrefix(p.Short, "Running: ")))
		}
		b.WriteString("Running: " + strings.Join(names, ", ") + ".\n")
	}
	if len(wait) > 0 {
		b.WriteString("Started, waiting (these go before any task that has not started):")
		for _, p := range wait {
			fmt.Fprintf(&b, "\n- %s %q: %s", p.ID, p.Title, p.Text)
			if n := f.items[p.ID]; f.needsWords(n) != "" && !f.needsMet(n) {
				b.WriteString(" It " + f.needsWords(n) + ".")
			}
		}
		b.WriteString("\n")
	}
	if len(line) == 0 {
		b.WriteString("No tasks are waiting in line.")
	} else {
		b.WriteString("In line, not started yet:")
		for _, p := range line {
			state := "waiting"
			if n := f.needsWords(f.items[p.ID]); n != "" {
				state += "; " + n
			}
			fmt.Fprintf(&b, "\n%d. %s %q (%s)", p.Line, p.ID, p.Title, state)
		}
	}
	if l := f.backlogLine(); l != "" {
		b.WriteString("\n" + l)
	}
	// What the owner's page shows as open or waiting, so the Lead's view
	// matches it.
	out, cards := f.notInLine(), f.cardsList()
	if len(out) > 0 {
		b.WriteString("\nOpen, not in line:")
		for _, l := range out {
			b.WriteString("\n- " + l)
		}
	}
	if len(cards) > 0 {
		b.WriteString("\nOpen cards:")
		for _, l := range cards {
			b.WriteString("\n- " + l)
		}
	}
	if len(out) == 0 && len(cards) == 0 {
		b.WriteString("\nNo task is stuck and no card is waiting.")
	}
	// How many copies each role runs and its lowest to highest.
	b.WriteString("\n" + f.teamLine(f.st.ScaleSeq))
	return b.String()
}

// summaryOf is an item's line for the page, with its place in line. The
// caller holds f.mu.
func (f *Factory) summaryOf(it *Item) *ItemSummary {
	s := it.summary()
	if it.Kind == "conversation" {
		s.LeadWait = f.leadWaitOf(it.ID)
		s.Limit = f.limitWords(it)
		s.Stuck = f.stuckOf(it)
		s.AtWork = f.atWorkOf(it)
		s.Needs, s.Held = f.needsOf(it), f.heldOf(it)
		if f.inGoal(it) {
			s.PartOf = it.PartOf
		}
		s.Goal = f.goalView(it)
	}
	if inBacklog(it) {
		s.Phase, s.Place, s.PlaceText = PhaseBacklog, LaneName(LaneBacklog), it.Summary
	}
	if openTask(it) {
		// The same words as task_list and Scaling (place.go). Only a
		// task that has not started has a place in line.
		line := 0
		if !started(it) && f.inLine(it) {
			line = 1
			for _, x := range f.items {
				if x != it && f.inLine(x) && !started(x) && byRank(x, it) {
					line++
				}
			}
		}
		p := f.taskPlace(it, line)
		if p.Phase == PhaseNotStarted && line == 0 {
			p.Phase, p.Short = PhaseStopped, "Stuck"
		}
		s.Phase, s.Place, s.PlaceText = p.Phase, p.Short, p.Text
		s.Queue = p.Line
	}
	return s
}

// queueMoved tells the page about every task whose place in line changed
// since it was last told, or that left the line, so no "In line N" tag
// goes stale. saveState calls it; the caller holds f.mu.
func (f *Factory) queueMoved() {
	was := map[string]int{}
	for i, id := range f.lastQueue {
		was[id] = i + 1
	}
	var moved []string
	line := idsOf(f.line())
	for i, id := range line {
		if was[id] != i+1 {
			moved = append(moved, id)
		}
		delete(was, id)
	}
	for id := range was {
		moved = append(moved, id) // it left the line
	}
	f.lastQueue = line
	for _, id := range moved {
		if it := f.items[id]; it != nil {
			f.log.add(Event{Kind: "item", Item: f.summaryOf(it)})
		}
	}
}

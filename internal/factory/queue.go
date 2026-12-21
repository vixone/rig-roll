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
	return f.moveTask("The Lead", id, where, ref)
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
			f.mu.Unlock()
			return "", fmt.Errorf("There is no task %s.", ref)
		}
		if !inList(f.st.Queue, ref) {
			f.mu.Unlock()
			return "", fmt.Errorf("Put it %s a task that is waiting in line.", where)
		}
		place = "to just " + where + " " + ref
	default:
		f.mu.Unlock()
		return "", errors.New("Say first, last, before or after.")
	}
	old := append([]string(nil), f.st.Queue...)
	q := make([]string, 0, len(old))
	for _, x := range old {
		if x != id {
			q = append(q, x)
		}
	}
	switch where {
	case "first":
		q = append([]string{id}, q...)
	case "last":
		q = append(q, id)
	default:
		at := 0
		for i, x := range q {
			if x == ref {
				at = i
			}
		}
		if where == "after" {
			at++
		}
		q = append(q[:at], append([]string{id}, q[at:]...)...)
	}
	if strings.Join(q, " ") == strings.Join(old, " ") {
		list := f.queueList()
		f.mu.Unlock()
		return id + " is already there.\n\n" + list, nil
	}
	f.st.Queue = q
	f.tidyStarting()
	it := f.items[id]
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: who + " moved this " + place + ".", At: now()})
	f.saveItem(it)
	// The other tasks whose place changed show their new place too.
	for i, x := range q {
		if x != id && (i >= len(old) || old[i] != x) {
			if o := f.items[x]; o != nil {
				f.emit(Event{Kind: "item", Item: f.summaryOf(o)})
			}
		}
	}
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
		return fmt.Errorf("There is no task %s.", id)
	case f.isActive(id):
		return fmt.Errorf("%s is running now. Only waiting tasks can be moved.", id)
	case it.State == "done" || it.Run == nil || it.Run.Step == "done" || it.Run.Paused == "closed":
		return fmt.Errorf("%s is finished, so it cannot be moved.", id)
	case !inList(f.st.Queue, id):
		return fmt.Errorf("%s is not waiting in line.", id)
	}
	return nil
}

// tidyStarting keeps "Starting." on the first task that will start, after
// the line changed. The caller holds f.mu.
func (f *Factory) tidyStarting() {
	var first string
	for _, q := range f.st.Queue {
		if it := f.items[q]; it != nil && it.Run != nil && it.Run.Paused == "" && waitingToStart(it.Summary) {
			first = q
			break
		}
	}
	moved := false
	for _, q := range f.st.Queue {
		if it := f.items[q]; it != nil && q != first && it.Summary == "Starting." {
			it.Summary = "Queued."
			if s := f.queuedText(); s != "" {
				it.Summary = s
			}
			f.saveItem(it)
			moved = true
		}
	}
	if it := f.items[first]; moved && it != nil && it.Summary != "Starting." {
		it.Summary = "Starting."
		f.saveItem(it)
	}
}

// QueueList is the Lead's task_list: the tasks running now and those
// waiting in line, in the order they start.
func (f *Factory) QueueList() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queueList()
}

func (f *Factory) queueList() string {
	var b strings.Builder
	name := func(id string) string {
		if it := f.items[id]; it != nil {
			return fmt.Sprintf("%s %q", id, it.Title)
		}
		return id
	}
	if len(f.st.Active) == 0 {
		b.WriteString("Running: nothing.\n")
	} else {
		var names []string
		for _, id := range f.st.Active {
			names = append(names, name(id))
		}
		b.WriteString("Running: " + strings.Join(names, ", ") + ".\n")
	}
	if len(f.st.Queue) == 0 {
		b.WriteString("No tasks are waiting in line.")
	} else {
		b.WriteString("In line:")
		for i, id := range f.st.Queue {
			fmt.Fprintf(&b, "\n%d. %s (%s)", i+1, name(id), f.waitWord(f.items[id]))
		}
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

// waitWord says in plain words why a task in line waits.
func (f *Factory) waitWord(it *Item) string {
	if it == nil || it.Run == nil {
		return "waiting"
	}
	switch it.Run.Paused {
	case "decision":
		if it.pending() == nil {
			return "stuck: its card is gone"
		}
		return "waiting on a card"
	case "stopped", "declined":
		return "stopped"
	case "closed":
		return "stuck: closed but open"
	}
	if it.Run.Step == "merge" {
		return "waiting to merge"
	}
	return "waiting"
}

// summaryOf is an item's line for the page, with its place in line. The
// caller holds f.mu.
func (f *Factory) summaryOf(it *Item) *ItemSummary {
	s := it.summary()
	if it.Kind == "conversation" {
		s.LeadWait = f.leadWaitOf(it.ID)
		s.Stuck = f.stuckOf(it)
	}
	for i, q := range f.st.Queue {
		if q == it.ID {
			s.Queue = i + 1
			break
		}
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
	for i, id := range f.st.Queue {
		if was[id] != i+1 {
			moved = append(moved, id)
		}
		delete(was, id)
	}
	for id := range was {
		moved = append(moved, id) // it left the line
	}
	f.lastQueue = append(f.lastQueue[:0], f.st.Queue...)
	for _, id := range moved {
		if it := f.items[id]; it != nil {
			f.log.add(Event{Kind: "item", Item: f.summaryOf(it)})
		}
	}
}

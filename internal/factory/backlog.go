package factory

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// The Backlog lane (T-147; flow design §6): work for later. A task there
// has its title and its request and nothing else: no branch of its own (one
// parked from Stopped keeps the branch it had), no seat, no place in line.
// The line does not read its lane, so nothing starts it, and it is left out
// of the open tasks, the watchdog and the scaling. Only the owner or the
// Lead moves a task in or out (lanes.go, handMove).

// backlogText is the summary of a task in the Backlog.
const backlogText = "In the Backlog, kept for later. Move it to Waiting to start it."

// inBacklog says whether a task is kept for later.
func inBacklog(it *Item) bool {
	return isTask(it) && it.Lane == LaneBacklog
}

// unstarted says whether nothing of a task has begun: no step of its run,
// no stage, no branch.
func unstarted(it *Item) bool {
	return !started(it) && len(it.Run.Log) == 0 && it.Branch == ""
}

// stopping says whether a copy's turn on the task is still ending. Call
// with f.mu held.
func (f *Factory) stopping(id string) bool {
	for _, t := range f.ending {
		if t == id {
			return true
		}
	}
	return false
}

func errBacklog(id string) error {
	return errors.New(id + " is in the Backlog. Move it to Waiting to start it.")
}

// newTaskLane checks the lane a new task is asked for.
func newTaskLane(lane string) (string, error) {
	switch l := strings.ToLower(strings.TrimSpace(lane)); l {
	case "", LaneWaiting:
		return LaneWaiting, nil
	case LaneBacklog:
		return l, nil
	}
	return "", fmt.Errorf("A new task goes to waiting or backlog, not to %q.", lane)
}

// backlogTasks are the tasks in the Backlog, the longest there first. Call
// with f.mu held.
func (f *Factory) backlogTasks() []*Item {
	var out []*Item
	for _, it := range f.items {
		if it.Kind == "conversation" && inBacklog(it) {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LaneAt != out[j].LaneAt {
			return out[i].LaneAt < out[j].LaneAt
		}
		return idNum(out[i].ID) < idNum(out[j].ID)
	})
	return out
}

// backlogAge is how long a task has been in the Backlog, in whole days: a
// finer age would change "The line now" (memory.go) at every turn.
func backlogAge(it *Item) string {
	n := int(math.Floor(ageOf(it.LaneAt, time.Now()) / (24 * 60 * 60)))
	if n < 1 {
		return "less than a day"
	}
	return fmt.Sprintf("%d %s", n, plural2(n, "day", "days"))
}

// backlogLine is task_list's one line for the Backlog, or "" when it is
// empty: "Backlog: 7 tasks, the oldest 3 days". Call with f.mu held.
func (f *Factory) backlogLine() string {
	ts := f.backlogTasks()
	if len(ts) == 0 {
		return ""
	}
	return fmt.Sprintf("Backlog: %d %s, the oldest %s", len(ts), plural2(len(ts), "task", "tasks"), backlogAge(ts[0]))
}

// backlogList names every task in the Backlog. Call with f.mu held.
func (f *Factory) backlogList() string {
	ts := f.backlogTasks()
	if len(ts) == 0 {
		return "The Backlog is empty."
	}
	b := "In the Backlog, the oldest first:"
	for _, it := range ts {
		b += fmt.Sprintf("\n- %s %q (%s", it.ID, it.Title, backlogAge(it))
		if it.Branch != "" {
			b += ", parked with work on its branch"
		}
		if n := f.needsWords(it); n != "" {
			b += "; " + n
		}
		b += ")"
	}
	return b
}

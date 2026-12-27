package factory

import (
	"cmp"
	"slices"
	"strings"
)

// What a team's line in the bar says (T-426): the first tasks under way and the
// day's figures. The hub page reads it often, so it looks at each task in
// memory once and reads the archive only for a team with no done task there.

const cardTasks = 3

// CardView is what GET /api/hub says of a team for its line in the bar.
type CardView struct {
	// Tasks are those that wait on the owner, then those under way, three at
	// most; More is how many did not fit.
	Tasks []CardTask `json:"tasks"`
	More  int        `json:"more,omitempty"`
	// Under is counted as the team's page counts it (underRow in
	// internal/web/page.html); Done is what was merged or done today.
	Under int `json:"under"`
	Done  int `json:"done"`
	// Any: the team has had a task. Last is the latest done one.
	Any  bool      `json:"any"`
	Last *CardLast `json:"last,omitempty"`
}

// CardTask is one listed task. Ask is what a waiting one asks; Member and
// Copy say who works on another; Since is when the wait or the stage began.
type CardTask struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Ask    string `json:"ask,omitempty"`
	Member string `json:"member,omitempty"`
	Copy   string `json:"copy,omitempty"`
	Since  string `json:"since,omitempty"`
}

// CardLast is the latest task done.
type CardLast struct {
	Title string `json:"title"`
	At    string `json:"at"`
}

// TeamCard builds the team's card. Called without f.mu held.
func (f *Factory) TeamCard() *CardView {
	c, archived := f.teamCard()
	if c.Last == nil && archived {
		f.loadArchive()
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, it := range f.arch {
			c.lastOf(it)
		}
	}
	return c
}

func (f *Factory) teamCard() (*CardView, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := &CardView{Tasks: []CardTask{}, Any: f.archN > 0}
	listed := map[string]bool{}
	var waits []CardTask
	for _, w := range f.waiting() {
		it := f.items[w.Item]
		task := it
		if p := f.items[task.Parent]; task.Parent != "" && p != nil {
			task = p
		}
		if f.inGoal(task) {
			task = f.find(task.PartOf)
		}
		if listed[task.ID] {
			continue
		}
		listed[task.ID] = true
		waits = append(waits, CardTask{ID: task.ID, Title: task.Title, Ask: w.Kind, Since: cmp.Or(it.ownerPending().Asked, task.LaneAt)})
	}
	slices.SortStableFunc(waits, func(a, b CardTask) int { return strings.Compare(a.Since, b.Since) })

	var under []CardTask
	for _, it := range f.items {
		conv := it.Kind == "conversation"
		if conv && f.inGoal(it) {
			continue
		}
		if it.Member == f.def.Foreman && (it.Ended == "merged" || !f.git && it.State == "done" && it.Ended == "") &&
			atTime(it.Updated).Local().Format("2006-01-02") == today() {
			c.Done++
		}
		if !conv {
			continue
		}
		c.Any = true
		c.lastOf(it)
		switch it.Lane {
		case "", LaneBacklog, LaneWaiting, LaneOwner, LaneDone, LaneStopped:
			continue
		case LaneBlocked: // a goal whose pieces are tasks is under way
			if it.Goal == nil || !slices.ContainsFunc(it.Goal.Pieces, func(p Piece) bool { return p.Task != "" }) {
				continue
			}
		}
		c.Under++
		if listed[it.ID] {
			continue
		}
		row := CardTask{ID: it.ID, Title: it.Title, Since: it.LaneAt}
		if a := f.atWorkOf(it); a != nil && a.role != "" {
			row.Member, row.Copy = a.role, a.Name
		}
		under = append(under, row)
	}
	// Those with someone at work first, then by number.
	slices.SortFunc(under, func(a, b CardTask) int {
		return cmp.Or(cmp.Compare(min(len(b.Member), 1), min(len(a.Member), 1)), cmp.Compare(idNum(a.ID), idNum(b.ID)), strings.Compare(a.ID, b.ID))
	})
	all := append(waits, under...)
	n := min(len(all), cardTasks)
	c.Tasks = append(c.Tasks, all[:n]...)
	c.More = len(all) - n
	return c, f.archN > 0
}

// lastOf keeps the task if it is the latest done one so far.
func (c *CardView) lastOf(it *Item) {
	if it.Kind != "conversation" || it.State != "done" || it.Lane == LaneStopped || it.Ended == "stopped" || !strings.HasPrefix(it.ID, "T-") || it.PartOf != "" {
		return
	}
	if at := cmp.Or(it.LaneAt, it.Updated); c.Last == nil || at > c.Last.At {
		c.Last = &CardLast{Title: it.Title, At: at}
	}
}

package factory

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Result is the record of a finished conversation (8.6, Results).
type Result struct {
	Ended   string         `json:"ended"`
	Seconds float64        `json:"seconds"` // from the owner's request to the end
	Cost    float64        `json:"cost"`
	Visits  map[string]int `json:"visits"`
	Stages  []StageRun     `json:"stages"`
	Check   string         `json:"check"` // passed | failed | none
	Merged  bool           `json:"merged"`
	Outcome string         `json:"outcome"` // the conversation's last summary
	Route   string         `json:"route,omitempty"`
	// Criteria is how many criteria were met, such as "2/3"; empty when
	// none was judged. SentBack is how often the task went back to a stage;
	// records from before T-140 have none.
	Criteria string `json:"criteria,omitempty"`
	SentBack *int   `json:"sentBack,omitempty"`
}

// resultOf makes a finished conversation's record. The caller holds f.mu.
func (f *Factory) resultOf(it *Item) *Result {
	r := &Result{Ended: now(), Cost: it.Cost, Visits: map[string]int{}, Check: "none", Outcome: it.Summary}
	if t, err := time.Parse(time.RFC3339, it.Created); err == nil {
		// The time it was kept for later in the Backlog is not work time.
		r.Seconds = max(0, time.Since(t).Round(time.Second).Seconds()-it.Parked)
	}
	if it.Run != nil {
		r.Route = it.Run.Route
		r.Stages = append([]StageRun(nil), it.Run.Log...)
		for _, s := range it.Run.Log {
			r.Visits[s.Stage]++
		}
		back := f.sentBack(it.Run.Log)
		r.SentBack = &back
		if met, judged := metCount(it.Run.Criteria); judged {
			r.Criteria = fmt.Sprintf("%d/%d", met, len(it.Run.Criteria))
		}
	}
	if it.Check != nil {
		r.Check = "failed"
		if it.Check.OK {
			r.Check = "passed"
		}
	}
	r.Merged = it.Ended == EndMerged || it.Ended == "" && strings.HasPrefix(it.Summary, "Merged into")
	return r
}

// sentBack counts the stage runs that went back: to the same stage as the
// run before, or to an earlier one of the blueprint, whoever caused it (the
// Reviewer, the Lead, the owner's Other, a conflict, a move by hand). A
// stage the blueprint no longer has does not count. The caller holds f.mu.
func (f *Factory) sentBack(log []StageRun) int {
	at := map[string]int{}
	for i, s := range f.def.Blueprint.Root.Stages {
		at[s.Name] = i
	}
	n, last := 0, -1
	for _, s := range log {
		i, ok := at[s.Stage]
		if !ok {
			continue
		}
		if i <= last {
			n++
		}
		last = i
	}
	return n
}

// ResultRow is one finished conversation in Results.
type ResultRow struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Result *Result `json:"result"`
}

// Results lists the records of finished conversations, newest first; those
// that ended in the same second go in newerItem's order.
func (f *Factory) Results() []ResultRow {
	f.loadArchive()
	f.mu.Lock()
	defer f.mu.Unlock()
	var ended []*Item
	for _, it := range f.withArchived() {
		if it.Kind == "conversation" && it.Result != nil {
			ended = append(ended, it)
		}
	}
	sort.Slice(ended, func(i, j int) bool {
		a, b := ended[i], ended[j]
		if a.Result.Ended != b.Result.Ended {
			return a.Result.Ended > b.Result.Ended
		}
		return newerItem(a, b)
	})
	rows := make([]ResultRow, len(ended))
	for i, it := range ended {
		rows[i] = ResultRow{ID: it.ID, Title: it.Title, Result: it.Result}
	}
	return rows
}

// ResultTotals sums every finished conversation, for the tiles above the
// Results table.
type ResultTotals struct {
	Tasks   int     `json:"tasks"`
	Merged  int     `json:"merged"`
	Checked int     `json:"checked"` // tasks whose check ran
	Passed  int     `json:"passed"`
	Seconds float64 `json:"seconds"`
	Cost    float64 `json:"cost"`
}

// ResultsPage is the newest rows of Results with totals over all of them.
type ResultsPage struct {
	Rows   []ResultRow  `json:"rows"`
	Total  int          `json:"total"`
	Totals ResultTotals `json:"totals"`
}

// ResultsPage gives the newest limit rows (all when limit is 0 or less) and
// totals over every finished conversation.
// A task's cost is that of its conversations (usage.go).
func (f *Factory) ResultsPage(limit int) ResultsPage {
	rows := f.Results()
	if costs := f.taskCosts(); costs != nil {
		for i, r := range rows {
			// One whose files are gone keeps the cost written down with it.
			if c, ok := costs[r.ID]; ok {
				x := *r.Result
				x.Cost = c
				rows[i].Result = &x
			}
		}
	}
	return pageOf(rows, limit)
}

func pageOf(rows []ResultRow, limit int) ResultsPage {
	p := ResultsPage{Rows: rows, Total: len(rows)}
	for _, r := range rows {
		x := r.Result
		p.Totals.Tasks++
		p.Totals.Seconds += x.Seconds
		p.Totals.Cost += x.Cost
		if x.Merged {
			p.Totals.Merged++
		}
		if x.Check != "none" && x.Check != "" {
			p.Totals.Checked++
			if x.Check == "passed" {
				p.Totals.Passed++
			}
		}
	}
	if limit > 0 && limit < len(rows) {
		p.Rows = rows[:limit]
	}
	return p
}

func since(start string) float64 {
	t, err := time.Parse(time.RFC3339, start)
	if err != nil {
		return 0
	}
	return time.Since(t).Round(time.Second).Seconds()
}

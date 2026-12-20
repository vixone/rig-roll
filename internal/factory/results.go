package factory

import (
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
}

// resultOf makes a finished conversation's record. The caller holds f.mu.
func (f *Factory) resultOf(it *Item) *Result {
	r := &Result{Ended: now(), Cost: it.Cost, Visits: map[string]int{}, Check: "none", Outcome: it.Summary}
	if t, err := time.Parse(time.RFC3339, it.Created); err == nil {
		r.Seconds = time.Since(t).Round(time.Second).Seconds()
	}
	if it.Run != nil {
		r.Route = it.Run.Route
		r.Stages = append([]StageRun(nil), it.Run.Log...)
		for _, s := range it.Run.Log {
			r.Visits[s.Stage]++
		}
	}
	if it.Check != nil {
		r.Check = "failed"
		if it.Check.OK {
			r.Check = "passed"
		}
	}
	r.Merged = strings.HasPrefix(it.Summary, "Merged into")
	return r
}

// ResultRow is one finished conversation in Results.
type ResultRow struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Result *Result `json:"result"`
}

// Results lists the records of finished conversations, newest first.
func (f *Factory) Results() []ResultRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	rows := []ResultRow{}
	for _, it := range f.items {
		if it.Kind == "conversation" && it.Result != nil {
			rows = append(rows, ResultRow{ID: it.ID, Title: it.Title, Result: it.Result})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Result.Ended > rows[j].Result.Ended })
	return rows
}

func since(start string) float64 {
	t, err := time.Parse(time.RFC3339, start)
	if err != nil {
		return 0
	}
	return time.Since(t).Round(time.Second).Seconds()
}

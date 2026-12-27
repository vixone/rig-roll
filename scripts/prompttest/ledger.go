package main

// The money. ledger.json holds every run ever started, so the limit is on the
// whole trial, over all the times the script runs. git does not hold it: a new
// clone starts with an empty one.

import (
	"sync"

	"rigroll/internal/store"
)

const (
	limit   = 30.0 // dollars at list prices, for the whole trial
	reserve = 1.50 // what one run is counted as until it has reported
	perRun  = 1.30 // the run's own spend limit in rig-roll
)

// cell is one run the trial wants: a team, a job, old or new prompts.
type cell struct {
	Team  string `json:"team"`
	Job   string `json:"job"`
	Arm   string `json:"arm"`
	Round int    `json:"round"`
}

type entry struct {
	cell
	// State is running, done (judged) or infra: something outside the team
	// went wrong, so it is no job run, but it cost what it cost.
	State  string   `json:"state"`
	OK     bool     `json:"ok"`
	Why    string   `json:"why,omitempty"`
	Cost   float64  `json:"cost"`
	Secs   float64  `json:"secs"`
	Base   string   `json:"base,omitempty"` // the commit of the old prompts
	Head   string   `json:"head,omitempty"` // and of the new ones
	Models []string `json:"models,omitempty"`
}

type ledger struct {
	mu      sync.Mutex
	path    string
	cap     float64
	Entries []*entry `json:"entries"`
}

func openLedger(path string, cap float64) (*ledger, error) {
	l := &ledger{path: path, cap: min(cap, limit)}
	_, err := store.ReadJSON(path, l)
	return l, err
}

func (l *ledger) sum() (total float64) {
	for _, e := range l.Entries {
		total += e.Cost
	}
	return total
}

func (l *ledger) spent() float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sum()
}

// reserve counts a run at its full reserve and notes it, or gives nil when it
// could take the trial past the limit.
func (l *ledger) reserve(c cell) *entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sum()+reserve > l.cap {
		return nil
	}
	e := &entry{cell: c, State: "running", Cost: reserve}
	l.Entries = append(l.Entries, e)
	if l.save() != nil {
		return nil // money that is not written down is not spent
	}
	return e
}

func (l *ledger) finish(e *entry, got entry) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	got.cell = e.cell
	*e = got
	return l.save()
}

func (l *ledger) done(c cell) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.Entries {
		if e.cell == c && e.State == "done" {
			return true
		}
	}
	return false
}

func (l *ledger) save() error {
	return store.WriteJSON(l.path, l)
}

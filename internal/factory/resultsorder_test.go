package factory

import (
	"strings"
	"testing"
)

// Tasks that ended in the same second (T-162): Results lists them in one
// order on every look, and a limit always cuts off the same rows.
func TestResultsOfOneSecondKeepTheirOrder(t *testing.T) {
	const same, early, late = "2026-12-22T10:00:00Z", "2026-12-01T10:00:00Z", "2026-12-05T10:00:00Z"
	ended := func(id, end, created string) *Item {
		return &Item{ID: id, Kind: "conversation", Member: "lead", State: "done", Created: created, Result: &Result{Ended: end}}
	}
	f := idleWith(t,
		ended("T-1", "2026-12-22T10:00:01Z", early), // the newest Ended goes first
		ended("T-2", same, early), ended("T-9", same, early), ended("T-10", same, early),
		ended("C-9", same, early), // of T-9's number: by id
		ended("T-3", same, late),  // the newest Created goes before a higher number
		ended("T-11", "2026-12-22T09:59:59Z", late))
	ids := func(rows []ResultRow) string {
		var out []string
		for _, r := range rows {
			out = append(out, r.ID)
		}
		return strings.Join(out, " ")
	}
	for i := 0; i < 50; i++ {
		if got, want := ids(f.Results()), "T-1 T-3 T-10 T-9 C-9 T-2 T-11"; got != want {
			t.Fatalf("call %d: %s, want %s", i+1, got, want)
		}
		if got, want := ids(f.ResultsPage(3).Rows), "T-1 T-3 T-10"; got != want {
			t.Fatalf("call %d with a limit of 3: %s, want %s", i+1, got, want)
		}
	}
}

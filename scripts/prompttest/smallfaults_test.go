package main

import (
	"strings"
	"testing"
)

// The table of the splitting trial counts its own jobs, not the others'.
func TestTheSplittingTableShowsItsOwnJobs(t *testing.T) {
	l := &ledger{cap: splitLimit}
	l.Entries = []*entry{{cell: cell{Team: "debug", Job: faults.name, Arm: "new", Round: 1}, State: "done", OK: true}}
	got := report(l)
	if !strings.Contains(got, "| independent | groundwork | single | two-faults |\n") || !strings.Contains(got, "| 0/0 | 0/0 | 0/0 | 1/1 |\n") {
		t.Fatalf("table:\n%s", got)
	}
}

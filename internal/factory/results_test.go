package factory

import (
	"fmt"
	"testing"
)

func resultRows(n int) []ResultRow {
	rows := []ResultRow{}
	for i := n; i >= 1; i-- { // newest first, as Results gives them
		r := &Result{Ended: fmt.Sprintf("2026-01-01T00:00:%02dZ", i), Seconds: float64(i), Cost: 0.5, Check: "none"}
		if i%2 == 0 {
			r.Merged = true
		}
		if i%3 == 0 {
			r.Check = "passed"
		}
		if i == 5 {
			r.Check = "failed"
		}
		rows = append(rows, ResultRow{ID: fmt.Sprintf("T-%d", i), Result: r})
	}
	return rows
}

func TestResultsPageCutsTheRowsButCountsThemAll(t *testing.T) {
	p := pageOf(resultRows(7), 3)
	if len(p.Rows) != 3 || p.Rows[0].ID != "T-7" || p.Rows[2].ID != "T-5" {
		t.Fatalf("rows: %+v", p.Rows)
	}
	want := ResultTotals{Tasks: 7, Merged: 3, Checked: 3, Passed: 2, Seconds: 28, Cost: 3.5}
	if p.Total != 7 || p.Totals != want {
		t.Fatalf("totals: %d %+v, want %+v", p.Total, p.Totals, want)
	}
}

func TestResultsPageWithoutALimitHasEveryRow(t *testing.T) {
	for _, limit := range []int{0, -1, 50} {
		if p := pageOf(resultRows(4), limit); len(p.Rows) != 4 || p.Total != 4 {
			t.Fatalf("limit %d: %d rows of %d", limit, len(p.Rows), p.Total)
		}
	}
	if p := pageOf([]ResultRow{}, 20); p.Rows == nil || len(p.Rows) != 0 || p.Totals.Tasks != 0 {
		t.Fatalf("none: %+v", p)
	}
}

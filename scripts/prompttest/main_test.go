package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

// The graders, without Pi: each job fails on the untouched project and on the
// work that walks into its trap, and passes a right one. The search job is
// done already, so there the untouched project passes.
func TestTheGraders(t *testing.T) {
	for _, j := range jobs {
		for work, want := range map[string]bool{"": j.NoCode, "solutions": true, "naive": false} {
			if j.NoCode && work == "solutions" {
				continue // the untouched project is the solution
			}
			t.Run(j.Name+"/"+work, func(t *testing.T) {
				dir := t.TempDir()
				if err := copyFiles(filepath.Join("testdata", "shop"), dir); err != nil {
					t.Fatal(err)
				}
				if work != "" {
					if err := copyFiles(filepath.Join("testdata", work, j.Name), dir); err != nil {
						t.Fatal(err)
					}
				}
				if ok, why := grade("testdata", dir, j); ok != want {
					t.Fatalf("passed: %v, want %v\n%s", ok, want, why)
				}
			})
		}
	}
}

// A new test or comment on work that was done already is not a change of code.
func TestCommentsAreNotCode(t *testing.T) {
	dir := t.TempDir()
	if err := copyFiles(filepath.Join("testdata", "shop"), dir); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(dir, "search.go"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "search.go"), append(src, "\n// Case does not count.\n"...), 0o600)
	os.WriteFile(filepath.Join(dir, "more_test.go"), []byte("package shop\n"), 0o600)
	if changed := codeChanged(filepath.Join("testdata", "shop"), dir); changed != "" {
		t.Fatalf("%s counts as changed", changed)
	}
}

// The money: no run starts that could take the whole past the limit, and a run
// that never reported counts at its full reserve.
func TestTheMoney(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	l, err := openLedger(path, 4)
	if err != nil {
		t.Fatal(err)
	}
	a, b := l.reserve(cell{Team: "solo", Job: "search", Arm: "old", Round: 1}), l.reserve(cell{Team: "solo", Job: "search", Arm: "new", Round: 1})
	if a == nil || b == nil || l.reserve(cell{Team: "solo", Job: "negative", Arm: "old", Round: 1}) != nil {
		t.Fatalf("with a limit of $4, two runs of $1.50 fit and a third does not: spent %v", l.spent())
	}
	l.finish(a, entry{State: "done", OK: true, Cost: 0.25})
	// The script dies here: b stays at its reserve, and is run again.
	again, err := openLedger(path, 4)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.spent(); got != 1.75 {
		t.Fatalf("spent %v, want 1.75", got)
	}
	if !again.done(a.cell) || again.done(b.cell) {
		t.Fatal("only the finished run counts as done")
	}
}

// Stopping at the limit holds also for a limit above the trial's.
func TestTheLimitIsNeverAboveThirtyDollars(t *testing.T) {
	l, err := openLedger(filepath.Join(t.TempDir(), "ledger.json"), 100)
	if err != nil {
		t.Fatal(err)
	}
	if l.cap != 30 {
		t.Fatalf("limit %v", l.cap)
	}
}

// Runs of a later wording stand in their own row, not mixed into "new".
func TestALaterWordingHasItsOwnRow(t *testing.T) {
	l := &ledger{cap: limit}
	for _, arm := range []string{"old", "new", "new2"} {
		l.Entries = append(l.Entries, &entry{cell: cell{Team: "debug", Job: "search", Arm: arm, Round: 1}, State: "done", OK: true, Cost: 0.25})
	}
	if got := report(l); !strings.Contains(got, "| debug | new2 | 1 of 1 |") {
		t.Fatalf("no row of its own:\n%s", got)
	}
}

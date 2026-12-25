package factory

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// workerCopies counts the Worker's copies and those of them at work.
func workerCopies(f *Factory) (running, busy int) {
	for _, r := range f.Scale().Roles {
		if r.Name == "worker" {
			running = len(r.Copies)
		}
	}
	for name, task := range f.BusyWith() {
		if strings.HasPrefix(name, "worker-") && task != "" {
			busy++
		}
	}
	return
}

// A team from the template "Lead and workers": one Worker before any task,
// up to two when tasks wait, one again when idle, and no size question.
func TestALeadAndWorkersTeam(t *testing.T) {
	dir := project(t, "")
	def := DefDir(dir)
	if err := os.RemoveAll(def); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(def, os.DirFS("../../templates/workers")); err != nil {
		t.Fatal(err)
	}
	gate := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: briefMark, Reply: "CRITERIA:\n1. The part is built.\nTITLE: Build one part of it"},
		pitest.Rule{Match: `Stage "work"`, Reply: "Done.", Until: gate.File},
	)
	f := open(t, dir)
	waitFor(t, "one Worker", func() bool { n, _ := workerCopies(f); return n == 1 })
	for _, text := range []string{"Part one", "Part two", "Part three", "Part four", "Part five", "Part six"} {
		if _, err := f.Say("lead", text, ""); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "two Workers at work", func() bool { _, busy := workerCopies(f); return busy == 2 })
	for range 20 { // four tasks still wait
		if n, _ := workerCopies(f); n > 2 {
			t.Fatalf("%d Workers", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if c := item(t, f, "T-1").Run.Criteria; len(c) != 1 {
		t.Fatalf("criteria: %+v", c)
	}
	prompts, _ := leadPrompts(t, log)
	if strings.Contains(strings.Join(prompts, "\n"), "Is this small?") {
		t.Fatal("the Lead was asked whether a task is small")
	}
	quickIdle(t, f)
	gate.Open()
	// Between two tasks no Worker is busy for a moment: wait for all six.
	waitFor(t, "every task's work", func() bool {
		for i := range 6 {
			it, ok := f.Item(fmt.Sprintf("T-%d", i+1))
			if !ok || it.Run == nil || !slices.ContainsFunc(it.Run.Log, func(s StageRun) bool { return s.Stage == "work" }) {
				return false
			}
		}
		return true
	})
	waitFor(t, "one Worker again", func() bool { n, busy := workerCopies(f); return n == 1 && busy == 0 })
	time.Sleep(500 * time.Millisecond) // five idle waits
	if n, _ := workerCopies(f); n != 1 {
		t.Fatalf("%d Workers when idle", n)
	}
}

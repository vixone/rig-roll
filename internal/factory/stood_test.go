package factory

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// A wait that runs out of time says where the run stood (waitFor), so a
// failure that comes by chance names its step the next time.

var (
	stoodMu  sync.Mutex
	stoodAll []*Factory // the factories the tests opened and have not closed
)

func init() {
	onOpen = func(f *Factory) {
		stoodMu.Lock()
		defer stoodMu.Unlock()
		stoodAll = append(slices.DeleteFunc(stoodAll, (*Factory).isClosed), f)
	}
}

// whereStood is each open factory's open tasks, open cards and Lead queue, and the
// last lines of the fake Pi's log.
func whereStood() string {
	var b strings.Builder
	stoodMu.Lock()
	defer stoodMu.Unlock()
	for _, f := range stoodAll {
		if !f.isClosed() {
			teamStood(&b, f)
		}
	}
	log, _ := os.ReadFile(os.Getenv("FAKEPI_LOG"))
	// The usage readings between turns say nothing of where the run is.
	lines := slices.DeleteFunc(strings.Split(strings.TrimSpace(string(log)), "\n"), func(l string) bool {
		return strings.Contains(l, `"get_session_stats"`)
	})
	b.WriteString("the fake Pi's log, last lines:\n")
	for _, l := range lines[max(0, len(lines)-15):] {
		fmt.Fprintf(&b, "  %s\n", ClipLine(l, 200))
	}
	return b.String()
}

func teamStood(b *strings.Builder, f *Factory) {
	fmt.Fprintf(b, "the team in %s:\n", f.Project)
	locked := f.mu.TryLock()
	for i := 0; i < 100 && !locked; i++ {
		time.Sleep(10 * time.Millisecond)
		locked = f.mu.TryLock()
	}
	if !locked {
		// Held for a second: who holds it is the answer.
		s := make([]byte, 1<<20)
		fmt.Fprintf(b, "  its lock is held; the goroutines:\n%s\n", s[:runtime.Stack(s, true)])
		return
	}
	defer f.mu.Unlock()
	var items []*Item
	for _, it := range f.items {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool { return idNum(items[i].ID) < idNum(items[j].ID) })
	for _, it := range items {
		if isTask(it) && it.State != "done" {
			fmt.Fprintf(b, "  task %s lane=%s step=%s stage=%s state=%s: %s\n", it.ID, it.Lane, it.Run.Step, it.Run.Stage, it.State, it.Summary)
		}
		for _, d := range it.Decisions {
			if d.Answer == "" && !d.Withdrawn {
				fmt.Fprintf(b, "  open card %s %s on %s to=%q: %s\n", d.ID, d.Kind, it.ID, d.To, d.Question)
			}
		}
	}
	for _, t := range f.st.LeadQueue {
		fmt.Fprintf(b, "  Lead queue %s %s task=%s running=%t\n", t.ID, t.Kind, t.Task, t.Running)
	}
	leadStood(b, f)
	fmt.Fprintf(b, "  driven now %v, copies busy %v\n", f.active, f.busy)
}

func TestATimedOutWaitShowsWhereTheRunStood(t *testing.T) {
	dir := project(t, loop, "analyst:spec")
	gate := pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: "Choose where the run goes next", Reply: "Again.\nNEXT: revise"},
		pitest.Rule{Match: "Hold here", Until: gate.File},
	)
	f := open(t, dir)
	f.Say("lead", "Polish it", "")
	waitFor(t, "limit card", func() bool {
		d := pending(item(t, f, "T-1"))
		return d != nil && d.Kind == "limit"
	})
	// A run that stands on a card, and one that stands in a Lead's turn.
	f.Say("lead", "Hold here", "")
	waitFor(t, "the held turn", gate.Reached)
	got := whereStood()
	for _, want := range []string{
		"task T-1 lane=owner step=work stage=revise",
		"open card D-", " limit on T-1",
		"Lead queue L-", "running=true",
		"the fake Pi's log, last lines:", "Hold here",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in:\n%s", want, got)
		}
	}
}

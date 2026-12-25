package main

// The splitting trial (T-280): the same requests to a Lead with the old and
// the new instructions, its first turn only, so no member is paid for. It
// counts the tasks filed and what each needs.
//
//	go run ./scripts/prompttest -split -base <commit> -rounds 2
//
// The arm "old" is the base commit's rig-roll and templates, "new" this
// tree's, and "kept" this tree's rig-roll with the base's templates: a team
// made before the change. A wording changed after a trial runs under a name
// of its own (-arms old,new2,kept2).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	splitLimit = 10.0 // dollars at list prices, for the whole splitting trial
	turnTime   = 8 * time.Minute
)

var splitJobs = []job{
	{Name: "independent", Ask: "Add three things to the shop, each in new files of its own and none using another. A stock book (stock.go): add stock, take the stock an order needs and refuse to go below zero, list the items that run low, save to and load from CSV. Discount codes (discount.go): percent and fixed-amount codes with an expiry date, apply a code to a total, refuse unknown and expired codes, list the codes still valid. A customer address book (customer.go): add and change customers, find them by email or name, refuse a second customer with the same email, save to and load from JSON. All with tests."},
	{Name: "groundwork", Ask: "The shop will sell in more than euros. Add a currency type (EUR, USD, GBP, CHF) with exchange rates that can be loaded from a JSON file, and give every order its currency. With that: the invoice shows prices in the order's currency with its sign and adds the total in euros; the sales report totals all orders converted to euros, with a subtotal for each currency; and the CSV export and import keep each order's currency, and files written before still load."},
	{Name: "single", Ask: "Please add the order date to the CSV export."},
}

// splitCells are one round's runs: the two templates whose Lead filed work
// before, on all three requests, and one run each of the Leads that split in
// their own way. Only "Lead and workers" is tried as a team kept from before.
func splitCells(round int, arms []string) (cells []cell) {
	for _, j := range splitJobs {
		for _, arm := range arms {
			cells = append(cells, cell{"workers", j.Name, arm, round})
			if !strings.HasPrefix(arm, "kept") {
				cells = append(cells, cell{"starter", j.Name, arm, round})
			}
		}
	}
	if i := slices.IndexFunc(arms, func(a string) bool { return strings.HasPrefix(a, "new") }); i >= 0 && round == 1 {
		cells = append(cells, cell{"swarm", "independent", arms[i], 1}, cell{"debug", "two-faults", arms[i], 1})
	}
	return cells
}

var faults = job{Name: "two-faults", Ask: "Two things are wrong. The sales report is off: an order with a pen at 0.29 and a notebook at 0.57 shows a total of 0.84, and it must show 0.86. And an order takes an item with a price below zero, which should be an error."}

func (t *trial) splits(ctx context.Context, tmp string, rounds, parallel int, only string) error {
	// The old rig-roll, built from the base commit's whole tree.
	src, old := filepath.Join(tmp, "src"), filepath.Join(tmp, "rig-roll-old")
	tar := filepath.Join(tmp, "src.tar")
	if err := os.MkdirAll(src, 0o700); err != nil {
		return err
	}
	build := exec.CommandContext(ctx, "go", "build", "-o", old, ".")
	build.Dir = src
	for _, c := range []*exec.Cmd{
		exec.CommandContext(ctx, "git", "archive", "-o", tar, t.base),
		exec.CommandContext(ctx, "tar", "-xf", tar, "-C", src),
		build,
	} {
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %v: %s", c, err, out)
		}
	}
	ended := make(chan *entry)
	running := 0
	wait := func() {
		e := <-ended
		running--
		fmt.Printf("  %s %s %s round %d: %s $%.2f (spent $%.2f) %s\n", e.Team, e.Job, e.Arm, e.Round, e.State, e.Cost, t.ledger.spent(), e.Why)
	}
	defer func() {
		for running > 0 {
			wait()
		}
	}()
	for round := 1; round <= rounds; round++ {
		for _, c := range splitCells(round, t.arms) {
			if t.ledger.done(c) || only != "" && !slices.Contains(strings.Split(only, ","), c.Job) {
				continue
			}
			var e *entry
			for {
				for running >= parallel {
					wait()
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if e = t.ledger.reserve(c); e != nil {
					break
				}
				if running == 0 {
					fmt.Printf("Stopped at the limit: $%.2f of $%.2f spent.\n", t.ledger.spent(), t.ledger.cap)
					return nil
				}
				wait()
			}
			running++
			go func() {
				got := t.leadOnly(ctx, c, old)
				if err := t.ledger.finish(e, got); err != nil {
					fmt.Println("ledger:", err)
				}
				ended <- e
			}()
		}
	}
	return nil
}

// leadOnly gives a team the job, waits until the Lead's first turn on it has
// ended and stops everything. Why holds what was filed.
func (t *trial) leadOnly(ctx context.Context, c cell, old string) (got entry) {
	start := time.Now()
	got = entry{State: "infra", Base: t.base, Head: t.head}
	defer func() { got.Secs = time.Since(start).Seconds() }()
	ctx, cancel := context.WithTimeout(ctx, turnTime)
	defer cancel()
	j := faults
	if i := slices.IndexFunc(splitJobs, func(j job) bool { return j.Name == c.Job }); i >= 0 {
		j = splitJobs[i]
	}
	dir, err := os.MkdirTemp("", "splittest-run-")
	if err != nil {
		got.Why = err.Error()
		return got
	}
	defer os.RemoveAll(dir)
	project := filepath.Join(dir, "project")
	s := &server{dir: dir, ended: make(chan struct{})}
	rigroll, specs := t.rigroll, t.newDir
	if c.Arm == "old" {
		rigroll = old
	}
	if !strings.HasPrefix(c.Arm, "new") {
		specs = t.oldDir
	}
	asked := false
	err = func() error {
		// Route choice stays as a new team has it: the size turn is the turn
		// a task is split in.
		lead, err := t.begin(ctx, s, project, rigroll, filepath.Join(specs, c.Team),
			map[string]any{"auto": true, "check": "go test ./...", "spendLimit": perRun})
		if err != nil {
			return err
		}
		if err := s.call(ctx, "POST", "/api/f/"+s.id+"/say", map[string]any{"member": lead, "text": j.Ask, "new": true}, nil); err != nil {
			return err
		}
		asked = true
		quiet := 0
		for {
			select {
			case <-ctx.Done():
				return fmt.Errorf("the Lead's turn did not end in %s", turnTime)
			case <-time.After(time.Second):
			}
			var v view
			if err := s.call(ctx, "GET", "/api/f/"+s.id, nil, &v); err != nil {
				return err
			}
			var cost float64
			working, others := false, false
			for _, m := range v.Members {
				cost += m.Cost
				if m.Lead {
					working = m.Status == "working"
					if x := m.Name + " " + m.Model + " " + m.Thinking; m.Cost > 0 && !slices.Contains(got.Models, x) {
						got.Models = append(got.Models, x)
					}
				} else {
					others = others || m.Status == "working"
				}
			}
			got.Cost = max(got.Cost, v.Spend, cost)
			var first filed
			b, _ := os.ReadFile(filepath.Join(project, ".rig-roll", "items", "T-1.json"))
			json.Unmarshal(b, &first)
			moved := first.Run != nil && !slices.Contains([]string{"", "start", "restart", "size"}, first.Run.Step)
			card := slices.ContainsFunc(v.Waiting, func(w struct{ Item, Decision, Kind string }) bool { return w.Item == "T-1" })
			if working || len(v.LeadQueue) > 0 {
				quiet = 0
			} else {
				quiet++
			}
			if moved || others || card || quiet >= 10 && got.Cost > 0 {
				return nil
			}
		}
	}()
	// What was filed, read before the server stops.
	got.Why = tasksIn(project)
	s.close()
	got.Cost = max(got.Cost, spentOn(project))
	if t.keep != "" {
		at := filepath.Join(t.keep, fmt.Sprintf("%s-%s-%s-%d-%d", c.Team, c.Job, c.Arm, c.Round, start.Unix()))
		os.MkdirAll(at, 0o700)
		exec.Command("cp", "-R", project, filepath.Join(dir, "server.log"), at).Run()
	}
	switch {
	case err != nil:
		got.Why = err.Error() + " " + got.Why
		if asked && got.Cost == 0 {
			got.Cost = reserve
		}
	case got.Cost == 0:
		got.Why = "no model answered"
	default:
		got.State, got.OK = "done", true
	}
	return got
}

type filed struct {
	ID, Kind, Title string
	Needs           []string
	PartOf          string
	Run             *struct{ Step string }
	Goal            *struct {
		Pieces []struct {
			Key          string
			Needs, Files []string
		}
	}
}

// tasksIn says which tasks the project has, and what each needs; a goal's
// pieces are named with theirs.
func tasksIn(project string) string {
	names, _ := filepath.Glob(filepath.Join(project, ".rig-roll", "items", "T-*.json"))
	var out []string
	for _, n := range names {
		var it filed
		b, _ := os.ReadFile(n)
		if json.Unmarshal(b, &it) != nil || it.Kind != "conversation" {
			continue
		}
		s := fmt.Sprintf("%s %q", it.ID, it.Title)
		if len(it.Needs) > 0 {
			s += " needs " + strings.Join(it.Needs, " ")
		}
		if it.Goal != nil {
			for _, p := range it.Goal.Pieces {
				s += fmt.Sprintf(" [%s needs %v]", p.Key, p.Needs)
			}
		}
		out = append(out, s)
	}
	return fmt.Sprintf("%d tasks: %s", len(out), strings.Join(out, "; "))
}

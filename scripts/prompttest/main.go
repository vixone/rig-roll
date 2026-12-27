// Command prompttest runs rig-roll and its templates with their old and their
// new prompts on the same small jobs, with a real Pi, and lets a command say
// whether each job came out right. It costs money: at most $30 at list prices
// in all, counted in ledger.json across every time it runs. git does not hold
// the ledger, so it counts the runs made in this clone only.
//
//	go run ./scripts/prompttest -base 994c41d
//
// A wording changed after a trial runs under a name of its own (-arms new2),
// so the table does not mix it with what ran before.
//
// The arm "old" is the base commit's rig-roll and templates, any other the
// tree's. -book names another ledger, for a trial with money of its own; its
// name ends in ledger.json, which git ignores.
//
// Run it from the repository's root. It signs in with a link to the owner's Pi
// login, never a copy, and removes its temporary folders; it keeps the ledger
// (splitledger.json with -split) and, with -keep, each run's project and log.
// A cell already judged is not run again. -table only prints the table.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type trial struct {
	base, head, keep string
	rigroll, data    string
	oldRigroll       string // built from the base commit
	oldDir, newDir   string // the folders that hold the two sets of templates
	owner            string // the folder of the owner's Pi login
	ledger           *ledger
	arms             []string // "old" runs the old prompts, any other name the new ones
}

func run(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("prompttest", flag.ContinueOnError)
	base := f.String("base", "", "the commit that holds the old prompts")
	teams := f.String("teams", "starter,workers,debug,solo", "templates to run")
	only := f.String("jobs", "", "jobs to run (default all four)")
	rounds := f.Int("rounds", 3, "how often each job runs, as far as the money goes")
	parallel := f.Int("parallel", 3, "runs at a time")
	cap := f.Float64("cap", limit, "dollars for the whole trial, at most 30")
	keep := f.String("keep", "", "keep each run's project and log below this folder")
	arms := f.String("arms", "old,new", "the prompts to run")
	table := f.Bool("table", false, "print the table of ledger.json and run nothing")
	split := f.Bool("split", false, "try how the Lead splits work, its first turn only (split.go)")
	bookName := f.String("book", "", "the ledger's file name, ending in ledger.json (default ledger.json, with -split splitledger.json)")
	if err := f.Parse(args); err != nil {
		return err
	}
	set := map[string]bool{}
	f.Visit(func(x *flag.Flag) { set[x.Name] = true })
	here := filepath.Join("scripts", "prompttest")
	if _, err := os.Stat(here); err != nil {
		return errors.New("run it from the repository's root: go run ./scripts/prompttest")
	}
	book := "ledger.json"
	if *split {
		// Money of its own, at most splitLimit.
		book, *cap = "splitledger.json", min(*cap, splitLimit)
		if !set["arms"] {
			*arms = "old,new,kept"
		}
	}
	if *bookName != "" {
		book = filepath.Base(*bookName)
	}
	if !strings.HasSuffix(book, "ledger.json") {
		return fmt.Errorf("-book %s: the name must end in ledger.json, so that git ignores it", book)
	}
	l, err := openLedger(filepath.Join(here, book), *cap)
	if err != nil {
		return err
	}
	if *table {
		fmt.Print(report(l))
		return nil
	}
	if *base == "" {
		return errors.New("give -base, the commit with the old prompts")
	}
	lock := filepath.Join(here, "ledger.lock")
	held, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("another trial is running; if none is, remove %s", lock)
	} else if err != nil {
		return err
	}
	held.Close()
	defer os.Remove(lock)

	tmp, err := os.MkdirTemp("", "prompttest-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	t := &trial{ledger: l, keep: *keep, arms: strings.Split(*arms, ","), rigroll: filepath.Join(tmp, "rig-roll"), oldDir: filepath.Join(tmp, "old", "templates")}
	if t.data, err = filepath.Abs(filepath.Join(here, "testdata")); err != nil {
		return err
	}
	if t.newDir, err = filepath.Abs("templates"); err != nil {
		return err
	}
	if err := t.prepare(ctx, tmp, *base); err != nil {
		return err
	}
	if *split {
		var given []string
		if set["teams"] {
			given = strings.Split(*teams, ",")
		}
		return t.splits(ctx, given, *rounds, *parallel, *only)
	}
	names := strings.Split(*teams, ",")
	todo := jobs
	if *only != "" {
		todo = slices.DeleteFunc(slices.Clone(jobs), func(j job) bool { return !slices.Contains(strings.Split(*only, ","), j.name) })
	}
	t.rounds(ctx, names, todo, *rounds, *parallel)
	fmt.Print(report(l))
	return nil
}

// prepare builds rig-roll, the old one from the base commit's tree, and finds
// the owner's Pi login.
func (t *trial) prepare(ctx context.Context, tmp, base string) error {
	out := func(name string, args ...string) (string, error) {
		b, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, b)
		}
		return strings.TrimSpace(string(b)), nil
	}
	var err error
	if t.base, err = out("git", "rev-parse", "--short", base); err != nil {
		return err
	}
	if t.head, err = out("git", "rev-parse", "--short", "HEAD"); err != nil {
		return err
	}
	src, tar := filepath.Join(tmp, "old"), filepath.Join(tmp, "old.tar")
	if err := os.MkdirAll(src, 0o700); err != nil {
		return err
	}
	if _, err := out("git", "archive", "-o", tar, t.base); err != nil {
		return err
	}
	if _, err := out("tar", "-xf", tar, "-C", src); err != nil {
		return err
	}
	t.oldRigroll = filepath.Join(tmp, "rig-roll-old")
	build := exec.CommandContext(ctx, "go", "build", "-o", t.oldRigroll, ".")
	build.Dir = src
	if b, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("building the old rig-roll: %v: %s", err, b)
	}
	if _, err := out("go", "build", "-o", t.rigroll, "."); err != nil {
		return err
	}
	t.owner = os.Getenv("PI_CODING_AGENT_DIR")
	if t.owner == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		t.owner = filepath.Join(home, ".pi", "agent")
	}
	if _, err := os.Stat(filepath.Join(t.owner, "auth.json")); err != nil {
		return fmt.Errorf("no Pi sign-in in %s: %w", t.owner, err)
	}
	return nil
}

// rounds runs every cell of a round before the next one, old and new side by
// side, so a trial cut short by the money is still even.
func (t *trial) rounds(ctx context.Context, teams []string, todo []job, rounds, parallel int) {
	ended := make(chan *entry)
	running, broken := 0, 0
	wait := func() {
		e := <-ended
		running--
		broken++
		if e.State == "done" {
			broken = 0
		}
		fmt.Printf("  %s %s %s round %d: %s right=%v $%.2f %.0fs (spent $%.2f) %s\n", e.Team, e.Job, e.Arm, e.Round, e.State, e.OK, e.Cost, e.Secs, t.ledger.spent(), e.Why)
	}
	defer func() {
		for running > 0 {
			wait()
		}
	}()
	for round := 1; round <= rounds; round++ {
		var cells []cell
		for _, j := range todo {
			for _, team := range teams {
				for _, arm := range t.arms {
					if c := (cell{team, j.name, arm, round}); !t.ledger.done(c) {
						cells = append(cells, c)
					}
				}
			}
		}
		// A later round starts only if it fits whole.
		if round > 1 && len(cells) > 0 {
			for running > 0 {
				wait()
			}
			if need := t.ledger.estimate(cells); t.ledger.spent()+need > t.ledger.cap {
				fmt.Printf("Round %d needs about $%.2f and does not fit.\n", round, need)
				return
			}
		}
		for _, c := range cells {
			var e *entry
			for {
				for running >= parallel {
					wait()
				}
				if ctx.Err() != nil || broken >= 3 {
					fmt.Println("Stopped: interrupted, or three runs in a row failed outside the team.")
					return
				}
				if e = t.ledger.reserve(c); e != nil {
					break
				}
				if running == 0 {
					fmt.Printf("Stopped at the limit: $%.2f of $%.2f spent, too little for one more run.\n", t.ledger.spent(), t.ledger.cap)
					return
				}
				wait() // a finished run gives back what it did not spend
			}
			running++
			fmt.Printf("start %s %s %s round %d\n", c.Team, c.Job, c.Arm, c.Round)
			go func() {
				got := t.one(ctx, c)
				if err := t.ledger.finish(e, got); err != nil {
					fmt.Println("ledger:", err)
				}
				ended <- e
			}()
		}
	}
}

// estimate is what cells are likely to cost, from what such runs cost so far.
func (l *ledger) estimate(cells []cell) (need float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range cells {
		var sum float64
		var n int
		for _, e := range l.Entries {
			if e.Team == c.Team && e.State == "done" {
				sum, n = sum+e.Cost, n+1
			}
		}
		if n == 0 {
			sum, n = reserve, 1
		}
		need += sum / float64(n) * 1.1
	}
	return need
}

// report is the table of the trial, old against new, per template.
func report(l *ledger) string {
	type sum struct {
		right, run       int
		cost, secs, lost float64
		jobs             map[string][2]int
	}
	sums := map[[2]string]*sum{}
	var teams, arms []string
	for _, e := range l.Entries {
		k := [2]string{e.Team, e.Arm}
		s := sums[k]
		if s == nil {
			s = &sum{jobs: map[string][2]int{}}
			sums[k] = s
		}
		if !slices.Contains(teams, e.Team) {
			teams = append(teams, e.Team)
		}
		if !slices.Contains(arms, e.Arm) {
			arms = append(arms, e.Arm)
		}
		if e.State != "done" {
			s.lost += e.Cost
			continue
		}
		j := s.jobs[e.Job]
		j[1]++
		s.run++
		if e.OK {
			j[0]++
			s.right++
		}
		s.jobs[e.Job] = j
		s.cost, s.secs = s.cost+e.Cost, s.secs+e.Secs
	}
	// A ledger holds judged jobs, the splitting trial's (split.go) or both:
	// the table has the columns of each set it holds.
	var columns []job
	for _, set := range [][]job{jobs, append(slices.Clone(splitJobs), faults)} {
		if slices.ContainsFunc(l.Entries, func(e *entry) bool {
			return slices.ContainsFunc(set, func(j job) bool { return j.name == e.Job })
		}) {
			columns = append(columns, set...)
		}
	}
	var b strings.Builder
	b.WriteString("| Template | Prompts | Jobs right | Cost | A run | Time a run |")
	for _, j := range columns {
		b.WriteString(" " + j.name + " |")
	}
	b.WriteString("\n|---|---|---|---|---|---|---|---|---|---|\n")
	for _, team := range teams {
		for _, arm := range arms {
			s := sums[[2]string{team, arm}]
			if s == nil {
				continue
			}
			n := max(s.run, 1)
			fmt.Fprintf(&b, "| %s | %s | %d of %d | $%.2f | $%.2f | %.1f min |", team, arm, s.right, s.run, s.cost, s.cost/float64(n), s.secs/float64(n)/60)
			for _, j := range columns {
				fmt.Fprintf(&b, " %d/%d |", s.jobs[j.name][0], s.jobs[j.name][1])
			}
			b.WriteString("\n")
		}
	}
	var lost float64
	for _, s := range sums {
		lost += s.lost
	}
	fmt.Fprintf(&b, "\nSpent $%.2f of the $%.2f limit, $%.2f of it on runs that were not judged.\n", l.spent(), l.cap, lost)
	return b.String()
}

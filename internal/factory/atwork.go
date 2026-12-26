package factory

import "slices"

// Who is at work on a task now (T-174), for the task's tag on the page and
// the owner's board.

// AtWork is who works on a task now: "merge" and "check" are rig-roll,
// "member" a copy on its stage, "lead" a turn of the Lead.
type AtWork struct {
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"` // the copy, or the Lead
	Stage string `json:"stage,omitempty"`
	// Since is when the check's command began; empty while the check waits
	// for the check folder.
	Since string `json:"since,omitempty"`
	// Check says, on a member, that the task's check "waits" or "runs"
	// beside its work (reviewcheck.go); Since is then the check's.
	Check string `json:"check,omitempty"`
	// Over puts this before "Waiting on you": a check run again by hand
	// while the merge card is the only open card.
	Over bool   `json:"over,omitempty"`
	role string // the member whose colour the board uses
}

// checkRun is one check under way on one task, or on several that share it.
type checkRun struct {
	since  string
	marked string         // when its wait for the check folder began
	gens   map[string]int // each task's Gen: a move since drops its mark
}

// markCheck notes that a check of these tasks is under way, from the wait
// for the check folder on. Called without f.mu.
func (f *Factory) markCheck(ids []string) *checkRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := &checkRun{marked: now(), gens: map[string]int{}}
	defer f.changed() // the team's line says it too (checknow.go)
	if f.underCheck == nil {
		f.underCheck = map[string]*checkRun{}
	}
	for _, id := range ids {
		if it := f.items[id]; it != nil {
			r.gens[id] = it.Gen
			f.underCheck[id] = r
			f.tellItem(it)
		}
	}
	return r
}

// startCheck counts the check's time from now. Called without f.mu.
func (f *Factory) startCheck(r *checkRun) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r.since = now()
	defer f.changed()
	for id := range r.gens {
		if it := f.items[id]; it != nil && f.underCheck[id] == r {
			f.tellItem(it)
		}
	}
}

// joinCheck marks the tasks of a check that were not known when it began to
// wait: pieces that came to wait meanwhile (goalbatch.go). Called without
// f.mu.
func (f *Factory) joinCheck(r *checkRun, ids []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	defer f.changed()
	for _, id := range ids {
		if _, marked := r.gens[id]; marked {
			continue
		}
		if it := f.items[id]; it != nil {
			r.gens[id] = it.Gen
			f.underCheck[id] = r
			f.tellItem(it)
		}
	}
}

// dropCheck takes the check's marks off, but for the tasks in keep. A later
// check's mark on the same task stays. Called without f.mu.
func (f *Factory) dropCheck(r *checkRun, keep []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	defer f.changed()
	for id := range r.gens {
		if f.underCheck[id] == r && !slices.Contains(keep, id) {
			delete(f.underCheck, id)
			if it := f.items[id]; it != nil {
				f.tellItem(it)
			}
		}
	}
}

// tellItem sends the page the task's line again. Call with f.mu held.
func (f *Factory) tellItem(it *Item) {
	f.log.add(Event{Kind: "item", Item: f.summaryOf(it)})
	f.tellGoal(it)
}

// atWorkOf is who works on a task now, or nil when nobody does or the task
// waits for an answer. Call with f.mu held.
func (f *Factory) atWorkOf(it *Item) *AtWork {
	if it.Kind != "conversation" || it.State == "done" || it.Lane == LaneStopped || it.Lane == LaneBacklog || it.Lane == LaneHanded {
		return nil
	}
	run := f.underCheck[it.ID]
	if run != nil && run.gens[it.ID] != it.Gen {
		run = nil
	}
	if it.State == "waiting" {
		if it.Checking && run != nil && run.since != "" && onlyMergeCard(it) {
			return &AtWork{Kind: "check", Since: run.since, Over: true}
		}
		return nil
	}
	if it.Merging {
		return &AtWork{Kind: "merge"}
	}
	if run != nil {
		a := f.memberAtWork(it)
		if a == nil {
			return &AtWork{Kind: "check", Since: run.since}
		}
		a.Check, a.Since = "runs", run.since
		if run.since == "" {
			a.Check = "waits"
		}
		return a
	}
	if it.Checking {
		return &AtWork{Kind: "check"}
	}
	if it.Run == nil {
		return nil
	}
	if a := f.memberAtWork(it); a != nil {
		return a
	}
	for _, t := range f.st.LeadQueue {
		if t.Running && t.Task == it.ID {
			if lead := f.member(f.def.Foreman); lead != nil {
				return &AtWork{Kind: "lead", Name: lead.displayName(), role: lead.Name}
			}
		}
	}
	return nil
}

// memberAtWork is the copy at work on the task's stage, or nil. Call with
// f.mu held.
func (f *Factory) memberAtWork(it *Item) *AtWork {
	if it.Run == nil {
		return nil
	}
	m := f.holder(it.ID)
	if m == nil || f.ending[m.Copy] == it.ID {
		return nil
	}
	if words, _ := askWait(it); words != "" {
		return nil
	}
	return &AtWork{Kind: "member", Name: f.workerLabel(m), Stage: it.Run.Stage, role: m.Name}
}

// onlyMergeCard says whether the task's one open card is its merge card.
func onlyMergeCard(it *Item) bool {
	open := 0
	for _, d := range it.Decisions {
		if d.Answer == "" && !d.Withdrawn {
			open++
		}
	}
	return open == 1 && it.pending().Kind == "merge"
}

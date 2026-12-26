package factory

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// The lanes' watchdog (lanes spec §4, build L3): every 30 s, and once when
// the team opens, each open task must have its lane's proof, a sign that
// whoever acts next there will. A task without it is repaired; after two
// repairs in one stay that did not help, the owner gets a card. It also
// looks the other way: a copy held for a task that is not in the copy's own
// work lane is let go. A task in Merging that the engine can reach but that
// stands still is mergewatch.go's.

// proofOf says whether a task has its lane's proof, and what is missing
// when not. Call with f.mu held.
func (f *Factory) proofOf(it *Item) (bool, string) {
	c := runCard(it)
	switch it.Lane {
	case LaneBacklog, LaneHanded, LaneStopped, LaneDone:
		return true, ""
	case LaneBlocked:
		if f.needsMet(it) {
			return false, "nothing it needs is still open"
		}
		gone := f.needsGone(it)
		return gone == "", "it needs " + gone + ", which is gone"
	case LaneOwner:
		return c != nil && c.To != "lead", "nothing was asked of you"
	}
	if c != nil {
		return f.cardLane(c) == it.Lane, "its card " + c.ID + " belongs in another lane"
	}
	if it.Lane == LaneLead {
		if k := f.leadStale(it.ID); k != "" {
			return false, f.named("the Lead did not answer the ") + turnWords(k)
		}
	}
	if f.isActive(it.ID) {
		return f.workedOn(it), "its run goes on, but nobody works on it"
	}
	return f.inLine(it), "it is out of line and nothing works on it"
}

// needsGone is the first task a task needs that no longer exists, or "".
// Call with f.mu held.
func (f *Factory) needsGone(it *Item) string {
	for _, n := range it.Needs {
		if f.find(n) == nil {
			return n
		}
	}
	return ""
}

// workedOn says whether something is under way for a task that is driven
// now: a copy has it or is still stopping, it waits for a copy or for an
// answer, a check or its merge runs, or the Lead has a turn of its run. The
// moments between two of these are why one miss does not count (watchOnce).
// Call with f.mu held.
func (f *Factory) workedOn(it *Item) bool {
	if f.holder(it.ID) != nil || f.stopping(it.ID) || it.Merging || it.Checking || f.checkJobs.Load() > 0 {
		return true
	}
	if s, _ := askWait(it); s != "" {
		return true
	}
	if f.atLimit(it) {
		return true // goallimits.go
	}
	for _, r := range f.roles {
		if f.waitsForRole(r.Name, it.ID) {
			return true
		}
	}
	for _, t := range f.st.LeadQueue {
		if t.Task == it.ID && driven(t.Kind) && (t.Running || f.leadWait[t.ID] != nil) {
			return true
		}
	}
	return false
}

// leadStale is the kind of a task's run turn the Lead has been on longer
// than leadPatience, or "". Call with f.mu held.
func (f *Factory) leadStale(task string) string {
	for _, t := range f.st.LeadQueue {
		if t.Task != task || !t.Running || !driven(t.Kind) || t.Kind == "stage" || t.Began == "" {
			continue
		}
		if at, err := time.Parse(time.RFC3339Nano, t.Began); err == nil && time.Since(at) > leadPatience {
			return t.Kind
		}
	}
	return ""
}

// watchOnce is one pass of the watchdog. Call with f.mu held.
func (f *Factory) watchOnce() {
	if f.st.Pause != nil {
		return // nothing is repaired or started until Resume
	}
	f.freeStale()
	var ids []string
	for id, it := range f.items {
		if isTask(it) && it.Lane != "" && it.Lane != LaneDone && it.Lane != LaneStopped && it.Lane != LaneBacklog {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return idNum(ids[i]) < idNum(ids[j]) })
	woke := false
	for _, id := range ids {
		it := f.items[id]
		f.tend(it) // a goal's trouble never stands still (trouble.go)
		if it.Lane == LaneBlocked && f.lookAtNeeds(it) {
			// rig-roll's own rule, run now (needs.go).
			woke = true
			continue
		}
		ok, what := f.proofOf(it)
		if ok {
			it.missed = 0
			continue
		}
		if it.Lane == LaneOwner {
			q := "Nothing was asked about " + id + "; what next?"
			if it.LaneWhy == stageGone {
				q = id + ": " + stageGone + " What next?" // laneupgrade.go
			}
			if f.fixStep(it) {
				f.saveItem(it)
				continue
			}
			f.toOwner(it, fmt.Sprintf("%s Yes goes on at %s.", q, where(it.Run)),
				[]string{"Yes goes on at " + where(it.Run) + ".", "No stops it; its branch is kept.", "Or move it by hand."}, "", "Nothing was asked of you.")
			f.logMove(MoveLine{Task: id, From: it.Lane, To: it.Lane, Who: "rig-roll", Why: "Repair: " + what + "; asked you on a card.", Gen: it.Gen})
			continue
		}
		late := it.Lane == LaneLead && f.leadStale(id) != ""
		if f.isActive(id) && !late {
			// Its run may be between two steps: only a second miss in a
			// row counts, and none while a rebuild drains the team.
			if f.noStarts() {
				continue
			}
			if it.missed++; it.missed < 2 {
				continue
			}
		}
		it.missed = 0
		it.Repairs++
		if it.Repairs > 2 {
			f.askOwnerOn(it, what, late)
			continue
		}
		n, from := it.Repairs, it.Lane
		if from != LaneBlocked && !late {
			f.mend(it)
			woke = true
		}
		f.logMove(MoveLine{Task: id, From: from, To: from, Who: "rig-roll", Why: fmt.Sprintf("Repair %d of 2: %s.", n, what), Gen: it.Gen})
		f.saveItem(it)
	}
	if woke {
		f.saveState()
		f.wakeEngine()
	}
}

// mend puts a task that nothing can reach back in the engine's: its place is
// worked out from its lane again, and an open card takes the task to the card's lane. A run that
// waits for nothing is let go: its count goes up, so what it still brings is
// dropped. Call with f.mu held; the caller saves.
func (f *Factory) mend(it *Item) {
	if f.isActive(it.ID) {
		it.Gen++
		f.letGo(it)
	}
	if f.fixStep(it) {
		return
	}
	if c := runCard(it); c != nil {
		c.Gen = 0 // it holds in the lane it goes to
		f.seatCard(it)
	}
	f.derive(it)
	if it.Lane == LaneMerging {
		// Its one repair of this stay: mergewatch.go makes no second one.
		at := mergeNow().UTC().Format(time.RFC3339)
		it.MergeRepaired, it.MergeTried = at, "rig-roll put it back in line at "+at+"."
	}
}

// fixStep gives an open task whose run is marked as ended the first step of
// its lane, so that it goes on there and is not taken for done. One that
// says how it ended (a merge, the owner's No) is not run again: it goes to
// Done, and fixStep says so. Call with f.mu held; the caller saves.
func (f *Factory) fixStep(it *Item) (over bool) {
	r := it.Run
	if r.Step != "done" {
		return false
	}
	if it.Ended != "" {
		f.park(it, LaneDone, it.Ended)
		return true
	}
	stage := ""
	for _, l := range f.lanes() {
		if l.ID == it.Lane {
			stage = l.Stage
		}
	}
	switch {
	case it.Lane == LaneMerging:
		if r.Step != "goalsync" {
			f.advance(it, "merge", r.Stage)
		}
	case it.Lane == LaneLead && (r.Stage == "" || f.stageOf(r.Stage) != nil):
		f.advance(it, "route", r.Stage)
	case it.Lane == LaneLead:
		f.advance(it, "route", "")
	case stage != "":
		f.advance(it, "work", stage)
	case started(it):
		f.advance(it, "restart", "")
	default:
		f.advance(it, "start", "")
	}
	return false
}

// letGo frees all a task's run holds: its copy, its place in a role's line
// and its turns of the Lead. Call with f.mu held.
func (f *Factory) letGo(it *Item) {
	f.releaseTask(it.ID)
	f.dropDrivenTurns(it.ID)
}

// askOwnerOn gives the owner the card for a task two repairs did not help.
// Call with f.mu held.
func (f *Factory) askOwnerOn(it *Item, what string, late bool) {
	if f.fixStep(it) {
		f.saveItem(it)
		return
	}
	id, at := it.ID, where(it.Run)
	q := fmt.Sprintf("%s stands still in %s, and two repairs did not help. Go on (try again)?", id, f.laneName(it.Lane))
	yes := "Yes tries again at " + at + "."
	switch it.Lane { // the run's stage is the last one worked, not what comes next
	case LaneWaiting:
		yes = "Yes puts it back in line to start."
	case LaneLead:
		yes = f.named("Yes hands it to the Lead again.")
	case LaneMerging:
		yes = "Yes tries the merge again."
	}
	why := capital(what) + ". Two repairs did not help."
	switch {
	case it.Lane == LaneBlocked:
		gone := f.needsGone(it)
		q = fmt.Sprintf("%s waits for %s, which is gone. Start it anyway?", id, gone)
		yes = "Yes starts it without waiting for " + strings.Join(it.Needs, ", ") + "."
		why = capital(what) + "."
	case late:
		q = fmt.Sprintf("%s did not answer %s's %s twice. Go on (ask again)?", f.named("The Lead"), id, strings.TrimPrefix(what, f.named("the Lead did not answer the ")))
		yes = "Yes asks again at " + at + "."
		why = capital(what) + " twice. Continue, or move it by hand."
	case f.isActive(id):
		f.letGo(it)
	}
	f.toOwner(it, q, []string{yes, "No stops it; its branch is kept.", "Or move it by hand."}, "", why)
	f.free.Broadcast()
}

// freeStale lets go of the copies held for a task that is not in their own
// work lane: it moved on, ended, was stopped or is gone. A lane whose stage
// has left the blueprint has no worker to compare with, so its copy is left
// alone. Call with f.mu held.
func (f *Factory) freeStale() {
	lanes := teamLanes(f.def, f.git)
	for name, id := range f.busy {
		it, m := f.items[id], f.copyNamed(name)
		at, gen, now := "", 0, "is gone"
		if it != nil {
			at, gen = it.Lane, it.Gen
			now = "is in " + f.laneName(at)
			if workLane(at) && m != nil {
				worker := m.Name
				for _, l := range lanes {
					if l.ID == at {
						worker = l.Worker
					}
				}
				if worker == m.Name {
					continue
				}
			}
		}
		f.releaseMember(name, id)
		if m != nil {
			m.mu.Lock()
			turn := (m.busy || m.opening > 0) && m.current == id
			m.mu.Unlock()
			if turn && f.isActive(id) {
				// Its turn on the task still runs: it is given out again
				// once that has ended, as after a stop (stop.go).
				f.ending[name] = id
				go m.stop()
			}
		}
		f.logMove(MoveLine{Task: id, From: at, To: at, Who: "rig-roll", Why: fmt.Sprintf("Repair: %s was held for %s, which %s; it is free again.", name, id, now), Gen: gen})
		if it != nil {
			f.saveItem(it)
		}
	}
}

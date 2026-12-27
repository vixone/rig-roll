package factory

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// The Merging lane's watchdog (T-127). On the watchdog's 30-second pass,
// each task in Merging is moving when a check runs for it or for a task
// ahead of it in the merge line, or its merge is under way. One that is
// not moving is repaired once (its check runs again, through recheck),
// and reported to the Lead in auto mode once per stay in the lane, as a
// turn of kind stuck. The limits are mergeLimits (lanes.go). It asks the
// merge code two things only: mergeMoving and openMergeCard.

// mergeRepair runs a task's check again; a seam for the tests.
var mergeRepair = func(f *Factory, id string) (back bool, err error) { return f.recheck(id, "recheck") }

// mergeMoving says whether a check runs for the task or for a task ahead
// of it, or its merge runs. Call with f.mu held.
func (f *Factory) mergeMoving(it *Item) bool {
	seen := map[string]bool{}
	for x := it; x != nil && !seen[x.ID] && len(seen) < 50; {
		seen[x.ID] = true
		if x.Merging || x.Checking || f.checkStop[x.ID] != nil {
			return true
		}
		// Its step runs and waits for the check worktree another check holds.
		if f.isActive(x.ID) && f.checks.Load() > 0 {
			return true
		}
		ahead := f.mergeAhead(x)
		if ahead == "" {
			return false
		}
		x = f.items[ahead]
	}
	return false
}

// openMergeCard is the task's open merge card, or nil. Call with f.mu held.
func openMergeCard(it *Item) *Decision {
	if c := runCard(it); c != nil && c.Kind == "merge" {
		return c
	}
	return nil
}

// parseAt reads a saved time; ok is false for none.
func parseAt(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}

// atTime is a saved time, or zero.
func atTime(s string) time.Time {
	t, _ := parseAt(s)
	return t
}

// stoodFor is how long since a saved time, at the watchdog's clock.
func stoodFor(at string, t time.Time) time.Duration {
	if a, ok := parseAt(at); ok {
		return t.Sub(a)
	}
	return 0
}

func minutes(d time.Duration) string {
	n := int(d / time.Minute)
	if n == 1 {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", n)
}

// mergeTurn is one stuck turn to send once f.mu is let go.
type mergeTurn struct{ task, text string }

// watchMerging is the Merging lane's pass. It takes f.mu itself: a repair
// and a Lead turn take it again, so they run after it is let go.
func (f *Factory) watchMerging() {
	t := mergeNow().UTC()
	stamp := t.Format(time.RFC3339)
	var repairs []string
	var turns []mergeTurn
	f.mu.Lock()
	if f.shut || f.isClosed() || f.st.Pause != nil {
		f.mu.Unlock()
		return
	}
	var ids []string
	for id, it := range f.items {
		if it.Kind == "conversation" && it.Run != nil && it.Lane == LaneMerging && it.State != "done" && f.goalOf(it) == nil {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return idNum(ids[i]) < idNum(ids[j]) })
	auto := f.st.Config.Auto
	for _, id := range ids {
		it := f.items[id]
		if ok, _ := f.proofOf(it); !ok {
			continue // the lanes' watchdog repairs it (watch.go)
		}
		if f.mergeMoving(it) {
			if it.MergeIdle != "" {
				it.MergeIdle = ""
				f.saveItem(it)
			}
			continue
		}
		if openMergeCard(it) == nil && f.clashAhead(it) != "" {
			// It waits for a clashed task, which has its own time limit.
			it.Run.HeldAt, it.MergeIdle = stamp, ""
			f.saveItem(it)
			continue
		}
		changed := false
		if it.MergeIdle == "" {
			it.MergeIdle, changed = stamp, true
		}
		why := ""
		card := openMergeCard(it)
		switch {
		case card != nil:
			asked := card.Asked
			if asked == "" {
				asked = it.LaneAt
			}
			asked = max(asked, it.Run.HeldAt) // a pause ended since (pause.go)
			if d := stoodFor(asked, t); auto && d >= mergeLimits.Tell {
				why = fmt.Sprintf("Its merge card %s has waited %s unanswered.", card.ID, minutes(d))
			}
		case f.mergeAhead(it) != "":
			// Behind a task that does not move: that one is repaired; this
			// one is told only at the lane's limit, below.
		case it.MergeRepaired == "":
			if stoodFor(it.MergeIdle, t) >= mergeLimits.Repair {
				it.MergeRepaired, changed = stamp, true
				repairs = append(repairs, id)
			}
		default:
			if d := stoodFor(it.MergeRepaired, t); d >= mergeLimits.Tell {
				did := "ran its check again"
				if it.Repairs > 0 {
					did = "put it back in line" // watch.go
				}
				why = fmt.Sprintf("It is still not moving %s after rig-roll %s.", minutes(d), did)
			} else if !it.Checking && it.Check != nil && it.Check.At >= it.MergeRepaired && f.inLine(it) {
				// The repair's check ended: the merge step raises the card.
				f.wakeEngine()
			}
		}
		if why == "" && stoodFor(max(it.LaneAt, it.Run.HeldAt), t) >= mergeLimits.InLane {
			why = fmt.Sprintf("It has been in Merging for %s.", minutes(stoodFor(it.LaneAt, t)))
		}
		if why != "" && auto && it.AgeTold != it.LaneAt {
			it.AgeTold, changed = it.LaneAt, true
			turns = append(turns, mergeTurn{id, f.stuckText(it, card, why, t)})
		}
		if changed {
			f.saveItem(it)
		}
	}
	f.mu.Unlock()
	for _, id := range repairs {
		back, err := mergeRepair(f, id)
		f.mu.Lock()
		if it := f.items[id]; it != nil {
			line := id + " stood in Merging; check started again."
			tried := "rig-roll ran its check again at " + stamp + "."
			if back {
				// It left Merging: nothing was tried on its next stay there.
				line = id + " stood in Merging; its base moved on and clashes with it, so it went back to its Builder and no check ran."
				tried = ""
			}
			if err != nil {
				line = id + " stood in Merging; its check could not start again: " + err.Error()
				tried = "rig-roll tried to run its check again at " + stamp + ": " + err.Error()
			}
			it.MergeTried = tried
			f.logMove(MoveLine{Task: id, From: it.Lane, To: it.Lane, Who: "rig-roll", Why: line, Gen: it.Gen})
			f.saveItem(it)
		}
		f.mu.Unlock()
		f.changed()
	}
	for _, x := range turns {
		f.queueLeadNote(x.task, "stuck", x.text, "", false, nil)
	}
}

// stuckText is the Lead's stuck turn: the task, how long it stood, its last
// check and what rig-roll tried. Call with f.mu held.
func (f *Factory) stuckText(it *Item, card *Decision, why string, t time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[%s] %s has stood in Merging for %s and is not moving. %s\n", it.ID, it.ID, minutes(stoodFor(it.LaneAt, t)), why)
	check := it.Check
	if card != nil && card.Check != nil {
		check = card.Check
	}
	switch {
	case it.CheckStopped:
		b.WriteString("Last check: none; a restart cut it short.\n")
	case check == nil:
		b.WriteString("Last check: none.\n")
	case check.OK:
		fmt.Fprintf(&b, "Last check: passed (%s, %.0f s).\n", check.At, check.Seconds)
	default:
		fmt.Fprintf(&b, "Last check: FAILED, exit %d (%s). %s\n", check.Code, check.At, check.Error)
	}
	switch {
	case card != nil:
		fmt.Fprintf(&b, "Its merge card %s is open: %s\n", card.ID, card.Question)
	case it.MergeTried != "":
		b.WriteString("rig-roll tried: " + it.MergeTried + "\n")
	default:
		if a := f.mergeAhead(it); a != "" {
			fmt.Fprintf(&b, "It waits for the merge of %s first, which is not moving either.\n", a)
		} else {
			b.WriteString("rig-roll has not tried anything yet.\n")
		}
	}
	b.WriteString("Look at the check result and the card, then run the check again (team_task recheck), answer the card (" + f.cardTool() + ") or send the task back, and tell the owner in one line.")
	return b.String()
}

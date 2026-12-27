package factory

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Needs (lanes spec §5, build L4): the tasks a task waits for. While one of
// them is not merged the task sits in Blocked; then rig-roll puts it at the
// end of the line. needsMoved looks right after a needed task moved, the
// watchdog again every 30 s, so nothing is missed over a restart. A task
// goes into Blocked for its needs only when it is made, when its needs are
// changed and when it leaves the Backlog: one started anyway by hand is not
// taken back.

// Need is one task that another one needs, and where it is now.
type Need struct {
	ID    string `json:"id"`
	Place string `json:"place"` // the lane in the board's words, for the page
	// Met: it is merged, so nothing waits for it. Lost: it was stopped or
	// ended without a merge, so the waiting stops only by a change.
	Met  bool `json:"met,omitempty"`
	Lost bool `json:"lost,omitempty"`
	// OnGoal says it is a piece whose goal is not merged yet.
	OnGoal bool `json:"onGoal,omitempty"`
	// Listed says it ended with a list and nothing to merge.
	Listed bool `json:"listed,omitempty"`
	// Kept says it was not for merging: its work is on its branch only.
	Kept bool `json:"kept,omitempty"`
}

// needMet says whether a needed task is done with its work in the owner's
// branch. Without git nothing is merged: there it is enough that its run
// ended by itself. Call with f.mu held.
func (f *Factory) needMet(x *Item) bool {
	if x != nil && x.Ended == endOnGoal {
		return f.needMet(f.find(x.PartOf))
	}
	return x != nil && (x.Ended == EndMerged || x.Ended == EndListed || x.Ended == EndKept || !f.git && x.Lane == LaneDone && x.Ended == "")
}

// needMetBy is needMet as task by sees it: a piece on its goal's branch
// meets the needs of that goal and its other pieces.
func (f *Factory) needMetBy(by, x *Item) bool {
	return x != nil && x.Ended == endOnGoal && (by.ID == x.PartOf || by.PartOf == x.PartOf) || f.needMet(x)
}

// waitsOn says whether a task needs id, or a piece that is on the branch of
// the goal id. Call with f.mu held.
func (f *Factory) waitsOn(it *Item, id string) bool {
	return slices.ContainsFunc(it.Needs, func(n string) bool {
		x := f.items[n]
		return n == id || x != nil && x.Ended == endOnGoal && x.PartOf == id
	})
}

// needsMet says whether every task a task needs is merged. Call with f.mu
// held.
func (f *Factory) needsMet(it *Item) bool {
	for _, n := range it.Needs {
		if !f.needMetBy(it, f.find(n)) {
			return false
		}
	}
	return true
}

// needLost says in words how a needed task ended without a merge ("was
// stopped"), or "" while it may still be merged. Call with f.mu held.
func (f *Factory) needLost(id string) string {
	x := f.find(id)
	switch {
	case x == nil:
		return "is gone"
	case x.Ended == endOnGoal:
		return f.needLost(x.PartOf)
	case f.needMet(x) || x.Lane != LaneStopped && x.Lane != LaneDone:
		return ""
	}
	switch x.Ended {
	case EndClosed:
		return "was closed"
	case EndNothingBuilt:
		return "ended with nothing built"
	case EndNotMerged:
		return "ended without a merge"
	case EndHandedBack:
		return "was handed to another team"
	}
	return "was stopped"
}

// needsOf is what a task needs and where each of those is now. Call with
// f.mu held.
func (f *Factory) needsOf(it *Item) []Need {
	var out []Need
	stoppedGoal := released(it) && it.Lane == LaneStopped // Reopen goes on with its pieces
	for _, id := range it.Needs {
		x := f.find(id)
		of := x // a piece on its goal's branch ends as its goal does
		if x != nil && x.Ended == endOnGoal {
			of = f.find(x.PartOf)
		}
		out = append(out, Need{Kept: of != nil && of.Ended == EndKept,
			ID: id, Place: f.needPlace(id, f.boardName), Met: f.needMetBy(it, x), Lost: !stoppedGoal && f.needLost(id) != "",
			OnGoal: x != nil && x.Ended == endOnGoal && !f.needMet(x), Listed: x != nil && x.Ended == EndListed})
	}
	return out
}

// Held is the task whose merge a task waits for, for the page: it reads no
// id out of the task's words.
type Held struct {
	ID    string `json:"id"`
	Place string `json:"place"`           // as in Need
	Clash bool   `json:"clash,omitempty"` // the two would clash (clashhold.go)
	// Files are the files of that clash, as fileList names them; Shared says
	// no trial merge could be made and they are those both change.
	Files  string `json:"files,omitempty"`
	Shared bool   `json:"shared,omitempty"`
}

// heldOf is the task a task waits for at its merge, or nil: only while its
// line says so (not while it is in a shared check). Call with f.mu held.
func (f *Factory) heldOf(it *Item) *Held {
	if it.Lane != LaneMerging || !waitsForMerge(it.Summary) {
		return nil
	}
	ahead := f.mergeAhead(it)
	if ahead == "" {
		return nil
	}
	words := f.mergeWaitWords(it, ahead)
	if !waitsForMerge(words) {
		return nil
	}
	held := &Held{ID: ahead, Place: f.needPlace(ahead, f.boardName)}
	if id, files, trial := f.clashOf(it); id == ahead {
		held.Clash, held.Files, held.Shared = true, fileList(files), !trial
	}
	return held
}

// needPlace is where a needed task is, with lane names as name gives them.
// Call with f.mu held.
func (f *Factory) needPlace(id string, name func(string) string) string {
	x := f.find(id)
	switch {
	case x == nil:
		return "gone"
	case x.Lane == LaneDone && !f.needMet(x):
		if f.git {
			return name(LaneDone) + ", not merged"
		}
		return name(LaneDone) + ", closed"
	}
	return name(x.Lane)
}

// needsWords is what a task needs in the Lead's words: "needs T-1
// (Building), T-2 (Stopped)", or "" for nothing. Call with f.mu held.
func (f *Factory) needsWords(it *Item) string {
	if len(it.Needs) == 0 {
		return ""
	}
	var out []string
	for _, id := range it.Needs {
		out = append(out, id+" ("+f.needPlace(id, f.laneName)+")")
	}
	return "needs " + strings.Join(out, ", ")
}

// blockedText is the summary of a task that waits for others: first those
// that ended without a merge, then the ones still to come. Call with f.mu
// held.
func (f *Factory) blockedText(it *Item) string {
	lost, open := "", []string{}
	for _, id := range it.Needs {
		if f.needMet(f.find(id)) {
			continue
		}
		open = append(open, id)
		if w := f.needLost(id); w != "" {
			lost += id + " " + w + ". "
		}
	}
	if len(open) == 0 {
		open = it.Needs
	}
	end := " merged first."
	if !f.git || slices.ContainsFunc(open, func(id string) bool { x := f.find(id); return x != nil && x.NoMerge }) {
		end = " done first."
	}
	return lost + "Blocked: it needs " + strings.Join(open, ", ") + end
}

// checkNeeds reads the needs asked for a task (id is "" for one not made
// yet): each a known task, named once, and none that waits for this one.
// Call with f.mu held.
func (f *Factory) checkNeeds(id string, needs []string) ([]string, error) {
	var out []string
	for _, n := range needs {
		if n = taskID(n); n == "" || slices.Contains(out, n) {
			continue
		}
		if n == id {
			return nil, fmt.Errorf("%s cannot wait for itself.", id)
		}
		if !isTask(f.find(n)) {
			return nil, fmt.Errorf("There is no task %s to wait for.", n)
		}
		if err := f.needCircle(id, n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return f.withParts(id, out) // parts.go
}

// needCircle refuses a need whose task already waits for this one, itself
// or through others. Tasks that ended wait for nothing. Call with f.mu
// held.
func (f *Factory) needCircle(id, need string) error {
	from := map[string]string{need: ""}
	for queue := []string{need}; len(queue) > 0; queue = queue[1:] {
		x := f.find(queue[0])
		if x == nil || x.Lane == LaneDone {
			continue
		}
		for _, n := range x.Needs {
			if n == id {
				var through []string
				for at := x.ID; at != need; at = from[at] {
					through = append([]string{at}, through...)
				}
				by := ""
				if len(through) > 0 {
					by = " (through " + strings.Join(through, ", ") + ")"
				}
				return fmt.Errorf("%s already needs %s%s, so %s cannot wait for it.", need, id, by, id)
			}
			if _, seen := from[n]; !seen {
				from[n] = x.ID
				queue = append(queue, n)
			}
		}
	}
	return nil
}

// setNeeds gives a task new needs and puts it where they mean: from the
// line into Blocked, or back once nothing is left to wait for. One in the
// Backlog stays there. who is "lead" or "owner". Call with f.mu held; the
// caller has checked the needs and saves.
func (f *Factory) setNeeds(it *Item, needs []string, who string) {
	it.Needs = needs
	it.NeedTold = slices.DeleteFunc(slices.Clone(it.NeedTold), func(id string) bool { return !slices.Contains(needs, id) })
	switch wait := !f.needsMet(it); {
	case it.Lane == LaneWaiting && wait:
		f.block(it, who)
	case it.Lane == LaneBlocked && wait:
		it.Summary = f.blockedText(it)
		f.tellLost(it)
	case it.Lane == LaneBlocked:
		f.unblock(it, who, "Nothing it needs is still open, so it starts.")
	}
}

// block puts a task that waits in line into Blocked for its needs. Call
// with f.mu held; the caller saves.
func (f *Factory) block(it *Item, who string) {
	why := f.blockedText(it)
	f.shift(it, LaneBlocked, who, why)
	it.Summary = why
	f.derive(it)
	f.tellLost(it)
}

// unblock puts a blocked task at the end of the line. Call with f.mu held;
// the caller saves.
func (f *Factory) unblock(it *Item, who, why string) {
	f.shift(it, LaneWaiting, who, why)
	f.seatRun(it, LaneBlocked, who, "", "")
}

// lookAtNeeds brings one blocked task up to date with the tasks it needs:
// it starts once they are merged (true), else its words follow what became
// of them and the Lead is told of one that was lost. Call with f.mu held.
func (f *Factory) lookAtNeeds(it *Item) bool {
	if f.needsMet(it) {
		done := "merged"
		if f.keptNeeds(it) != "" {
			done = "done"
		}
		f.unblock(it, "rig-roll", "Every task it needs is "+done+", so it starts.")
		f.saveItem(it)
		return true
	}
	told := f.tellLost(it)
	// Words someone else gave the task are left alone.
	text := f.blockedText(it)
	fresh := text != it.Summary && (told || strings.Contains(it.Summary, "Blocked: it needs "))
	if fresh {
		it.Summary = text
	}
	if fresh || told {
		f.saveItem(it)
	}
	return false
}

// tellLost tells the Lead of a needed task that was stopped or ended without
// a merge: once per task and need, in a line at the head of its next turn,
// never in a turn of its own (task architecture spec §5, S9). It says
// whether there was something to tell. Call with f.mu held; the caller
// saves the item.
func (f *Factory) tellLost(it *Item) bool {
	told := false
	for _, id := range it.Needs {
		w := f.needLost(id)
		if w == "" || slices.Contains(it.NeedTold, id) || f.quietPiece(id) {
			continue
		}
		it.NeedTold = append(it.NeedTold, id)
		do := "Change what it needs (task_edit with needs)"
		if it.Goal != nil {
			do = "Continue that piece"
		} else if !unstarted(it) {
			do = "Move it to waiting (task_move) to go on without it"
		}
		f.st.NotesTold = append(f.st.NotesTold, fmt.Sprintf("%s %q needs %s, and %s %s, so %s stays in Blocked. %s, or stop %s.", it.ID, it.Title, id, id, w, it.ID, do, it.ID))
		told = true
	}
	if told {
		f.saveState()
	}
	return told
}

// needed says whether a blocked task needs this one. Call with f.mu held.
func (f *Factory) needed(id string) bool {
	for _, it := range f.items {
		if isTask(it) && it.Lane == LaneBlocked && f.waitsOn(it, id) {
			return true
		}
	}
	return false
}

// needsMoved looks at every blocked task that needs a task that has moved.
func (f *Factory) needsMoved(id string) {
	f.mu.Lock()
	if f.shut || f.isClosed() {
		f.mu.Unlock()
		return
	}
	var wait []*Item
	for _, it := range f.items {
		if isTask(it) && it.Lane == LaneBlocked && f.waitsOn(it, id) {
			wait = append(wait, it)
		}
	}
	sort.Slice(wait, func(i, j int) bool { return idNum(wait[i].ID) < idNum(wait[j].ID) })
	woke := false
	for _, it := range wait {
		woke = f.lookAtNeeds(it) || woke
	}
	if woke {
		f.saveState()
		f.wakeEngine()
	}
	f.mu.Unlock()
	f.changed()
}

// errNeedsLocked is the refusal of new needs on a task that has started.
func errNeedsLocked(id string) error {
	return errors.New(id + " has already started, so what it needs is locked. To hold it for another task, move it to Blocked and name that task.")
}

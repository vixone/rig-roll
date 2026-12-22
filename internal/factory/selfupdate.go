package factory

import (
	"fmt"
	"sort"
)

// What a rebuild of rig-roll, the Lead's or auto mode's own (T-125), needs
// to know of a team: whether a check or a merge runs or waits to run, and
// whether the team is quiet.

// SelfUpdateSentence tells the Lead of the team on rig-roll's own
// checkout what hub_rebuild is still for; factory/workers/lead/worker.md
// says the same.
const SelfUpdateSentence = "In auto mode rig-roll updates itself after merged work, so use hub_rebuild only for an update you want sooner."

// checksAndMerges lists the checks and merges under way, for Busy. The
// caller holds f.mu.
func (f *Factory) checksAndMerges() []string {
	var out []string
	if n := f.checkJobs.Load(); n == 1 {
		out = append(out, "a check is running")
	} else if n > 1 {
		out = append(out, fmt.Sprintf("%d checks are running", n))
	}
	var ids []string
	for id, it := range f.items {
		if it.Merging {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		out = append(out, fmt.Sprintf("%s %q is merging", id, f.items[id].Title))
	}
	return out
}

// MergeWaiting says whether a check or a merge runs, or a task waits for
// its merge step: one behind another task's merge, or one whose merge card
// was answered and not yet acted on. A task whose merge card waits on the
// owner does not count: only the owner moves it.
func (f *Factory) MergeWaiting() bool {
	if f.checkJobs.Load() > 0 {
		return true
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := append(append([]string(nil), f.st.Queue...), f.st.Active...)
	for _, it := range f.items {
		if it.Merging {
			return true
		}
	}
	for _, id := range ids {
		it := f.items[id]
		if !openTask(it) || it.Run.Step != "merge" || it.Run.Paused != "" {
			continue
		}
		if d := it.pending(); d != nil && d.Kind == "merge" {
			continue
		}
		return true
	}
	return false
}

// Quiet says whether nothing runs or waits to run in the team: no member
// works, no stage or Lead turn of a task is under way, no check or merge
// runs or waits, and no task waits in line for a copy. Tasks that wait on
// the owner, or were stopped, do not count.
func (f *Factory) Quiet() bool {
	if len(f.Busy()) > 0 || f.DrainStages() > 0 || f.MergeWaiting() {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range f.st.Queue {
		if it := f.items[id]; openTask(it) && it.Run.Paused == "" {
			return false
		}
	}
	return true
}

// AutoMode says whether the team's auto mode is on.
func (f *Factory) AutoMode() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st.Config.Auto
}

// ActivityNote puts a line from rig-roll in the team's activity, under the Lead's
// name, without giving the Lead a turn (TellLead does that).
func (f *Factory) ActivityNote(text string) {
	lead := f.Member(f.Lead())
	if lead == nil {
		return
	}
	f.emit(Event{Kind: "note", Member: lead.Name, Text: text})
}

package factory

import (
	"fmt"
	"sort"
	"strings"

	"rigroll/internal/worktree"
)

// Tasks side by side can change the same files. rig-roll catches that
// early, so the clash goes back to the Builder and never waits for the
// owner's merge Yes:
//
//   - Each stage brief lists the files the other open tasks change
//     ("Side by side"), so the team can keep clear of them.
//   - When a Builder hands over, rig-roll says so on the task and tells
//     the Lead if another open task changes the same files.
//   - Before the review, and again before the merge card, rig-roll merges
//     the branch the task merges into into the task's branch when that
//     branch changed the same files meanwhile. A clean merge is only
//     noted; a conflict goes back to the Builder (sendEarly), sharing the
//     ConflictRounds limit with conflicts found at the merge.

// branchFiles is the files a task's branch changes against its base, or
// nil. The caller holds f.mu.
func (f *Factory) branchFiles(it *Item) []string {
	if !f.git || it == nil || it.Branch == "" || it.Run == nil || it.Run.Base == "" {
		return nil
	}
	_, files, err := worktree.Ahead(f.Project, it.Branch, it.Run.Base)
	if err != nil {
		return nil
	}
	return files
}

// overlap is the files in both lists, sorted.
func overlap(a, b []string) []string {
	in := map[string]bool{}
	for _, x := range a {
		in[x] = true
	}
	var out []string
	for _, x := range b {
		if in[x] {
			out = append(out, x)
			delete(in, x)
		}
	}
	sort.Strings(out)
	return out
}

// otherOpen is the other open tasks that have a branch, oldest first. The
// caller holds f.mu.
func (f *Factory) otherOpen(it *Item) []*Item {
	var out []*Item
	for id, x := range f.items {
		if id != it.ID && openTask(x) && x.Branch != "" && x.Run.Paused != "closed" {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return idNum(out[i].ID) < idNum(out[j].ID) })
	return out
}

// fileList names at most eight files.
func fileList(files []string) string {
	if len(files) > 8 {
		return strings.Join(files[:8], ", ") + fmt.Sprintf(" and %d more", len(files)-8)
	}
	return strings.Join(files, ", ")
}

// sideBySide is the "Side by side" section of a stage brief: the files the
// other open tasks change, so the team can keep clear of them. Empty when
// no other task changes anything. The caller holds f.mu.
func (f *Factory) sideBySide(it *Item) string {
	var lines []string
	for _, x := range f.otherOpen(it) {
		if files := f.branchFiles(x); len(files) > 0 {
			lines = append(lines, fmt.Sprintf("- %s changes %s", x.ID, fileList(files)))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "## Side by side\n\nOther open tasks change these files. Change them only where this task needs it: the task merged second has to merge the other's changes first.\n\n" + strings.Join(lines, "\n") + "\n\n"
}

// clashWarning says on the task, and tells the Lead, when a Builder's
// hand-over changed files another open task changes too. It tells once per
// pair of tasks, in either order, while both are open; when the pair comes
// to share more files, it tells again naming only the new ones. The pairs
// told are kept in state.json (State.Clashes), so a restart repeats none.
// The caller holds f.mu.
func (f *Factory) clashWarning(it *Item) {
	mine := f.branchFiles(it)
	if len(mine) == 0 {
		return
	}
	changed := f.forgetClashes()
	for _, x := range f.otherOpen(it) {
		both := overlap(mine, f.branchFiles(x))
		fresh := newFiles(both, f.st.Clashes[clashKey(it.ID, x.ID)])
		if len(fresh) == 0 {
			continue
		}
		if f.st.Clashes == nil {
			f.st.Clashes = map[string][]string{}
		}
		f.st.Clashes[clashKey(it.ID, x.ID)] = mergeFiles(f.st.Clashes[clashKey(it.ID, x.ID)], fresh)
		changed = true
		text := fmt.Sprintf("%s and %s both change %s. The one merged second gets the other's changes merged in before its review or its merge card, and any conflict goes back to its Builder.", it.ID, x.ID, fileList(fresh))
		if hasBlockText(it, text) {
			continue
		}
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
		lead := f.def.Foreman
		f.emit(Event{Kind: "note", Member: lead, Text: text})
		go f.queueLeadNote("", "note", text, "", false, nil) // it takes f.mu
	}
	if changed {
		f.saveState()
	}
}

// clashKey names a pair of tasks the same in either order: the older first.
func clashKey(a, b string) string {
	if idNum(b) < idNum(a) || (idNum(b) == idNum(a) && b < a) {
		a, b = b, a
	}
	return a + " " + b
}

// forgetClashes drops the pairs told of where a task is no longer open, so
// a pair is told again only if both are open again. It reports whether
// anything was dropped. The caller holds f.mu.
func (f *Factory) forgetClashes() bool {
	gone := false
	for key := range f.st.Clashes {
		ids := strings.Fields(key)
		if len(ids) != 2 || !openTask(f.items[ids[0]]) || !openTask(f.items[ids[1]]) {
			delete(f.st.Clashes, key)
			gone = true
		}
	}
	return gone
}

// newFiles is the files in both that told does not hold.
func newFiles(both, told []string) []string {
	seen := map[string]bool{}
	for _, x := range told {
		seen[x] = true
	}
	var out []string
	for _, x := range both {
		if !seen[x] {
			out = append(out, x)
		}
	}
	return out
}

// mergeFiles is a and b together, sorted.
func mergeFiles(a, b []string) []string {
	out := append(append([]string(nil), a...), b...)
	sort.Strings(out)
	return out
}

func hasBlockText(it *Item, text string) bool {
	for _, b := range it.Blocks {
		if b.Who == "rig-roll" && b.Text == text {
			return true
		}
	}
	return false
}

// syncBase merges the branch the task merges into into the task's branch
// when that branch changed files this task changes too since the task
// branched or last merged it. when is "review" or "card": what comes next,
// or "recheck": a second check at the merge, which brings the branch in
// whichever files it changed, so the result is about its newest commit.
// With no fix rounds left (ConflictRounds) a recheck still takes a clean
// merge; a clash is undone, and the task says its check lacks the branch.
// It reports true when the task goes back to its Builder with a conflict;
// the caller then saves and goes on with the run. The caller holds f.mu.
func (f *Factory) syncBase(it *Item, when string) bool {
	r := it.Run
	always := when == "recheck"
	if always {
		when = "card" // a clash is fixed as one found before a new card
	}
	impl := f.implementStage()
	if !f.git || impl == nil || r.Base == "" || it.Branch == "" || r.Conflict != nil {
		return false
	}
	spent := r.Fixes >= ConflictRounds
	if spent && !always {
		return false
	}
	n, moved, err := worktree.Ahead(f.Project, r.Base, it.Branch)
	if err != nil || n == 0 {
		return false
	}
	if err := f.prepareWork(it); err != nil {
		return false
	}
	work := f.workOf(it)
	// What the team left uncommitted counts too, as checkBranch does.
	worktree.CommitAll(work, fmt.Sprintf("%s: %s (changes the team left uncommitted)", it.ID, it.Title))
	both := overlap(f.branchFiles(it), moved)
	if len(both) == 0 && !always {
		return false // the merge will be clean; nothing to do now
	}
	before, err := worktree.Head(work, "HEAD")
	if err != nil {
		return false
	}
	next := "the review"
	if when == "card" {
		next = "the merge card"
	}
	if always {
		next = "the check runs again"
	}
	did := "changed " + fileList(both) + " meanwhile, as this task does"
	if len(both) == 0 {
		did = "moved on meanwhile"
	}
	files, err := worktree.BeginMerge(work, r.Base)
	if err != nil {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("%s %s. rig-roll could not merge it into the task's branch before %s: %s", r.Base, did, next, err.Error()), At: now()})
		return false
	}
	if len(files) == 0 {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("%s %s. rig-roll merged %s into the task's branch before %s, with no conflict. Nothing was changed in your checkout.", r.Base, did, r.Base, next), At: now()})
		return false
	}
	if spent {
		text := fmt.Sprintf("%s %s, and merging it into the task's branch conflicts in %s. This task's %d tries to fix a clash are used up, so rig-roll undid that merge and runs the check on the branch as it is: the result does not cover the newest %s, and a Yes will meet the clash.", r.Base, did, fileList(files), ConflictRounds, r.Base)
		if err := worktree.AbortMerge(work); err != nil {
			text += " Undoing the merge failed: " + err.Error()
		}
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
		return false
	}
	r.Fixes++
	r.Conflict = &ConflictFix{Target: r.Base, Files: files, Before: before, Phase: "build", When: when, Resume: r.Stage}
	who := f.heldName(it, impl)
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("Clash with work merged meanwhile: %s %s, and merging it into the task's branch conflicts in %s. Sending it back to %s to resolve before %s, so the clash does not reach your merge. Nothing was changed in your checkout.", r.Base, did, fileList(files), who, next), At: now()})
	r.Stage, r.Step, r.Gate, r.WorkItem = impl.Name, "work", 0, ""
	it.Summary = "Fixing a clash with " + r.Base + " in " + fileList(files) + "."
	return true
}

package factory

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"rigroll/internal/worktree"
)

// Tasks side by side can change the same files. rig-roll catches that
// early, so the clash goes back to the Builder and never waits for the
// owner's merge Yes:
//
//   - Each stage brief lists the files the other open tasks change
//     ("Side by side"), so the team can keep clear of them.
//   - When a Builder hands over, rig-roll says so on the task if another
//     open task changes the same files.
//   - At the start of a stage, and again before the merge card, rig-roll
//     merges the branch the task merges into into the task's branch when
//     that branch changed the same files meanwhile. At a stage start it does
//     so too when the task's branch is far behind (baseBehind, baseAge), and
//     before the check for a merge card whichever files changed (merged.go).
//     A clean merge is only noted; a conflict goes back to the Builder,
//     sharing the ConflictRounds limit with conflicts found at the merge.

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
		if id != it.ID && id != it.PartOf && x.PartOf != it.ID && openTask(x) && x.Branch != "" && x.Run.Paused != "closed" {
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

// clashWarning says on the task, and not to the Lead, when a Builder's
// hand-over changed files another open task changes too. It says so once per
// pair of tasks, in either order, while both are open; when the pair comes
// to share more files, it says so again naming only the new ones. The pairs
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
// branched or last merged it. when is "stage", "review" or "card": what
// comes next, "merge": the check for a merge card, or "recheck": a second
// check at the merge. These two bring the branch in whichever files it
// changed, so the result is about its newest commit. "asked" is a recheck the owner or the Lead asked for; "recheck"
// is one rig-roll started itself (the watchdog, a restart). At the start of
// a stage, the review among them, a branch far behind (far) takes it too.
// With no fix rounds left (ConflictRounds) they still take a clean
// merge. A clash then goes back to the Builder when asked for, as their
// asking is the decision the limit waits for; rig-roll's own undoes it, and
// the task says its check lacks the branch.
// It reports true when the task goes back to its Builder with a conflict;
// the caller then saves and goes on with the run. The caller holds f.mu.
func (f *Factory) syncBase(it *Item, when string) bool {
	r := it.Run
	asked := when == "asked"
	again := asked || when == "recheck"
	latest := when == "merge"
	always := again || latest
	if always {
		when = "card" // a clash is fixed as one found before a new card
	}
	impl := f.implementStage()
	if !f.git || impl == nil || r.Base == "" || it.Branch == "" || f.onGoalRoad(it) {
		return false
	}
	spent := r.Fixes >= ConflictRounds && !asked
	if spent && !always {
		return false
	}
	n, moved, err := worktree.Ahead(f.Project, r.Base, it.Branch)
	if err != nil || n == 0 {
		return false
	}
	if r.Conflict != nil {
		// Only past a solved clash: an open one would be met again and again.
		return latest && r.Conflict.Solved && f.baseAfterFix(it, impl)
	}
	head, err := worktree.Head(f.Project, r.Base)
	if err != nil || when != "card" && head == r.GaveUp {
		return false // the Builder could not fix this very clash
	}
	if err := f.prepareWork(it); err != nil {
		return false
	}
	work := f.workOf(it)
	// What the team left uncommitted counts too, as checkBranch does.
	loose, err := worktree.Uncommitted(work)
	if err != nil {
		return false
	}
	both := overlap(append(f.branchFiles(it), loose...), moved)
	behind := ""
	if when != "card" {
		behind = f.farBehind(it)
	}
	if len(both) == 0 && behind == "" && !always {
		return false // the merge will be clean; nothing to do now
	}
	if _, err := worktree.CommitAll(work, fmt.Sprintf("%s: %s (changes the team left uncommitted)", it.ID, it.Title)); err != nil {
		return false // no merge over work that is not safe
	}
	before, err := worktree.Head(work, "HEAD")
	if err != nil {
		return false
	}
	next := "the review"
	switch {
	case again:
		next = "the check runs again"
	case when == "card":
		next = "the merge card"
	case when == "stage":
		next = "the stage " + r.Stage
	}
	did := "changed " + fileList(both) + " meanwhile, as this task does"
	switch {
	case len(both) > 0:
	case behind != "":
		did = behind
	default:
		did = "moved on meanwhile"
	}
	if own, _, err := worktree.Ahead(f.Project, it.Branch, r.Base); err == nil && own == 0 {
		// Nothing was built yet: the branch only moves up to its base. A
		// merge commit would look like work of the task's own.
		text := fmt.Sprintf("%s %s. rig-roll moved the task's branch, which has no commits of its own yet, up to %s before %s.", r.Base, did, r.Base, next)
		if err := worktree.FastForward(work, r.Base); err != nil {
			text = fmt.Sprintf("%s %s. rig-roll could not move the task's branch up to it before %s: %s", r.Base, did, next, err.Error())
		}
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
		return false
	}
	files, err := worktree.BeginMerge(work, r.Base)
	if err != nil {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("%s %s. rig-roll could not merge it into the task's branch before %s: %s", r.Base, did, next, err.Error()), At: now()})
		return false
	}
	if len(files) == 0 {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("%s %s. rig-roll merged %s into the task's branch before %s, with no conflict. Nothing was changed in your checkout.", r.Base, did, r.Base, next), At: now()})
		f.carryOwnFailure(it, before)
		if when == "card" && !again {
			f.tookBase(it, before)
		}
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
	r.Conflict = &ConflictFix{Target: r.Base, Head: head, Files: files, Before: before, Phase: "build", When: when, Resume: r.Stage}
	r.clashed()
	if when == "stage" {
		r.Conflict.Handover, r.Conflict.From = r.Handover, r.From
	}
	who := f.heldName(it, impl)
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("Clash with work merged meanwhile: %s %s, and merging it into the task's branch conflicts in %s. Sending it back to %s to resolve before %s, so the clash does not reach your merge. Nothing was changed in your checkout.", r.Base, did, fileList(files), who, next), At: now()})
	f.advance(it, "work", impl.Name)
	it.Summary = "Fixing a clash with " + r.Base + " in " + fileList(files) + "."
	return true
}

// A branch this far behind its base takes it in at the start of a stage,
// whichever files changed (row S6 of the task design).
const (
	baseBehind = 50
	baseAge    = 3 * 24 * time.Hour
)

// farBehind says what the base did meanwhile when the task's branch is far
// behind it, or "". The caller holds f.mu.
func (f *Factory) farBehind(it *Item) string {
	n, since, err := worktree.Behind(f.Project, it.Branch, it.Run.Base)
	switch {
	case err != nil || n == 0:
		return ""
	case n >= baseBehind:
		return fmt.Sprintf("is %d commits ahead of the task's branch", n)
	case !since.IsZero() && staleNow().Sub(since) > baseAge:
		return fmt.Sprintf("moved on more than %d days ago", int(baseAge.Hours()/24))
	}
	return ""
}

// resumeStage goes on with the stage a clash found at its start held up:
// the review, or any other stage, which gets back the hand-over it was to
// start from. note tells its member what happened. The caller holds f.mu.
func (f *Factory) resumeStage(it *Item, note string) {
	r, c := it.Run, it.Run.Conflict
	if c.When == "stage" {
		r.Handover, r.From = c.Handover, c.From
	}
	r.dropConflict()
	r.Notes = append(r.Notes, note)
	f.advance(it, "work", c.Resume)
}

// interrupted is the note of a turn that a restart cut.
const interrupted = "You were interrupted, continue."

// keepNotes saves the notes a clash fix's prompt takes, for the stage the
// clash held up. A restart gives late answers again; they are kept once.
func (r *Run) keepNotes() {
	c := r.Conflict
	if c == nil || !c.atStage() {
		return
	}
	for _, n := range r.Notes {
		if n != interrupted && !inList(c.Notes, n) {
			c.Notes = append(c.Notes, n)
		}
	}
}

// dropConflict ends a clash fix and gives the run its notes back.
func (r *Run) dropConflict() {
	r.Notes = append(r.Conflict.Notes, r.Notes...)
	r.Conflict = nil
}

// atStage says whether the clash was found at the start of a stage, which
// goes on after it.
func (c *ConflictFix) atStage() bool {
	return (c.When == "review" || c.When == "stage") && c.Resume != ""
}

// nextStep names what the clash held up.
func (c *ConflictFix) nextStep() string {
	switch c.When {
	case "card":
		return "the merge card"
	case "stage":
		return "the stage " + c.Resume
	}
	return "the review"
}

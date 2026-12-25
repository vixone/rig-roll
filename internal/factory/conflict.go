package factory

import (
	"fmt"
	"regexp"
	"strings"

	"rigroll/internal/ofs"
	"rigroll/internal/worktree"
)

// A merge refused because both sides changed the same lines goes back to
// the team: rig-roll merges the branch the task merges into into the task's
// branch, in the worktree, and leaves the conflict there. The Builder
// resolves it, rig-roll checks that the merge was finished properly, the
// Reviewer judges the resolution, and a new merge card says what was
// resolved. Nothing is rebased, and the owner's checkout is not touched.

// sendBack starts fixing a conflict after a refused merge. It reports false
// when it cannot, and the merge is refused as before. Call with f.mu held.
func (f *Factory) sendBack(it *Item, ce *worktree.ConflictError) bool {
	r := it.Run
	impl := f.implementStage()
	if impl == nil || r.Fixes >= ConflictRounds || !f.git {
		return false
	}
	if err := f.prepareWork(it); err != nil {
		return false
	}
	work := f.workOf(it)
	before, err := worktree.Head(work, "HEAD")
	if err != nil {
		return false
	}
	head, err := worktree.Head(f.Project, ce.Target)
	if err != nil {
		return false
	}
	files, err := worktree.BeginMerge(work, ce.Target)
	if err != nil {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "rig-roll tried to merge " + ce.Target + " into the task's branch in the team's worktree to fix the conflict, and could not: " + err.Error(), At: now()})
		return false
	}
	r.Fixes++
	c := &ConflictFix{Target: ce.Target, Head: head, Files: ce.Files, Before: before, Phase: "build"}
	if len(files) > 0 {
		c.Files = files
		r.clashed()
	}
	r.Conflict = c
	who := f.heldName(it, impl)
	where := strings.Join(c.Files, ", ")
	if where == "" {
		where = "some files"
	}
	if len(files) == 0 {
		// It merged cleanly in the worktree: there is nothing to resolve,
		// only the result to check.
		c.Solved = true
		c.Account = fmt.Sprintf("rig-roll merged %s into the branch with no lines left to resolve.", ce.Target)
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("The merge was refused: both sides changed the same lines in %s. In the team's worktree %s merged into the task's branch without a conflict, so rig-roll checks that instead. Nothing was changed in your checkout.", where, ce.Target), At: now()})
		f.afterResolved(it)
	} else {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("The merge was refused: both sides changed the same lines in %s. Sending it back to %s to fix: rig-roll started merging %s into %s in the team's worktree. Nothing was changed in your checkout.", where, who, ce.Target, it.Branch), At: now()})
		f.advance(it, "work", impl.Name)
	}
	it.Summary = "Fixing a merge conflict in " + where + "."
	return true
}

// reviewStage is the first stage worked by a member with the role review,
// or nil. The caller holds f.mu.
func (f *Factory) reviewStage() *ofs.Stage {
	for _, s := range f.def.Blueprint.Root.Stages {
		if m := f.member(s.Worker); m != nil && m.Kind == "review" {
			return s
		}
	}
	return nil
}

// afterResolved sends a resolved conflict to the Reviewer, or straight to
// the merge card when no one reviews. The check runs again before either.
func (f *Factory) afterResolved(it *Item) {
	r := it.Run
	if rs := f.reviewStage(); rs != nil && f.goalOf(it) == nil {
		r.Conflict.Phase = "review"
		f.advance(it, "work", rs.Name)
		return
	}
	f.advance(it, "merge", r.Stage)
}

// verdictLineRE finds a VERDICT line; verdictRE is one that counts: the
// verdict stands alone on it, with nothing but bold marks or backticks
// around it and a full stop.
var (
	verdictLineRE = regexp.MustCompile("(?i)verdict[*_`]*:")
	verdictRE     = regexp.MustCompile("(?i)^[\\s*_`]*verdict[*_`]*:[\\s*_`]*(ready|changes needed)[\\s*_`]*\\.?[\\s*_`]*$")
)

// verdict is what the last VERDICT line of a review says, or "" when there
// is no such line or it holds other words too ("ready once T-1 is merged").
func verdict(text string) string {
	said := ""
	for _, line := range strings.Split(text, "\n") {
		if !verdictLineRE.MatchString(line) {
			continue
		}
		said = ""
		if m := verdictRE.FindStringSubmatch(line); m != nil {
			said = strings.ToLower(m[1])
		}
	}
	return said
}

// conflictStep acts on the Builder's or the Reviewer's turn on a conflict.
// It is called with f.mu held and releases it.
func (f *Factory) conflictStep(it *Item) (bool, error) {
	r := it.Run
	c := r.Conflict
	impl := f.implementStage()
	if c == nil || impl == nil {
		f.advance(it, "merge", r.Stage)
		f.saveItem(it)
		f.mu.Unlock()
		return true, nil
	}
	who := f.heldName(it, impl)
	again := func(problem string) {
		c.Round++
		c.Phase, c.Problem = "build", problem
		f.advance(it, "work", impl.Name)
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("%s Sending it back to %s (try %d of %d).", problem, who, c.Round, ConflictRounds), At: now()})
	}
	if c.Phase == "review" {
		v := verdict(r.Handover)
		c.Verdict = v
		switch {
		case v == "ready":
			f.advance(it, "merge", r.Stage)
		case c.Round < ConflictRounds:
			again("The Reviewer did not approve the resolution of the merge conflict.")
		default:
			c.Warning = "Warning: the Reviewer did not approve the resolution of the merge conflict. Read the merge commit before you merge."
			f.advance(it, "merge", r.Stage)
		}
		f.saveItem(it)
		f.mu.Unlock()
		return true, nil
	}

	files, target, before, head := c.Files, c.Target, c.Before, c.Head
	msg := fmt.Sprintf("Merge %s into %s", target, it.Branch)
	work := f.workOf(it)
	gen := it.Gen
	f.mu.Unlock()
	// The merge is judged against the commit that was merged in, so a
	// target that moved on since does not fail it (newerBase).
	worktree.AbortUntouched(work, head)
	merged := target
	if head != "" && worktree.Contains(f.Project, target, head) {
		merged = head
	}
	problem := ""
	if m := worktree.Markers(work, files); len(m) > 0 {
		// Not committed: the merge stays open for the next try.
		problem = "conflict markers (<<<<<<< or >>>>>>>) are left in " + strings.Join(m, ", ")
	} else if _, err := worktree.CommitAll(work, msg); err != nil {
		problem = err.Error()
	} else if err := worktree.CheckResolved(work, merged, before, files); err != nil {
		problem = strings.ReplaceAll(err.Error(), merged, target)
	}
	var undo error
	giveUp := problem != "" && c.Round >= ConflictRounds
	if giveUp {
		undo = worktree.AbortMerge(work)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.moved(it, gen, "check of the clash fix") {
		return false, nil
	}
	if problem == "" && f.newerBase(it, impl) {
		f.saveItem(it)
		return true, nil
	}
	files = c.allFiles()
	switch {
	case problem == "":
		c.Solved, c.Account, c.Problem = true, r.Handover, ""
		next := "rig-roll runs the check again"
		if rs := f.reviewStage(); rs != nil {
			next += " and " + f.memberName(rs.Worker) + " reviews the resolution"
		}
		if c.atStage() {
			// Found before the review or another stage: the one that was
			// due now sees the whole task with the merge in it.
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("%s resolved the clash with %s in %s and committed the merge. %s goes on as planned.", who, target, strings.Join(files, ", "), capital(c.nextStep())), At: now()})
			this, then := "review", "Judge the task with that merge in it."
			if c.When == "stage" {
				this, then = "stage", "Work with that merge in it."
			}
			f.resumeStage(it, fmt.Sprintf("Before this %s, %s changed the same files as this task; %s merged it into the branch and resolved the conflict in %s. %s", this, target, f.merger(), strings.Join(files, ", "), then))
			break
		}
		then := next + " before a new merge card"
		if f.goalOf(it) != nil {
			then = "rig-roll puts it onto the goal's branch"
		}
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("%s resolved the merge conflict with %s in %s and committed the merge. %s.", who, target, strings.Join(files, ", "), then), At: now()})
		f.afterResolved(it)
	case !giveUp:
		again("The merge conflict is not resolved yet: " + problem + ".")
	default:
		c.Warning = fmt.Sprintf("Warning: the merge conflict with %s in %s was not resolved: %s.", target, strings.Join(files, ", "), problem)
		if undo == nil {
			c.Warning += " rig-roll undid the unfinished merge in the worktree, so merging will be refused again."
		}
		if c.atStage() {
			// What was due still happens; the same clash is not tried
			// again at the next stage.
			r.GaveUp, _ = worktree.Head(f.Project, target)
			f.resumeStage(it, c.Warning)
			break
		}
		f.advance(it, "merge", r.Stage)
	}
	f.saveItem(it)
	return true, nil
}

// conflictEvidence puts what happened to a conflict at the top of the merge
// card's evidence.
func conflictEvidence(c *ConflictFix, ev []string) []string {
	if c == nil {
		return ev
	}
	var top []string
	if c.Solved {
		line := fmt.Sprintf("A merge conflict with %s was resolved in: %s.", c.Target, strings.Join(c.allFiles(), ", "))
		if a := firstLine(c.Account); a != "" {
			line += " " + a
		}
		top = append(top, line)
		if c.Verdict != "" {
			top = append(top, "The Reviewer's verdict on the resolution: "+c.Verdict+".")
		}
	}
	if c.Warning != "" {
		top = append(top, c.Warning)
	}
	return append(top, ev...)
}

// workTitle names a stage's work item; a conflict being fixed says so.
func workTitle(s *ofs.Stage, it *Item) string {
	if c := it.Run.Conflict; c != nil {
		if c.Phase == "review" {
			return "Review the conflict resolution for " + it.Title
		}
		return "Fix the merge conflict for " + it.Title
	}
	return stageTitle(s, it)
}

// conflictPrompt is the Builder's brief for a merge conflict. The caller
// holds f.mu.
func (f *Factory) conflictPrompt(it *Item, s *ofs.Stage, wi *Item) string {
	r, c := it.Run, it.Run.Conflict
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s\n\nStage %q of the blueprint, recorded as %s. Work on the branch %s in %s.\n\n", it.ID, it.Title, s.Name, wi.ID, it.Branch, f.workOf(it))
	b.WriteString("## Fix the merge conflict\n\n")
	switch {
	case (c.When == "goal" || c.When == "stage" && f.goalOf(it) != nil) && len(c.Earlier) == 0:
		fmt.Fprintf(&b, "Other pieces of the same goal were put onto %s meanwhile, and merging it into this piece's branch conflicts in %s.\n\n", c.Target, strings.Join(c.Files, ", "))
	case c.When == "goalfix" && len(c.Earlier) == 0:
		fmt.Fprintf(&b, "%s changed the same lines as the goal's pieces, and merging it into this piece's branch conflicts in %s. Nothing was changed in the owner's checkout.\n\n", c.Target, strings.Join(c.Files, ", "))
	case len(c.Earlier) > 0:
		fmt.Fprintf(&b, "Your last resolution is committed, but %s moved on meanwhile, and merging the newer %s into this task's branch conflicts in %s. Nothing was changed in the owner's checkout.\n\n", c.Target, c.Target, strings.Join(c.Files, ", "))
	case c.When != "":
		fmt.Fprintf(&b, "Before %s, rig-roll found that %s changed files this task changes too, since the task began (another task was merged meanwhile). Merging %s into this task's branch conflicts in %s. Resolve it now, so the clash does not reach the owner's merge. Nothing was changed in the owner's checkout.\n\n", c.nextStep(), c.Target, c.Target, strings.Join(c.Files, ", "))
	default:
		fmt.Fprintf(&b, "The owner said yes to merging this task's branch into %s, and the merge was refused: both sides changed the same lines in %s. Nothing was changed in the owner's checkout.\n\n", c.Target, strings.Join(c.Files, ", "))
	}
	if c.Problem == "" {
		fmt.Fprintf(&b, "rig-roll has already started merging %s into %s in the worktree (`git merge --no-ff %s`). The conflicts are in the files above, marked with <<<<<<<, ======= and >>>>>>>.\n\n", c.Target, it.Branch, c.Target)
	} else {
		fmt.Fprintf(&b, "Your last resolution was not accepted: %s\n\n", strings.TrimSpace(c.Problem))
		if r.From != "" && r.From != wi.Member && r.Handover != "" {
			fmt.Fprintf(&b, "What %s said:\n\n%s\n\n", f.memberName(r.From), strings.TrimSpace(r.Handover))
		}
		fmt.Fprintf(&b, "If the merge is no longer in progress and %s is not yet merged into the branch, start it again with `git merge --no-ff %s`.\n\n", c.Target, c.Target)
	}
	b.WriteString("What to do:\n")
	b.WriteString("- Resolve every conflict, keeping the intent of both sides: what this task added and what changed on " + c.Target + " meanwhile. Leave no conflict markers.\n")
	b.WriteString("- Run the project's tests and fix what the merge broke.\n")
	b.WriteString("- Commit the merge (`git add` the files, then `git commit --no-edit`). If you do not, rig-roll commits what you leave.\n")
	fmt.Fprintf(&b, "- Never rebase, reset or otherwise rewrite the branch's history, and never touch the owner's checkout at %s.\n\n", f.Project)
	fmt.Fprintf(&b, "## What the owner asked for in this task\n\n%s\n\n", strings.TrimSpace(r.Request))
	if len(r.Notes) > 0 {
		b.WriteString("## Since then\n\n")
		for _, n := range r.Notes {
			b.WriteString(strings.TrimSpace(n) + "\n\n")
		}
	}
	b.WriteString("When you are done, end with your hand-over as your last message. Start it with one line that sums up the resolution, then say for each file what was resolved and how, and what the tests showed.")
	return b.String()
}

// conflictReview is what the Reviewer's brief adds for a resolved conflict.
// The caller holds f.mu.
func (f *Factory) conflictReview(it *Item) string {
	c := it.Run.Conflict
	var b strings.Builder
	b.WriteString("## Review the conflict resolution\n\n")
	files := strings.Join(c.allFiles(), ", ")
	why := fmt.Sprintf("Merging the branch into %s was refused because both sides changed the same lines in %s.", c.Target, files)
	if c.When != "" {
		why = fmt.Sprintf("Before the merge card, rig-roll found that %s changed the same lines as this task in %s meanwhile.", c.Target, files)
	}
	find := "find it with `git log --merges -1`, read it with `git show --cc <commit>`"
	if len(c.Commits) > 0 {
		// A newer merge of the target may stand on top of it.
		find = "read each with `git show --cc <commit>`: " + strings.Join(c.Commits, ", ")
	}
	fmt.Fprintf(&b, "This is not a new review of the whole task. %s rig-roll merged %s into the branch in the worktree, and the Builder resolved the conflict and committed the merge (%s).\n\n", why, c.Target, find)
	b.WriteString("Judge the resolution: did the intent of both sides survive, is nothing lost or doubled, and does rig-roll's check below still pass? The Builder's account is the hand-over above; check it against the merge commit.\n\n")
	return b.String()
}

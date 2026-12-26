package factory

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"rigroll/internal/worktree"
)

// The end of a goal: once every piece is on its branch, rig-roll brings the
// owner's branch into it and runs the full check (step goalsync), the
// Reviewer reads the goal's changes where the team has a review stage (step
// work), the Lead judges and reports (step report), and one merge card asks
// the owner. What fails or is found becomes new pieces, never more than
// twice each; then a card asks.

const (
	goalFixes  = 2 // fix pieces for a failed end before the Lead takes it
	goalRounds = 2 // rounds of pieces for what the review finds
)

// goalProblem is what kept the owner's branch and the goal's apart from a
// passed check. The zero value is no problem.
type goalProblem struct {
	clash []string // the files that clash
	check *CheckResult
}

func (p goalProblem) any() bool { return p.clash != nil || p.check != nil && !p.check.OK }

func (p goalProblem) words(base string) string {
	if p.clash != nil {
		return fmt.Sprintf("%s clashes with the goal's branch in %s.", base, fileList(p.clash))
	}
	return fmt.Sprintf("rig-roll's check of the goal failed:\n$ %s\n%s\n%s", p.check.Command, p.check.Error, strings.TrimSpace(p.check.Output))
}

// checkGoal brings the owner's branch into the goal's and runs the check.
// stopped says it was cut off and runs again. Called without f.mu.
func (f *Factory) checkGoal(id string) (p goalProblem, stopped bool, err error) {
	f.mu.Lock()
	it := f.items[id]
	if it == nil || it.Run == nil {
		f.mu.Unlock()
		return p, true, nil
	}
	if err := f.prepareWork(it); err != nil {
		f.mu.Unlock()
		return p, false, err
	}
	work, base, command := f.workOf(it), it.Run.Base, f.st.Config.Check
	loose := fmt.Sprintf("%s: %s (changes the team left uncommitted)", id, it.Title)
	f.mu.Unlock()
	worktree.AbortMerge(work) // cut off in the middle
	if _, err := worktree.CommitAll(work, loose); err != nil {
		return p, false, err
	}
	err = worktree.Merge(work, base)
	var ce *worktree.ConflictError
	if errors.As(err, &ce) {
		p.clash = append([]string{}, ce.Files...)
		return p, false, nil
	}
	if err != nil {
		return p, false, err
	}
	if p.check, err = f.checkBranch(id, true); err != nil {
		return p, false, err
	}
	return p, p.check == nil && command != "", nil
}

// goalSync is the step goalsync. Called with f.mu held; it releases it.
func (f *Factory) goalSync(it *Item) (bool, error) {
	if done, more := f.goalAnswer(it); done {
		f.mu.Unlock()
		return more, nil
	}
	id, gen := it.ID, it.Gen
	it.Summary = "rig-roll brings " + it.Run.Base + " into the goal's branch and checks it."
	f.saveItem(it)
	f.mu.Unlock()
	f.changed()
	p, stopped, err := f.checkGoal(id)
	f.mu.Lock()
	defer f.mu.Unlock()
	if stopped || stoppedByHand(it) || f.isClosed() || f.moved(it, gen, "check of the goal") {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if p.any() {
		return f.goalFailed(it, p)
	}
	g, r := it.Goal, it.Run
	g.Tries, g.LeadTried, g.Clashed = 0, false, nil
	if len(r.Changes) == 0 { // else the Lead's own list for the goal stays
		r.Criteria = nil
		lines := f.standingCriteria()
		for _, piece := range g.Pieces {
			if piece.Fix || piece.Dropped {
				continue
			}
			if x := f.find(piece.Task); x != nil && x.Run != nil && len(x.Run.Changes) > 0 {
				lines = append(lines, f.ownCriteria(x)...) // criteria.go
			} else {
				lines = append(lines, strings.Join(strings.Fields(piece.Done), " "))
			}
		}
		for _, text := range lines {
			r.Criteria = append(r.Criteria, Criterion{Text: text})
		}
	}
	f.writeBrief(it, "")
	if rs := f.reviewStage(); rs != nil {
		f.advance(it, "work", rs.Name)
	} else {
		f.advance(it, "report", "")
	}
	f.saveItem(it)
	return true, nil
}

// goalFailed mends a failed end: two fix pieces without a turn of the Lead,
// then one turn of the Lead, then the owner's card. Call with f.mu held; it
// may let go of it for the Lead's turn.
func (f *Factory) goalFailed(it *Item, p goalProblem) (bool, error) {
	g := it.Goal
	what := p.words(it.Run.Base)
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: what, At: now()})
	g.Clashed = p.clash
	it.Report = "" // an earlier report is not of this branch
	if len(it.Run.Changes) == 0 {
		it.Run.Criteria = nil
	} else {
		it.Run.clearMarks()
	}
	if g.Tries < goalFixes {
		g.Tries++
		f.addFix(it, what, p.clash, false)
		return false, nil
	}
	if !g.LeadTried {
		reply, ok, err := f.goalLeadTurn(it, fmt.Sprintf("# %s: %s\n\nThe end of this goal failed, and %d fix pieces did not mend it.\n\n%s\n\nRead what you need, then call goal_split with small new pieces that mend it (keys not used before: %s). rig-roll builds them and checks again. File none if only the owner can settle it, and say why.", it.ID, it.Title, g.Tries, what, strings.Join(pieceKeys(g), ", ")))
		if !ok {
			return false, err
		}
		g.LeadTried = true
		if reply != "" {
			it.Blocks = append(it.Blocks, Block{Who: f.def.Foreman, To: "you", Text: reply, At: now()})
		}
		if len(newPieces(g)) > 0 {
			f.release(it)
			return false, nil
		}
	}
	goOn, _, _ := f.goalAfter(it)
	f.goalCard(it, fmt.Sprintf("%s: the goal's branch is still not clean after fix pieces and the Lead's try. %s", it.ID, goOn), what)
	return false, nil
}

// goalLeadTurn asks the Lead about a goal's end, in which goal_split adds
// pieces. ok is false when the task moved, stopped or the turn failed.
// Called with f.mu held, which it lets go of for the turn.
func (f *Factory) goalLeadTurn(it *Item, prompt string) (reply string, ok bool, err error) {
	it.Goal.Pieces = slices.DeleteFunc(it.Goal.Pieces, func(p Piece) bool { return p.Task == "" })
	id, gen := it.ID, it.Gen
	it.Summary = "The Lead is looking at the goal's end."
	f.saveItem(it)
	f.mu.Unlock()
	reply, aborted, err := f.leadTurn(id, "report", prompt, nil, false)
	f.mu.Lock()
	if stoppedByHand(it) || f.moved(it, gen, "Lead answer (report)") || err != nil {
		return "", false, err
	}
	if aborted {
		f.park(it, LaneStopped, "")
		it.Summary = "Stopped during the Lead's turn. Press Continue to go on."
		f.saveItem(it)
		return "", false, nil
	}
	return reply, true, nil
}

// goalReport is the step report of a goal: the Lead judges once, and what
// must still be fixed becomes new pieces. Called with f.mu held; it releases
// it.
func (f *Factory) goalReport(it *Item) (bool, error) {
	defer f.mu.Unlock()
	if done, more := f.goalAnswer(it); done {
		return more, nil
	}
	g, r := it.Goal, it.Run
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s\n\nEvery piece of this goal is on the branch %s, which holds %s too.\n\nWhat the owner asked:\n\n%s\n\n", it.ID, it.Title, it.Branch, r.Base, strings.TrimSpace(r.Request))
	if r.Handover != "" {
		fmt.Fprintf(&b, "The last hand-over, from %s:\n\n%s\n\n", f.memberName(r.From), strings.TrimSpace(r.Handover))
	}
	for _, p := range g.Pieces {
		if p.Said {
			fmt.Fprintf(&b, "%s\n\n", p.What)
		}
	}
	who := "you"
	if f.reviewStage() != nil {
		who = "the review"
	}
	fmt.Fprintf(&b, "If %s found something that must be fixed, call goal_split now with small new pieces (keys not used before: %s)", who, strings.Join(pieceKeys(g), ", "))
	if g.Rounds < goalRounds {
		b.WriteString("; rig-roll builds them and checks again, so write no report then.")
	} else {
		b.WriteString(". There were two rounds of such pieces already, so the owner is asked before any more is built: write your report all the same, saying what is left.")
	}
	goOn, _, then := f.goalAfter(it)
	b.WriteString("\n\nOtherwise write a short report for the owner, under ten lines, in plain words: what was done, what was checked and how, and what is left or uncertain. " + then)
	if f.judged(it) {
		b.WriteString("\n\n## Then judge each criterion\n\n" + criteriaList(r.Criteria) + "\nAfter the report, one line for each criterion, by its number:\n\n1: met – <why>\n2: not met – <why>\n3: could not verify – <why>")
	}
	if d := droppedLine(it); d != "" {
		fmt.Fprintf(&b, "\n\n%s rig-roll adds that line to your report.", d)
	}
	changes := len(r.Changes)
	reply, ok, err := f.goalLeadTurn(it, b.String())
	if !ok {
		return false, err
	}
	it.Blocks = append(it.Blocks, Block{Who: f.def.Foreman, To: "you", Text: reply, At: now()})
	found := newPieces(g)
	if len(found) > 0 && g.Rounds < goalRounds {
		g.Rounds++
		f.release(it)
		return false, nil
	}
	if len(r.Changes) != changes && len(found) == 0 {
		f.saveItem(it)
		return true, nil // it judged the old criteria: the step runs again
	}
	if f.judged(it) && len(r.Changes) == changes {
		r.Criteria, _ = parseMarks(reply, r.Criteria)
		r.Judged = changes
	}
	it.Report, it.Summary = reply, firstLine(reply)
	if d := droppedLine(it); d != "" {
		it.Report += "\n\n" + d
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: d, At: now()})
	}
	if len(found) > 0 {
		f.goalCard(it, fmt.Sprintf("%s: after two rounds of fixes there is more to fix. %s", it.ID, goOn), "Still to fix: "+strings.Join(found, "; ")+".")
		return false, nil
	}
	f.advance(it, "merge", r.Stage)
	f.saveItem(it)
	return true, nil
}

// goalCard asks the owner how a goal's end goes on.
// Git cannot merge a clash, so then Yes is one more try.
func (f *Factory) goalCard(it *Item, question, why string) {
	_, yes, _ := f.goalAfter(it)
	if it.Goal.Clashed != nil {
		question = fmt.Sprintf("%s: %s still clashes with the goal's branch after fix pieces and the Lead's try. Try one more fix piece?", it.ID, it.Run.Base)
		yes = "Yes has a worker try once more to take " + it.Run.Base + " in."
	}
	f.raise(it, &Decision{Kind: "goal", Question: question, Evidence: []string{why, yes + " No stops the goal; its branch is kept.", "Other: your words become one more piece, and the goal is checked again."}})
}

// goalEvidence is what a goal's merge card says of an end that did not pass.
// Call with f.mu held.
func (f *Factory) goalEvidence(it *Item) (out []string) {
	if it.Goal == nil {
		return nil
	}
	if it.Report == "" {
		skipped := "No report: the goal's end did not pass, so it was skipped."
		if f.reviewStage() != nil {
			skipped = "Not reviewed and no report: the goal's end did not pass, so both were skipped."
		}
		out = []string{skipped}
	}
	if d := droppedLine(it); d != "" {
		out = append(out, d)
	}
	return out
}

// goalAnswer acts on an answered card of a goal's end. done says there was
// one; more is what the step returns. Call with f.mu held.
func (f *Factory) goalAnswer(it *Item) (done, more bool) {
	d := lastKind(it, "goal")
	if d == nil || d.Used || d.Withdrawn || d.Answer == "" {
		return false, false
	}
	d.Used = true
	it.Goal.Pieces = slices.DeleteFunc(it.Goal.Pieces, func(p Piece) bool { return p.Task == "" })
	switch d.Answer {
	case "yes":
		if files := it.Goal.Clashed; files != nil {
			f.addFix(it, goalProblem{clash: files}.words(it.Run.Base), files, false)
			f.saveItem(it)
			return true, false
		}
		f.advance(it, "merge", it.Run.Stage)
	case "no":
		f.park(it, LaneStopped, EndStopped)
		it.Summary = "You said No, so the goal stopped. Its branch " + it.Branch + " is kept."
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: it.Summary, At: now()})
	default:
		f.addFix(it, "The owner said: "+d.Text, nil, true)
		f.saveItem(it)
		return true, false
	}
	f.saveItem(it)
	return true, d.Answer == "yes"
}

// addFix files one fix piece and releases it. said marks words from a card,
// which the Lead reads again when it judges. Call with f.mu held.
func (f *Factory) addFix(it *Item, what string, clash []string, said bool) {
	g := it.Goal
	n := 1
	for slices.Contains(pieceKeys(g), fmt.Sprintf("fix%d", n)) {
		n++
	}
	p := Piece{Key: fmt.Sprintf("fix%d", n), Title: "Fix the end of " + it.ID, What: what, Done: "rig-roll's check of the goal passes.", Files: clash, Fix: true, Said: said}
	if said {
		p.Done = "What was asked for in these words is done."
	}
	if clash != nil {
		p.Title, p.Clash = "Fix the clash with "+it.Run.Base, true
		p.Done = it.Run.Base + " is merged in with both sides' intent kept."
	}
	g.Pieces = append(g.Pieces, p)
	f.release(it)
}

func pieceKeys(g *Goal) []string {
	var out []string
	for _, p := range g.Pieces {
		if p.Task != "" {
			out = append(out, p.Key)
		}
	}
	return out
}

// newPieces are the titles of the pieces filed and not yet tasks.
func newPieces(g *Goal) []string {
	var out []string
	for _, p := range g.Pieces {
		if p.Task == "" {
			out = append(out, p.Title)
		}
	}
	return out
}

// goalFilling says whether goal_split adds pieces to a released goal now.
func goalFilling(it *Item) bool {
	return it.Branch != "" && it.Run != nil && (it.Run.Step == "report" || it.Run.Step == "goalsync")
}

// freshBase is the owner's Yes on a goal's merge card: when their branch
// moved after the check, it is brought in and checked again first. When that
// is not clean the card is withdrawn and the end starts again. false means
// nothing is merged now. Called and returns with f.mu held.
func (f *Factory) freshBase(it *Item, d *Decision) bool {
	head, err := worktree.Head(f.Project, it.Run.Base)
	if err == nil && worktree.Contains(f.Project, it.Branch, head) {
		return true
	}
	f.setMerging(it, true)
	f.tellItem(it)
	id := it.ID
	f.mu.Unlock()
	p, stopped, err := f.checkGoal(id)
	f.mu.Lock()
	f.setMerging(it, false)
	switch {
	case stopped || f.isClosed():
		d.Used = false // it is done again
		return false
	case err == nil && !p.any():
		if f.st.Pause != nil { // the check may end during one (pause.go)
			d.Used = false
			it.Summary = pauseWait + " the merge runs after Resume."
			return false
		}
		return true
	}
	why := it.Run.Base + " moved, and it does not merge and check cleanly"
	d.Withdrawn, d.By, d.Text = true, "rig-roll", why
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "Not merged: " + why + ". The goal's end starts again.", At: now()})
	f.advance(it, "goalsync", "")
	return false
}

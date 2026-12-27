package factory

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"rigroll/internal/ofs"
)

// Acceptance: at the end of a run every criterion of the brief is judged.
// The Reviewer writes one line per criterion before its verdict. When all
// are met, the verdict is ready and the check did not fail, rig-roll records
// the marks itself. Otherwise the Lead judges them in its report turn, and
// accepts the task or sends it back to a stage it has been through.

// The marks of a criterion (Criterion.Mark).
const (
	markMet      = "met"
	markNotMet   = "not met"
	markUnproven = "could not verify"
)

// noMark is the reason on a criterion the judgement has no line for.
const noMark = "No line says whether it is met."

// sendBackLimit is how often the Lead may send one task back at the end.
const sendBackLimit = 2

// markForms are the three criterion lines as a prompt asks for them.
const markForms = "1: met – <why>\n2: not met – <why>\n3: could not verify – <why>"

var (
	// "2: not met – why", also bold, as a list item, or "Criterion 2: …".
	// After the mark comes the end of the line or a separator, so "met only
	// in part" is no readable mark.
	markLine = regexp.MustCompile("(?im)^[ \\t]*(?:[-*][ \\t]+)?[*_`]*(?:criterion[ \\t]+)?(\\d+)[*_`]*[ \\t]*[:.)][*_`]*[ \\t]*[*_`]*(met|not met|could not verify)[*_`.]*[ \\t]*(?:$|[–—:;(-]+[ \\t]*[*_]*[ \\t]*(.*)$)")

	acceptLine  = regexp.MustCompile("(?im)^[ \\t>*_`-]*VERDICT[*_`]*:(.*)$")
	acceptWords = regexp.MustCompile("(?i)^[ \\t*_`]*accept[ \\t*_`.]*$")
	backWords   = regexp.MustCompile("(?i)^[ \\t*_`]*back[ \\t*_`]+(?:to[ \\t]+)?<?([a-z0-9_.-]+?)>?[*_`]*[ \\t]*(?:[–—:,-]+[ \\t]*)?(?:criterion[ \\t]*)?#?(\\d+)\\b")
)

// parseMarks reads the criterion lines of a hand-over or a Lead's reply: a
// new slice with the marks for the criteria cs. A criterion with no line
// "could not verify"; the last line of a number counts. all says whether
// every one is met.
func parseMarks(text string, cs []Criterion) (marked []Criterion, all bool) {
	marked = make([]Criterion, len(cs))
	for i, c := range cs {
		marked[i] = Criterion{Text: c.Text, Mark: markUnproven, Why: noMark}
	}
	for _, m := range markLine.FindAllStringSubmatch(strings.ReplaceAll(text, "\r\n", "\n"), -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil || n < 1 || n > len(cs) {
			continue
		}
		marked[n-1].Mark = strings.ToLower(m[2])
		marked[n-1].Why = strings.Trim(m[3], " \t\r*_")
	}
	all = len(marked) > 0
	for _, c := range marked {
		all = all && c.Mark == markMet
	}
	return marked, all
}

// parseAcceptance reads the last VERDICT line of the Lead's reply: accept,
// or back with the stage and the criterion number. ok is false when that
// line cannot be read.
func parseAcceptance(text string) (stage string, n int, ok bool) {
	mm := acceptLine.FindAllStringSubmatch(strings.ReplaceAll(text, "\r\n", "\n"), -1)
	if len(mm) == 0 {
		return "", 0, false
	}
	last := mm[len(mm)-1][1]
	if acceptWords.MatchString(last) {
		return "", 0, true
	}
	if m := backWords.FindStringSubmatch(last); m != nil {
		n, err := strconv.Atoi(m[2])
		return strings.Trim(m[1], "-."), n, err == nil
	}
	return "", 0, false
}

// clearMarks forgets the marks: the work they judged has changed. It makes
// a new slice, since copies of the item share the old one. The caller holds
// f.mu.
func (r *Run) clearMarks() {
	r.Refused = ""
	cs := make([]Criterion, 0, len(r.Criteria))
	for _, c := range r.Criteria {
		cs = append(cs, Criterion{Text: c.Text})
	}
	r.Criteria = cs
}

// judged says whether the end of this run needs its criteria judged. The
// caller holds f.mu.
func (f *Factory) judged(it *Item) bool {
	return len(it.Run.Criteria) > 0 && !it.Run.Declined && f.leadLike()
}

// judgeAgain says whether the criteria changed since they were last judged,
// so a task at its merge goes back to the report (criteria.go). A research
// team's checker does not judge twice. The caller holds f.mu.
func (f *Factory) judgeAgain(it *Item) bool {
	return it.Run.Judged != len(it.Run.Changes) && !f.def.Report && f.judged(it)
}

// reviewMet gives the marks of the Reviewer's hand-over when the run ended
// at the review with "ready", every criterion met and no failed check: then
// there is nothing left for the Lead to judge. The caller holds f.mu.
func (f *Factory) reviewMet(it *Item) ([]Criterion, bool) {
	r, rs := it.Run, f.reviewStage()
	if rs == nil || r.Stage != rs.Name || r.Reviewed != len(r.Changes) || verdict(r.Handover) != "ready" || it.Check != nil && !it.Check.OK {
		return nil, false
	}
	return parseMarks(r.Handover, r.Criteria)
}

// backStages are the stages the Lead may send the task back to: those this
// run has been through. None once the limit is used, and none when only
// the Lead itself worked (Solo): it has no one to send it back to. The
// caller holds f.mu.
func (f *Factory) backStages(it *Item) []*ofs.Stage {
	if it.Run.SentBack >= sendBackLimit {
		return nil
	}
	var out []*ofs.Stage
	others := false
	for _, s := range f.def.Blueprint.Root.Stages {
		if it.Run.Visits[s.Name] > 0 {
			out = append(out, s)
			others = others || s.Worker != f.def.Foreman
		}
	}
	if !others {
		return nil
	}
	return out
}

// criteriaAsked asks a Reviewer for one line per criterion; not for the
// review of a conflict's resolution, which keeps the marks there are. The
// caller holds f.mu.
func (f *Factory) criteriaAsked(it *Item, s *ofs.Stage) string {
	if m := f.member(s.Worker); m == nil || m.Kind != "review" || it.Run.Conflict != nil || !f.judged(it) {
		return ""
	}
	if f.def.Report {
		return reportMarks(it.Run.Criteria)
	}
	return "## Judge each criterion\n\n" + criteriaList(it.Run.Criteria) + `
Right before your VERDICT line, write one line for each criterion above, by its number, in one of these forms:

` + markForms + `

Say met only for what you saw yourself. A criterion the builder can still meet and did not means VERDICT: changes needed.

`
}

func criteriaList(cs []Criterion) string {
	var b strings.Builder
	for i, c := range cs {
		fmt.Fprintf(&b, "%d. %s\n", i+1, c.Text)
	}
	return b.String()
}

// acceptPrompt is what the report prompt adds when the Lead judges the
// criteria. The caller holds f.mu.
func (f *Factory) acceptPrompt(it *Item) string {
	var b strings.Builder
	b.WriteString("\n\n## Then judge each criterion\n\nYou own \"done\". These are the task's criteria:\n\n" + criteriaList(it.Run.Criteria))
	if line := f.partLine(it); line != "" {
		b.WriteString("\n" + line + "\n")
	}
	b.WriteString("\nWhat to judge them from:\n")
	for _, p := range f.handoverFiles(it.ID) {
		b.WriteString("- hand-over: " + p + "\n")
	}
	if f.git {
		if c := it.Check; c != nil {
			status := "PASSED"
			if !c.OK {
				status = fmt.Sprintf("FAILED with exit code %d", c.Code)
			}
			fmt.Fprintf(&b, "- rig-roll's check on commit %s: `%s` %s; its output: %s\n", short(c.Commit), c.Command, status, filepath.Join(f.convDir(it.ID), "check.txt"))
			if c.Note != "" {
				b.WriteString("  " + c.Note + "\n")
			}
		} else if keptOnly(it) {
			b.WriteString("- rig-roll's check: not run at the end, as this task is not merged; judge what depends on it from the hand-overs\n")
		} else if it.Run.Unchecked {
			b.WriteString("- rig-roll's check: not run yet on this commit; it runs in Merging, before the merge card. Nothing merges without a passed check, so judge what depends on it as if it passes\n")
		} else {
			b.WriteString("- rig-roll's check: this team has no check command, so nothing was run\n")
		}
		b.WriteString("- the whole change: " + filepath.Join(f.convDir(it.ID), "diff.patch") + "\n")
	}
	b.WriteString("\nAfter the report, end with one line for each criterion, by its number, in one of these forms, and then one VERDICT line:\n\n" + markForms + "\nVERDICT: accept\n\n")
	stages := f.backStages(it)
	if len(stages) == 0 {
		why := f.noOneElse()
		if it.Run.SentBack >= sendBackLimit {
			why = sentBackAlready(it.Run.SentBack)
		}
		says := "The merge card names"
		if keptOnly(it) {
			says = "Your report names"
		}
		b.WriteString("This task cannot be sent back: " + why + ". " + says + " each criterion that is not met.")
		return b.String()
	}
	var names []string
	for _, s := range stages {
		names = append(names, fmt.Sprintf("%s (%s)", s.Name, f.memberName(s.Worker)))
	}
	fmt.Fprintf(&b, "To send the task back for a criterion that is not met, end with this line instead: VERDICT: back <stage> – <criterion number>. The stages it can go back to: %s. Name the one that owns the criterion; your line's <why> goes to its member. A task goes back at most %s; this one went back %d so far.", strings.Join(names, ", "), times(sendBackLimit), it.Run.SentBack)
	return b.String()
}

// accept acts on the Lead's reply to the acceptance turn: it records the
// marks, and reports whether it sent the task back; else the task goes on
// to the merge. Call with f.mu held.
func (f *Factory) accept(it *Item, reply string) bool {
	r := it.Run
	r.Refused, r.Judged = "", len(r.Changes)
	marks, _ := parseMarks(reply, r.Criteria)
	back, n, ok := parseAcceptance(reply)
	if !ok || back != "" && (n < 1 || n > len(marks)) {
		// It never blocks: the merge card says nothing was verified.
		for i := range marks {
			marks[i].Mark, marks[i].Why = markUnproven, f.named("The Lead's verdict could not be read.")
		}
		r.Criteria = marks
		return false
	}
	if back == "" {
		r.Criteria = marks
		return false
	}
	c := &marks[n-1]
	if c.Mark != markNotMet {
		if c.Mark == markMet || c.Why == "" || c.Why == noMark {
			c.Why = f.named("The Lead sent the task back for it.")
		}
		c.Mark = markNotMet
	}
	why := strings.TrimSuffix(c.Why, ".")
	if why == "" {
		why = c.Text
	}
	var to *ofs.Stage
	for _, s := range f.backStages(it) {
		if strings.EqualFold(s.Name, back) {
			to = s
		}
	}
	if to == nil {
		no := "the task has not been through that stage"
		switch {
		case r.SentBack >= sendBackLimit:
			no = sentBackAlready(r.SentBack)
		case len(f.backStages(it)) == 0:
			no = f.noOneElse()
			if f.alone() {
				no = f.memberName(f.def.Foreman) + " did all of the work itself"
			}
		}
		r.Criteria = marks
		r.Refused = fmt.Sprintf("Warning: %s wanted to send this back to %s because criterion %d was not met. rig-roll did not: %s.", f.named("the Lead"), back, n, no)
		it.tell(strings.TrimPrefix(r.Refused, "Warning: "))
		return false
	}
	r.SentBack++
	note := fmt.Sprintf("The Lead sent this back: criterion %d was not met: %s.", n, why)
	for i, o := range marks {
		if i != n-1 && o.Mark == markNotMet {
			note += fmt.Sprintf("\nCriterion %d was not met either: %s", i+1, o.Why)
		}
	}
	r.Notes = append(r.Notes, note)
	r.clearMarks()
	it.tell(fmt.Sprintf("Lead sent it back to %s (%s): criterion %d not met: %s.", f.memberName(to.Worker), to.Name, n, why))
	it.Summary = fmt.Sprintf("Sent back to %s: criterion %d was not met.", to.Name, n)
	f.goTo(it, to.Name)
	return true
}

// metCount says how many criteria are met, and whether any was judged.
func metCount(cs []Criterion) (met int, judged bool) {
	for _, c := range cs {
		judged = judged || c.Mark != ""
		if c.Mark == markMet {
			met++
		}
	}
	return met, judged
}

// criteriaEvidence is the merge card's line on the criteria, and the
// warning when a send-back was refused. Empty when nothing was judged.
func criteriaEvidence(r *Run) []string {
	met, judged := metCount(r.Criteria)
	if !judged {
		return nil
	}
	var missed, open []string
	for i, c := range r.Criteria {
		name := fmt.Sprintf("%d (%s)", i+1, ClipRunes(c.Text, 140))
		switch c.Mark {
		case markMet:
		case markNotMet:
			missed = append(missed, name)
		default:
			open = append(open, name)
		}
	}
	line := fmt.Sprintf("Met %d of %d.", met, len(r.Criteria))
	if len(missed) > 0 {
		line += " Not met: " + strings.Join(missed, ", ") + "."
	}
	if len(open) > 0 {
		line += " Could not verify: " + strings.Join(open, ", ") + "."
	}
	if r.SentBack > 0 {
		line += fmt.Sprintf(" Sent back %d.", r.SentBack)
	}
	ev := []string{line}
	if r.Refused != "" {
		ev = append(ev, r.Refused)
	}
	return ev
}

func sentBackAlready(n int) string { return "it was sent back " + times(n) + " already" }

package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The Lead can replace the criteria of a started task that has not ended
// (task_edit, T-300). The team's standing criteria stay, the marks go and are
// judged again, brief.md keeps the earlier lists, and members at work are told
// without their turn being stopped. Run.Changes counts the replacements: what
// was briefed, reviewed or judged before the newest one does not count.

// CriteriaChange is one replacement: when, why, and the list that went.
type CriteriaChange struct {
	At     string   `json:"at"`
	Reason string   `json:"reason"`
	Old    []string `json:"old"`
}

// criteriaAction names the approve card asked with auto mode off.
const criteriaAction = "task.criteria"

// criteriaArgs is the Lead's call, kept on the approve card.
type criteriaArgs struct {
	ID       string   `json:"id"`
	Criteria []string `json:"criteria"`
	Reason   string   `json:"reason"`
}

const (
	assumptionsHead = "## Assumptions (auto mode: the owner was not asked)"
	earlierHead     = "## Earlier criteria (replaced, do not judge by these)"
)

// editCriteria is task_edit's criteria: checked, then applied, or put to the
// owner first when auto mode is off.
func (f *Factory) editCriteria(id string, list []string, reason string) (string, error) {
	in := criteriaArgs{ID: taskID(id), Criteria: list, Reason: strings.TrimSpace(reason)}
	f.mu.Lock()
	it, next, err := f.checkCriteria(in)
	if err != nil || f.st.Config.Auto {
		defer f.mu.Unlock()
		if err != nil {
			return "", err
		}
		return f.applyCriteria(it, next, in.Reason), nil
	}
	ev := []string{"The task: " + it.ID + ", " + it.Title}
	for i, c := range it.Run.Criteria {
		ev = append(ev, fmt.Sprintf("Now %d: %s", i+1, c.Text))
	}
	for i, c := range next {
		ev = append(ev, fmt.Sprintf("New %d: %s", i+1, c))
	}
	f.mu.Unlock()
	args, _ := json.Marshal(in)
	return f.AskApproval(criteriaAction, "change what counts as done for "+in.ID, in.Reason, string(args), ev)
}

// approvedCriteria applies the change on the owner's Yes. The task may have
// moved on since the card was raised, so it is checked again.
func (f *Factory) approvedCriteria(args string) (string, error) {
	var in criteriaArgs
	if err := json.Unmarshal([]byte(args), &in); err != nil {
		return "", errors.New("The call could not be read again: " + err.Error())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	it, next, err := f.checkCriteria(in)
	if err != nil {
		return "", err
	}
	return f.applyCriteria(it, next, in.Reason), nil
}

// checkCriteria says why the change cannot be made, or gives the task and its
// whole new list, the standing criteria first. The caller holds f.mu.
func (f *Factory) checkCriteria(in criteriaArgs) (*Item, []string, error) {
	it := f.items[in.ID]
	switch {
	case in.Reason == "":
		return nil, nil, errors.New("Say why the criteria change (reason): the owner reads it in the task's chat.")
	case it == nil || it.Kind != "conversation":
		return nil, nil, f.noItem("task", in.ID)
	case it.State == "done" || it.Run == nil || it.Run.Step == "done" || it.Run.Paused == "closed":
		return nil, nil, fmt.Errorf("%s has ended, so what counts as done cannot change.", in.ID)
	case len(it.Run.Criteria) == 0:
		return nil, nil, fmt.Errorf("%s has no criteria yet: they are written when it starts. Until then you can change its request.", in.ID)
	case it.Merging:
		return nil, nil, fmt.Errorf("%s is being merged now, so its criteria cannot change.", in.ID)
	}
	if d := lastKind(it, "merge"); answered(d) && d.Answer != "yes" {
		return nil, nil, fmt.Errorf("The merge card of %s has just been answered, so its criteria cannot change now.", in.ID)
	}
	next := f.standingCriteria()
	standing := len(next)
	for _, c := range in.Criteria {
		if c = strings.Join(strings.Fields(c), " "); c != "" && !inList(next[:standing], c) {
			next = append(next, c)
		}
	}
	if n := len(next) - standing; n < 1 || n > MaxCriteria {
		return nil, nil, fmt.Errorf("Give 1 to %d new criteria. The team's standing ones stay by themselves.", MaxCriteria)
	}
	if slices.Equal(next, criteriaTexts(it.Run.Criteria)) {
		return nil, nil, fmt.Errorf("%s has these criteria already, so nothing changed.", in.ID)
	}
	return it, next, nil
}

func criteriaTexts(cs []Criterion) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Text
	}
	return out
}

// applyCriteria replaces the task's criteria with next. The caller holds f.mu
// and has checked the change.
func (f *Factory) applyCriteria(it *Item, next []string, reason string) string {
	r := it.Run
	old := criteriaTexts(r.Criteria)
	var nums []string
	for i := range max(len(old), len(next)) {
		if i >= len(old) || i >= len(next) || old[i] != next[i] {
			nums = append(nums, strconv.Itoa(i+1))
		}
	}
	which := "criterion " + nums[0]
	if n := len(nums); n > 1 {
		which = "criteria " + strings.Join(nums[:n-1], ", ") + " and " + nums[n-1]
	}
	assumptions := f.assumptions(it.ID)
	// New slices: copies of the item share the old ones.
	r.Changes = append(slices.Clip(r.Changes), CriteriaChange{At: now(), Reason: reason, Old: old})
	r.Criteria, r.Refused = nil, ""
	for _, t := range next {
		r.Criteria = append(r.Criteria, Criterion{Text: t})
	}
	f.writeBrief(it, assumptions)
	say := func(text string) {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
	}
	say(fmt.Sprintf("%s changed what counts as done (%s): %s.", f.named("The Lead"), which, strings.TrimRight(reason, ".")))
	out := fmt.Sprintf("Changed what counts as done for %s (%s). brief.md and every later stage use the new criteria.", it.ID, which)

	if s := it.Split; s != nil && !s.Filed && !s.One {
		// Its parts have criteria made from the old ones.
		c := *s
		c.One = true
		it.Split = &c
		if d := lastGate(it, partsGate); d != nil && !d.Used {
			d.Used, d.Withdrawn, d.By, d.Text = true, true, "rig-roll", "the criteria changed"
		}
		say("The criteria changed, so the plan is built as one task.")
		out += " The proposed split is off: it is built as one task."
	}

	if d := lastKind(it, "merge"); d != nil && !d.Used && !d.Withdrawn {
		// The card shows the old criteria, or a Yes was given on them.
		d.Used, d.Withdrawn, d.By, d.Text = true, true, "rig-roll", "what counts as done changed, so the task is judged again"
		out += " Its merge card is withdrawn; a new one follows the judging."
	}
	if r.Step == "merge" {
		r.Together, r.Solo = nil, ""
		if it.Check != nil && len(it.Check.Together) > 0 {
			it.Check = nil
		}
	}

	if r.Step == "work" {
		// For the stage's next turn: after a question or a cut.
		r.Notes = slices.DeleteFunc(slices.Clone(r.Notes), func(n string) bool { return strings.HasPrefix(n, criteriaNoteHead) })
		s := f.stageOf(r.Stage)
		m := (*Member)(nil)
		if s != nil {
			m = f.member(s.Worker)
		}
		r.Notes = append(r.Notes, criteriaNote(it, m != nil && m.Kind == "review"))
	}
	f.tellCriteria(it)

	f.derive(it)
	f.pruneLeadQueue() // the Lead's turn on a withdrawn card
	f.saveItem(it)
	f.saveState()
	f.wakeEngine()
	return out
}

// criteriaNoteHead begins the words that give a member the new criteria.
const criteriaNoteHead = "The criteria of this task were changed"

func criteriaNote(it *Item, reviews bool) string {
	n := len(it.Run.Changes)
	s := fmt.Sprintf("%s (criteria version %d): %s. What counts as done is now:\n%s\nWork to these, not to the earlier ones.",
		criteriaNoteHead, n, strings.TrimRight(it.Run.Changes[n-1].Reason, "."), criteriaList(it.Run.Criteria))
	if reviews {
		s += fmt.Sprintf(" You are reviewing: judge each of these by its number, one line each (\"1: met – <why>\", \"not met\" or \"could not verify\"), and add the line \"JUDGED: criteria version %d\" before your VERDICT line. A verdict without that line does not count.", n)
	}
	return s
}

// tellCriteria gives the new criteria to every member that holds the task, at
// its next tool call: no turn is stopped. The Lead too when it holds a stage
// there: the owner's Yes applies a change without it. The caller holds f.mu.
func (f *Factory) tellCriteria(it *Item) {
	for name, task := range f.busy {
		m := f.copyNamed(name)
		if task != it.ID || m == nil {
			continue
		}
		msg := criteriaNoteMark + " " + criteriaNote(it, m.Kind == "review") + " Go on with your stage."
		go func(n int) {
			for {
				f.mu.Lock()
				// A newer change tells for itself.
				over := f.isClosed() || f.busy[m.Copy] != it.ID || len(it.Run.Changes) != n
				f.mu.Unlock()
				if over || m.steerInCall(msg) {
					return
				}
				time.Sleep(100 * time.Millisecond)
			}
		}(len(it.Run.Changes))
	}
}

var judgedLine = regexp.MustCompile("(?im)^[ \\t>*_`-]*JUDGED[*_`]*:[ \\t*_`]*criteria version[ \\t]+(\\d+)\\b")

// staleVerdict says whether a review's words may answer criteria replaced
// since: its brief is from before the change, and it does not say it judged
// the newest ones.
func staleVerdict(r *Run, reply string) bool {
	n := len(r.Changes)
	if r.BriefCriteria == n {
		return false
	}
	for _, m := range judgedLine.FindAllStringSubmatch(reply, -1) {
		if m[1] == strconv.Itoa(n) {
			return false
		}
	}
	return true
}

// voidStale drops a review that may answer the old criteria: nothing of it is
// recorded, and the same visit of the stage runs once more with a new brief.
// The caller holds f.mu.
func (f *Factory) voidStale(it *Item, stage string, who string, notes []string) {
	r := it.Run
	r.Visits[stage]--
	r.Fresh = false
	r.noAsk()
	// The new brief has the criteria; a note on older ones would mislead.
	notes = slices.DeleteFunc(slices.Clone(notes), func(n string) bool { return strings.HasPrefix(n, criteriaNoteHead) })
	r.Notes = append(notes, r.Notes...)
	it.Summary = "What counts as done changed. The review starts again."
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("What counts as done changed while %s reviewed, and its verdict does not say it judged the new criteria, so that review does not count. It starts again.", f.memberName(who)), At: now()})
	f.saveItem(it)
}

// assumptions are the Lead's assumptions as brief.md has them, for a rewrite.
// The caller holds f.mu.
func (f *Factory) assumptions(id string) string {
	old, _ := os.ReadFile(f.briefPath(id))
	_, a, _ := strings.Cut(string(old), "\n"+assumptionsHead+"\n")
	a, _, _ = strings.Cut(a, "\n"+earlierHead+"\n")
	return a
}

// changeDay is when a change was made, in plain words.
func changeDay(at string) string {
	if t, ok := parseAt(at); ok {
		return t.Local().Format("Jan 2 at 15:04")
	}
	return at
}

// earlierCriteria is the last section of brief.md: the lists that were
// replaced, set apart so that nobody takes them for the ones that count.
func (f *Factory) earlierCriteria(it *Item) string {
	if len(it.Run.Changes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n" + earlierHead + "\n")
	for _, c := range it.Run.Changes {
		fmt.Fprintf(&b, "\nUntil %s, when %s changed them: %s\n\n", changeDay(c.At), f.named("the Lead"), c.Reason)
		for i, t := range c.Old {
			fmt.Fprintf(&b, "- earlier %d: %s\n", i+1, t)
		}
	}
	return b.String()
}

// changedLine tells a stage brief that the criteria are not the first ones.
func (f *Factory) changedLine(it *Item) string {
	n := len(it.Run.Changes)
	if n == 0 {
		return ""
	}
	c := it.Run.Changes[n-1]
	return fmt.Sprintf("%s changed these criteria on %s: %s. The earlier ones, at the end of the file, no longer count.\n\n", f.named("The Lead"), changeDay(c.At), strings.TrimRight(c.Reason, "."))
}

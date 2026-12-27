package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"rigroll/internal/store"
)

// The brief: the Lead owns "done". When a task starts it writes 1 to 5
// acceptance criteria, in the size turn or, when there is none, in a turn
// of its own. They are kept in Run.Criteria and in the task's brief.md,
// which every stage is pointed at.

// Criterion is one thing the result must meet. Mark and Why are the Lead's
// judgement at the end (met, not met, could not verify) and stay empty
// until then.
type Criterion struct {
	Text string `json:"text"`
	Mark string `json:"mark,omitempty"`
	Why  string `json:"why,omitempty"`
}

// MaxCriteria is the most criteria the Lead may set for a task.
const MaxCriteria = 5

// briefMark starts the brief turn's prompt; the size prompt never has it.
const briefMark = "Write the brief for this task."

// leadLike says whether the team has a Lead that works Lead turns. The
// caller holds f.mu.
func (f *Factory) leadLike() bool {
	return f.def.Foreman != "" && f.member(f.def.Foreman) != nil
}

// briefAsked says whether a new task gets a brief turn of its own: a team
// with a Lead whose tasks get no size turn. The caller holds f.mu.
func (f *Factory) briefAsked() bool {
	return !f.def.Report && f.leadLike() && !f.sizeAsked()
}

// criteriaAsk is the part of the size and brief prompts that asks for the
// criteria. The caller holds f.mu.
func (f *Factory) criteriaAsk() string {
	s := fmt.Sprintf("You own \"done\" for this task. Write 1 to %d numbered acceptance criteria, each one a thing someone can check in the result. Fewer is better for small work.", MaxCriteria)
	if f.st.Config.Auto {
		s += " Auto mode is on, so the owner is not asked: before the criteria, state in a line or two the assumptions you made about what the owner wants."
	}
	return s
}

func (f *Factory) briefPrompt(it *Item) string {
	return fmt.Sprintf(`# %s: %s

%s A new task starts. The owner asked:

%s

%s

%s

%sEnd with exactly these lines:

CRITERIA:
1. <criterion>
2. <criterion>
TITLE: <title>`,
		it.ID, it.Title, briefMark, strings.TrimSpace(it.Run.Request)+f.sinceAsk(it), f.criteriaAsk(), nothingAsk(it), titleAsk(it.Title))
}

// askLeadBrief asks the Lead for a task's criteria when no size turn is
// asked.
func (f *Factory) askLeadBrief(task, prompt string, images []Image) (string, error) {
	text, _, err := f.leadTurn(task, "brief", prompt, images, false)
	return text, err
}

var (
	criteriaHead = regexp.MustCompile(`(?im)^[\s*#_]*CRITERIA[*_]*:`)
	criterionRow = regexp.MustCompile(`^\s*(?:\d+[.)]|[-*])\s+(.+)$`)
	sizeRow      = regexp.MustCompile(`(?i)^[\s*_]*SIZE[*_]*:`)
)

// parseCriteria reads the last CRITERIA: block of a Lead's reply: numbered
// lines up to a SIZE: line, a blank line or anything else, at most
// MaxCriteria. A reply without the block has none. before is the text
// ahead of the block.
func parseCriteria(text string) (criteria []string, before string) {
	all := criteriaHead.FindAllStringIndex(text, -1)
	if len(all) == 0 {
		return nil, ""
	}
	at := all[len(all)-1]
	before = strings.TrimSpace(text[:at[0]])
	rest := text[at[1]:]
	for _, line := range strings.Split(strings.ReplaceAll(rest, "\r\n", "\n"), "\n") {
		if sizeRow.MatchString(line) {
			break
		}
		if strings.TrimSpace(line) == "" {
			if len(criteria) > 0 {
				break
			}
			continue
		}
		m := criterionRow.FindStringSubmatch(line)
		if m == nil {
			if len(criteria) > 0 {
				break
			}
			continue // text on the heading's own line, or a stray word
		}
		c := strings.TrimSpace(strings.Trim(strings.TrimSpace(m[1]), "*_"))
		if c == "" {
			continue
		}
		criteria = append(criteria, c)
		if len(criteria) == MaxCriteria {
			break
		}
	}
	return criteria, before
}

// standingCriteria are the "- Always:" lines of the Lead's "When the work
// counts as done" section: the team's own criteria for every task. The
// caller holds f.mu.
func (f *Factory) standingCriteria() []string {
	w := f.def.Workers[f.def.Foreman]
	if w == nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(ParseSections(w.Prompt)["done"], "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "- Always:"); ok && strings.TrimSpace(rest) != "" {
			out = append(out, strings.TrimSpace(rest))
		}
	}
	return out
}

// setBrief keeps the criteria from the Lead's reply, after the team's
// standing ones, and writes brief.md. The caller holds f.mu.
func (f *Factory) setBrief(it *Item, reply string) {
	parsed, before := parseCriteria(reply)
	if own := partCriteria(it); own != nil {
		parsed = own // the task builds one part of its plan (parts.go)
	}
	if len(it.Run.Changes) == 0 { // else the Lead's newer list stays (criteria.go)
		var cs []Criterion
		for _, t := range append(f.standingCriteria(), parsed...) {
			cs = append(cs, Criterion{Text: t})
		}
		it.Run.Criteria = cs
	}
	assumptions := ""
	if f.st.Config.Auto {
		assumptions = before
	}
	f.writeBrief(it, assumptions)
}

func (f *Factory) briefPath(id string) string { return filepath.Join(f.convDir(id), "brief.md") }

// writeBrief writes the task's brief.md: the request, the criteria and, in
// auto mode, the Lead's assumptions. The caller holds f.mu.
func (f *Factory) writeBrief(it *Item, assumptions string) {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s, the brief\n\n## What the owner asked\n\n%s\n\n", it.ID, it.Title, strings.TrimSpace(it.Run.Request))
	if line := f.partLine(it); line != "" {
		b.WriteString(line + "\n\n")
	}
	b.WriteString("## What counts as done\n\n")
	if len(it.Run.Criteria) == 0 {
		b.WriteString(f.named("The Lead set no criteria. Work to the request above.\n"))
	}
	for i, c := range it.Run.Criteria {
		fmt.Fprintf(&b, "%d. %s\n", i+1, c.Text)
	}
	if a := strings.TrimSpace(assumptions); a != "" {
		fmt.Fprintf(&b, "\n%s\n\n%s\n", assumptionsHead, a)
	}
	b.WriteString(f.earlierCriteria(it))
	if err := store.WriteFile(f.briefPath(it.ID), []byte(b.String())); err != nil {
		f.notWritten(it, f.briefPath(it.ID), err)
	}
}

// briefLine is the first part of every stage brief once the task has a
// brief. The caller holds f.mu.
func (f *Factory) briefLine(it *Item) string {
	p := f.briefPath(it.ID)
	if _, err := os.Stat(p); err != nil && len(it.Run.Criteria) == 0 {
		return ""
	}
	return fmt.Sprintf("## What counts as done: %s\n\n%sWork to these criteria and say in your hand-over, by number, which you met.\n\n", p, f.changedLine(it))
}

// leadBlock is the fixed text rig-roll puts before the Lead's own prompt.
// It is not part of worker.md, so editing the prompt cannot remove it.
var leadBlock = `## Your role as Lead

You own "done" for every task of this team. When a task starts, rig-roll asks you for its acceptance criteria: 1 to ` + strconv.Itoa(MaxCriteria) + ` numbered things someone can check in the result. They are kept in the task's brief.md, which every member works to. Always end that turn with the CRITERIA: block exactly as asked, one numbered line each; rig-roll reads it. The one exception: when the turn offers NOTHING TO DO and that is your answer, end with that line instead, with no CRITERIA: block.

At the end of a task each criterion is judged. When the Reviewer did not find every one met, or no one reviewed the task, rig-roll asks you: judge each from the hand-overs, the check and the diff, and end with one line per criterion and a VERDICT line exactly as asked. Accept the task, or send it back to a stage and name the criterion it missed.

When the owner or a schedule asks to find the slop or to clean up the project or a part of it, or names only such a part ("only the tests", "only what changed this month"), start a clean-up of it at once as a task, with no question back, as clean-up.md in your slop-check skill says.

`

package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"rigroll/internal/ofs"
	"rigroll/internal/store"
)

// implementStage is the first stage worked by a member with the role
// implement, or nil. The caller holds f.mu.
func (f *Factory) implementStage() *ofs.Stage { return f.stageOfKind("implement") }

// stageOfKind is the first stage worked by a member with this role, or nil.
// The caller holds f.mu.
func (f *Factory) stageOfKind(kind string) *ofs.Stage {
	for _, s := range f.def.Blueprint.Root.Stages {
		if m := f.member(s.Worker); m != nil && m.Kind == kind {
			return s
		}
	}
	return nil
}

// sizeAsked says whether the Lead is asked for a size when a conversation
// starts. The caller holds f.mu.
func (f *Factory) sizeAsked() bool {
	return !f.def.Report && !f.st.Config.NoRoute && len(f.def.Blueprint.Root.Stages) > 1 && f.implementStage() != nil
}

func (f *Factory) sizePrompt(it *Item) string {
	st := f.implementStage()
	return fmt.Sprintf(`# %s: %s

A new task starts. The owner asked:

%s

Is this small? Small means one clear change in a place that is easy to find, that %s can make and test alone in one go, with nothing to decide first: a typo, a renamed label, a missing check, a one-function fix. Anything that needs a plan, touches several parts, or leaves something to decide is normal. A task that changes how a page looks is normal, never small, so a Reviewer sees it.

Small work goes straight to %s (stage %s), then rig-roll's check and the merge card, with no plan and no review. Normal work runs the whole blueprint.

When in doubt, it is normal. Answer in one or two sentences.

%s

%s

%sEnd with exactly these lines:

CRITERIA:
1. <criterion>
2. <criterion>
SIZE: small or SIZE: normal
TITLE: <title>`,
		it.ID, it.Title, strings.TrimSpace(it.Run.Request)+f.sinceAsk(it)+f.keptNeeds(it), f.memberName(st.Worker), f.memberName(st.Worker), st.Name, f.criteriaAsk(), nothingAsk(it), titleAsk(it.Title))
}

var sizeLine = regexp.MustCompile(`(?i)SIZE:\s*\**\s*(small|normal)`)

// askLeadSize asks the Lead for the size of a new conversation. Anything
// but a clear "small" is normal. The reply is returned too, for its
// criteria.
func (f *Factory) askLeadSize(task, prompt string, images []image) (string, string, error) {
	text, _, err := f.leadTurn(task, "size", prompt, images, false)
	if err != nil {
		return "", "", err
	}
	all := sizeLine.FindAllStringSubmatch(text, -1)
	if len(all) > 0 && strings.EqualFold(all[len(all)-1][1], "small") {
		return "small", text, nil
	}
	return "normal", text, nil
}

// keepHandover writes a stage's hand-over to the conversation's folder, for
// the members after it. The caller holds f.mu.
func (f *Factory) keepHandover(it *Item, stage, member, text string) {
	path := filepath.Join(f.convDir(it.ID), fmt.Sprintf("%02d-%s.md", len(it.Run.Log), stage))
	if err := store.WriteFile(path, []byte(fmt.Sprintf("# %s, %s: hand-over from %s\n\n%s\n", it.ID, stage, f.memberName(member), strings.TrimSpace(text)))); err != nil {
		f.notWritten(it, path, err)
	}
}

// handoverFiles lists the hand-overs kept for a conversation, oldest first.
func (f *Factory) handoverFiles(id string) []string {
	m, _ := filepath.Glob(filepath.Join(f.convDir(id), "[0-9][0-9]-*.md"))
	sort.Strings(m)
	return m
}

// qualityBrief is what a stage brief adds from 8.6: the earlier hand-overs
// as files, who to ask, and for a reviewer the check and the diff. The
// caller holds f.mu.
func (f *Factory) qualityBrief(it *Item, s *ofs.Stage, who string) string {
	var b strings.Builder
	b.WriteString(f.briefLine(it))
	if line := f.partLine(it); line != "" {
		b.WriteString(line + "\n\n")
	}
	b.WriteString(f.partsAsk(it, s))
	files := f.handoverFiles(it.ID)
	if len(files) > 0 {
		b.WriteString("## Every hand-over so far, as files\n\n")
		for _, p := range files {
			b.WriteString("- " + p + "\n")
		}
		if f.def.Report {
			b.WriteString("\nRead any of them you need. The one above is the last of them.")
		} else {
			b.WriteString("\nRead the first one, the plan, in full before you start, and any other you need. The one above is the last of them.")
		}
		if f.opt.TeamTools && it.Run.From != "" && it.Run.From != who && !f.alone() {
			fmt.Fprintf(&b, " If something in it is unclear, ask %s (worker %s) with message_member instead of guessing.", f.memberName(it.Run.From), it.Run.From)
		}
		b.WriteString("\n\n")
	}
	if m := f.member(s.Worker); m != nil && m.Kind == "review" && f.git {
		if c := it.Run.Conflict; c != nil && c.Phase == "review" {
			b.WriteString(f.conflictReview(it))
		}
		b.WriteString("## rig-roll's check and the full diff\n\n")
		if it.Run.BriefPending {
			held := "A check that still waits for its turn when you answer is dropped: on \"ready\" the task goes on and is checked before its merge, on \"changes needed\" it goes back at once. A running check is waited for."
			if !f.checkedAtMerge(it) {
				held = "A \"ready\" verdict is held until the check has ended. On \"changes needed\", a check that still waits for its turn is dropped and the task goes back at once; a running one is waited for."
			}
			fmt.Fprintf(&b, "The check is not done yet: rig-roll runs `%s` on commit %s of this branch while you review. %s If the check fails, rig-roll stops your turn and gives you the review again with the result. Do not run the whole suite yourself, and judge what depends on the check as if it passes.\n", f.st.Config.Check, short(it.Run.ReviewCommit), held)
		} else if c := it.Check; c != nil {
			status := "PASSED"
			if !c.OK {
				status = fmt.Sprintf("FAILED with exit code %d", c.Code)
			}
			fmt.Fprintf(&b, "rig-roll ran the project's check itself on commit %s of this branch: `%s` %s. Its output is in %s.\n", short(c.Commit), c.Command, status, filepath.Join(f.convDir(it.ID), "check.txt"))
			if c.Note != "" {
				b.WriteString(c.Note + "\n")
			}
		} else {
			b.WriteString("This factory has no check command, so rig-roll ran nothing. Say so in your report if the change needs tests run.\n")
		}
		diff := filepath.Join(f.convDir(it.ID), "diff.patch")
		if st, err := os.Stat(diff); err == nil && st.Size() == 0 {
			b.WriteString("The branch has no changes against the branch it merges into: there is nothing new to review. Say so plainly, and end with the line VERDICT: ready only if nothing was asked to change.\n\n")
		} else {
			fmt.Fprintf(&b, "The branch's whole change against where it started is in %s. Read all of it.\n\n", diff)
		}
		b.WriteString(f.reviewShots(it))
		b.WriteString("Judge the diff and the check, not the builder's account of them. End your hand-over with one line that stands alone, with nothing else on it: VERDICT: ready, or VERDICT: changes needed. With any other words on that line the verdict does not count; put them above it.\n\n")
	}
	b.WriteString(f.flakyBack(it, s))
	b.WriteString(f.criteriaAsked(it, s))
	return b.String()
}

func short(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

package factory

// Work that came in over a link and needs nothing from this team (design
// 8.3): the Lead says so at its first turn and the task ends there. Also
// what a task's report loses before a link passes it on.

import (
	"regexp"
	"strings"
	"unicode"

	"rigroll/internal/worktree"
)

var (
	nothingLine = regexp.MustCompile("(?i)^[ \\t>*_`-]*NOTHING TO DO[*_`]*:(.*)$")

	// A report's lines on the criteria, beside the marks (markLine): a
	// "Criteria" heading or summary, not a sentence that starts with the word.
	criteriaSaid = regexp.MustCompile("(?i)^[ \\t>#*_-]*(?:(?:acceptance[ \\t]+)?criteri(?:a|on)[ \\t]*(?:\\d|all\\b|met\\b|judge?ment\\b|\\((?:all|met|\\d)|[:*_–—-]|$)|all[ \\t]+(?:\\w+[ \\t]+)?criteria[ \\t]+(?:are[ \\t]+)?met\\b)")
	mergeReady   = regexp.MustCompile(`(?i)(\bnot[ \t]+)?\bready[ \t]+(?:for[ \t]+(?:the[ \t]+)?|to[ \t]+(?:be[ \t]+)?)merg(?:ed|ing|e)\b`)
	blankRun     = regexp.MustCompile(`\n{3,}`)
)

// nothingOffered says whether the Lead may answer that there is nothing to
// do: the work came in over a link and no stage has been worked on it.
func nothingOffered(it *Item) bool { return it.Origin != nil && len(it.Run.Log) == 0 }

// nothingAsk is the part of the size and brief prompts that offers that
// answer, or "".
func nothingAsk(it *Item) string {
	if !nothingOffered(it) {
		return ""
	}
	return `This task came in over a link from another team. If there is nothing for your team to do about their work, for example because the owner's instruction does not apply to it, write no CRITERIA, SIZE or TITLE. Say why in one line, as the last line of your answer:

NOTHING TO DO: <reason>

rig-roll then ends the task and no member starts. When in doubt, take the task and answer as below.

`
}

// parseNothing gives the reason of a Lead's "nothing to do", or "" when the
// reply is not clearly that: work is never dropped by accident.
func parseNothing(reply string) string {
	if criteriaHead.MatchString(reply) {
		return ""
	}
	why := ""
	for _, line := range strings.Split(reply, "\n") {
		line = strings.TrimSpace(line)
		switch m := nothingLine.FindStringSubmatch(line); {
		case sizeRow.MatchString(line):
			return ""
		case m != nil:
			why = strings.Trim(m[1], " \t*_`")
		case line != "" && !titleRow.MatchString(line):
			why = "" // it was not the last line
		}
	}
	if strings.IndexFunc(why, unicode.IsLetter) < 0 || why == "<reason>" {
		return ""
	}
	return clipRunes(why, 300)
}

// endNothing ends a task as done with nothing to do. No member has worked on
// it, so its folder goes, and its branch too while it holds no commit. Call
// with f.mu held.
func (f *Factory) endNothing(it *Item, why string) {
	r := it.Run
	r.Nothing = why
	line := "Nothing to do: " + why
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: line, At: now()})
	how := ""
	if f.git {
		how = EndNothingBuilt
	}
	f.finish(it, how)
	it.Summary = line
	f.dropWork(it)
	if f.git && it.Branch != "" && worktree.DeleteUnmerged(f.Project, it.Branch, r.BaseCommit) == nil {
		it.Branch, it.Work = "", ""
	}
	f.saveItem(it)
}

// forOthers is a task's report as another team gets it: without the lines
// meant for rig-roll, and merged work is not called ready for merge.
func forOthers(report string, criteria, merged bool) string {
	var keep []string
	for _, line := range strings.Split(strings.ReplaceAll(report, "\r\n", "\n"), "\n") {
		if acceptLine.MatchString(line) || criteria && (markLine.MatchString(line) || criteriaSaid.MatchString(line)) {
			continue
		}
		if merged {
			line = mergeReady.ReplaceAllStringFunc(line, func(s string) string {
				if mergeReady.FindStringSubmatch(s)[1] != "" {
					return s // "not ready" stays as said
				}
				return "merged"
			})
		}
		keep = append(keep, line)
	}
	return strings.TrimSpace(blankRun.ReplaceAllString(strings.Join(keep, "\n"), "\n\n"))
}

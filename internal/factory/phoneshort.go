package factory

// What the owner reads on their phone (docs/design.md 8.11): the two lines a
// report gives for a task's end, and how a turn that started there answers.

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// shortAsk asks a report for the two lines the phone shows first, and
// stageShortAsk a hand-over that rig-roll may write its report from.
const (
	shortAsk      = ` Start it with a line "In short: " and one sentence that says what is different now, or why it did not work. Then, only when the owner must do something, a line "You need to: " and what that is; leave out the merge, which rig-roll asks about itself.`
	stageShortAsk = "The owner reads a few lines of the end on their phone, so start your hand-over with a line \"In short: \" and one sentence that says what is different now, or why it did not work. Add a line \"You need to: \" only when the owner must do something; leave out the merge.\n\n"
)

// phoneAsk is added to a turn that started from the phone.
const phoneAsk = "The owner wrote this on their phone and reads your answer there. Put the answer first, in at most about 600 characters, one idea to a line, with no tables and no paths or codes they do not need. When there is more, offer it in a line, and give the long version when they ask for it."

func shortLabel(label string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)^\s*(?:(?:[-+*>]|#{1,6}|\d+[.)])\s+)?[*_]*` + label + `[*_]*\s*:(.*)$`)
}

var (
	inShortLine = shortLabel("In short")
	needLine    = shortLabel("You need to")
	noNeed      = regexp.MustCompile(`(?i)^(nothing|none|no action|n/a)( (else|more|for now))?\s*([.!(].*)?$`)
	// mergeOnly is a need that a task's end has answered.
	mergeOnly = regexp.MustCompile(`(?i)^(please )?((answer|approve|accept|say yes (on|to)|decide (on|about|whether to)|say whether to) )?(the )?merge( card| it| this| the (branch|change|changes|work))?( into \S+| in rig-roll| if you want it)?[.!]?$`)
	// summaryNeed is a sentence of a task's summary that says what to do.
	summaryNeed = regexp.MustCompile(`^To sign in\b|^Fix\b|^(Then )?Press (Continue|Reopen)\b|\bpress (Continue|Reopen)\b`)
	sentenceGap = regexp.MustCompile(`[.!?]["')]*\s+`)
	listMark    = regexp.MustCompile(`^(?:[-+*]|\d+[.)])\s+`)
)

// labelled is what stands after a label, without the bold around the line.
func labelled(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "**"))
	if strings.Count(s, "**")%2 == 1 {
		s = strings.TrimSpace(strings.TrimSuffix(s, "**"))
	}
	return s
}

// labelAt reads what stands after the label of lines[i], or under it on a
// line or a list, and gives the last line it used.
func labelAt(lines []string, i int, after string) (string, int) {
	if v := labelled(after); v != "" {
		return v, i
	}
	var list []string
	for ; i+1 < len(lines); i++ {
		next := strings.TrimSpace(lines[i+1])
		mark := listMark.FindString(next)
		if mark == "" {
			if next != "" && list == nil {
				return labelled(next), i + 1
			}
			break
		}
		list = append(list, sentence(labelled(next[len(mark):])))
	}
	return strings.Join(list, " "), i
}

// splitShort takes the two lines out of a report: the sentence, what the
// owner must do ("" for nothing) and the rest.
func splitShort(report string) (said, need, rest string) {
	lines := strings.Split(strings.ReplaceAll(report, "\r\n", "\n"), "\n")
	var keep []string
	for i := 0; i < len(lines); i++ {
		into, m := &said, inShortLine.FindStringSubmatch(lines[i])
		if m == nil {
			into, m = &need, needLine.FindStringSubmatch(lines[i])
		}
		if m == nil {
			keep = append(keep, lines[i])
			continue
		}
		var v string
		v, i = labelAt(lines, i, m[1])
		if *into == "" {
			*into = v
		}
	}
	if noNeed.MatchString(need) {
		need = ""
	}
	return said, need, strings.TrimSpace(blankRun.ReplaceAllString(strings.Join(keep, "\n"), "\n\n"))
}

// dropNeed is a report without what the owner must do: it is not for another
// team to read.
func dropNeed(report string) string {
	lines := strings.Split(report, "\n")
	var keep []string
	for i := 0; i < len(lines); i++ {
		if m := needLine.FindStringSubmatch(lines[i]); m != nil {
			_, i = labelAt(lines, i, m[1])
			continue
		}
		keep = append(keep, lines[i])
	}
	return strings.Join(keep, "\n")
}

// summaryLine is a report's first line as a task's summary.
func summaryLine(report string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(report), "\n")
	if m := inShortLine.FindStringSubmatch(first); m != nil && labelled(m[1]) != "" {
		return ClipRunes(labelled(m[1]), 140)
	}
	return firstLine(report)
}

// sentences are the sentences of a line: a sign before a small letter, as in
// "e.g. this", ends none.
func sentences(s string) (out []string) {
	from := 0
	for _, m := range sentenceGap.FindAllStringIndex(s, -1) {
		if r, _ := utf8.DecodeRuneInString(s[m[1]:]); !unicode.IsLower(r) || strings.HasPrefix(s[m[1]:], "rig-roll") {
			out = append(out, strings.TrimSpace(s[from:m[1]]))
			from = m[1]
		}
	}
	if from < len(s) {
		out = append(out, s[from:])
	}
	return out
}

// fromSummary reads the summary of a task that did not end done: why, what
// to do, and whether it says more than that.
func fromSummary(summary string) (said, need string, more bool) {
	var needs []string
	for _, s := range sentences(strings.TrimPrefix(oneLine(summary), "Stopped: ")) {
		switch {
		case summaryNeed.MatchString(s):
			needs = append(needs, s)
		case said == "":
			said = sentence(s)
			if !strings.HasPrefix(said, "rig-roll") {
				said = CapitalFirst(said)
			}
		default:
			more = true
		}
	}
	// It follows "You need to:".
	need = strings.TrimPrefix(strings.TrimPrefix(strings.Join(needs, " "), "Then "), "To ")
	if r := []rune(need); len(r) > 1 && unicode.IsLower(r[1]) {
		r[0] = unicode.ToLower(r[0])
		need = string(r)
	}
	return said, need, more
}

// phoneShort fills what the phone shows of a task's end without a tap: the
// sentence and what the owner must do. Call with f.mu held.
func (f *Factory) phoneShort(n *PhoneNews, it *Item) {
	n.Merged = it.Ended == EndMerged || it.MergeCommit != ""
	switch n.How {
	case "failed", "stopped", "closed":
		var more bool
		n.Sentence, n.Need, more = fromSummary(it.Summary)
		if n.How == "failed" && n.Need == "" {
			n.Need = "look at the task in rig-roll."
		}
		if !more {
			n.Report = ""
		}
	default:
		report := n.Report
		if f.def.Report && it.Run != nil && it.Run.Work != "" {
			report = it.Run.Work // the result is the report
		}
		n.Sentence, n.Need, n.Report = splitShort(report)
		if mergeOnly.MatchString(n.Need) {
			n.Need = ""
		}
	}
	for _, c := range f.openCards() {
		if c.d.To != "" || c.d.Kind == "merge" && c.item.Checking {
			continue
		}
		if x := f.conversationOf(c.item.ID); x != nil && x.ID == it.ID {
			n.Need = strings.TrimSpace(sentence(n.Need) + " Answer its card.")
			if n.Need == "Answer its card." {
				n.Need = "answer its card."
			}
			return
		}
	}
}

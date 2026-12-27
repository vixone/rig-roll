package chat

// A task's end on the phone (docs/design.md 8.11): a few lines that show at
// once, and the whole report behind a tap.

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var endHeads = map[string]string{
	"done":              "Done",
	"done (not merged)": "Done and not merged",
	"closed":            "Closed",
	"failed":            "Failed",
	"stopped":           "Stopped",
}

const (
	sentenceMost = 1000 // of the sentence and of what to do
	startMost    = 300  // of the start shown of a report without a sentence
	restOnPage   = "The rest is on the page."
)

// endText is the one message of a task's end, of at most most units.
func endText(n News, most int) Text {
	head := endHeads[n.How]
	if n.How == "done" && n.Merged {
		head = "Done and merged"
	}
	said := firstSaid(n.Sentence, n.Report)
	t := join(marked(n.TeamName+" · "+head, Bold), plain("\n"+strings.TrimSpace(n.Task)))
	if said.Text != "" {
		t = join(t, plain("\n\n"), said)
	}
	if n.Need != "" {
		t = join(t, plain("\n\nYou need to: "), clip(formatted(n.Need), sentenceMost))
	}
	d := formatted(n.Report)
	if d.Text == "" || d.Text == said.Text {
		return t
	}
	if room := most - units(t.Text) - 2; units(d.Text) > room {
		cut := upToSentence(d, room-units("\n"+restOnPage))
		if cut.Text != "" {
			cut = join(cut, plain("\n"))
		}
		d = join(cut, plain(restOnPage))
	}
	d.Marks = append(d.Marks, Mark{0, len(d.Text), Details})
	return join(t, plain("\n\n"), d)
}

// firstSaid is what shows first of a task's end: the report's sentence, else
// its start.
func firstSaid(sentence, report string) Text {
	if sentence == "" {
		return startOf(report)
	}
	return clip(formatted(sentence), sentenceMost)
}

// EndWords is the plain text the phone shows first of a task's end, and what
// the owner must do: the page's news says the same.
func EndWords(sentence, report, need string) (said, needed string) {
	return firstSaid(sentence, report).Text, clip(formatted(need), sentenceMost).Text
}

// startOf is the start of a report that has no sentence of its own for the
// phone: its first sentences, without headings and titles.
func startOf(report string) Text {
	var keep []string
	for _, line := range strings.Split(strings.TrimSpace(report), "\n") {
		if s := strings.TrimSpace(line); heading.MatchString(line) ||
			// A title: all bold and no sentence.
			len(s) > 4 && strings.HasPrefix(s, "**") && strings.HasSuffix(s, "**") && !strings.ContainsRune(".!?", rune(s[len(s)-3])) {
			continue
		}
		keep = append(keep, line)
	}
	t := formatted(strings.Join(keep, "\n"))
	if s := upToSentence(t, startMost); s.Text != "" {
		return s
	}
	return upToSentence(t, sentenceMost) // a first sentence that is long
}

// sentenceEnd is a place a text may be cut: after a sentence, or before a
// blank line or the next line of a list.
var sentenceEnd = regexp.MustCompile(`[.!?]["')\]”’]*(\s+|$)|\n[ \t]*\n|\n[ \t]*(?:[-*+]|\d+[.)])[ \t]`)

// upToSentence is the start of t, of at most n units, that ends with a
// sentence: empty when the first one is longer.
func upToSentence(t Text, n int) Text {
	if units(t.Text) <= n {
		return t
	}
	end := 0
	for _, m := range sentenceEnd.FindAllStringSubmatchIndex(t.Text, -1) {
		at := m[0]
		if m[2] >= 0 { // a sentence
			at = m[2]
			line := t.Text[strings.LastIndexByte(t.Text[:m[0]], '\n')+1 : m[0]]
			next, _ := utf8.DecodeRuneInString(t.Text[m[3]:])
			// Not "e.g. this", nor the number of a list's line.
			if unicode.IsLower(next) || line != "" && strings.Trim(line, "0123456789 \t") == "" {
				continue
			}
		} else if strings.HasSuffix(t.Text[:at], ":") {
			continue // it only leads into what follows
		}
		if units(t.Text[:at]) > n {
			break
		}
		end = at
	}
	return t.slice(0, len(strings.TrimRight(t.Text[:end], " \t\n")))
}

package chat

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Formatted text (docs/design.md 8.11), in rig-roll's own terms: the words
// stay plain and marks name places in them. The Service shows them its way.

// Text is words with their formatting.
type Text struct {
	Text  string `json:"text"`
	Marks []Mark `json:"marks,omitempty"`
}

// Mark formats Len bytes of a Text from At.
type Mark struct {
	At   int  `json:"at"`
	Len  int  `json:"len"`
	Kind Kind `json:"kind"`
}

// Kind is what a Mark makes of its words.
type Kind string

const (
	Bold    Kind = "bold"
	Code    Kind = "code"
	Block   Kind = "block"   // lines of code
	Details Kind = "details" // hidden until the owner asks for it
)

func plain(s string) Text { return Text{Text: s} }

func marked(s string, k Kind) Text {
	if s == "" {
		return Text{}
	}
	return Text{s, []Mark{{0, len(s), k}}}
}

func join(parts ...Text) (out Text) {
	for _, p := range parts {
		for _, m := range p.Marks {
			m.At += len(out.Text)
			out.Marks = append(out.Marks, m)
		}
		out.Text += p.Text
	}
	return out
}

// slice is the bytes from from to to of t, with what of its marks is there.
func (t Text) slice(from, to int) Text {
	out := plain(t.Text[from:to])
	for _, m := range t.Marks {
		if a, b := max(m.At, from), min(m.At+m.Len, to); a < b {
			out.Marks = append(out.Marks, Mark{a - from, b - a, m.Kind})
		}
	}
	return out
}

// units is the length of s as a Service counts it, in UTF-16 units.
func units(s string) (n int) {
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// clip shortens t to n units; a cut one ends in "…".
func clip(t Text, n int) Text {
	if units(t.Text) <= n {
		return t
	}
	p := pieces(t, max(n-1, 2))
	if len(p) == 0 {
		return plain("…")
	}
	return join(p[0].slice(0, len(strings.TrimRight(p[0].Text, " \n"))), plain("…"))
}

var heading = regexp.MustCompile(`^ {0,3}#{1,6}[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$`)

// formatted reads the Markdown agents write: code blocks, headings, `code`
// and **bold**. Anything else, a sign without its pair too, stays as written.
func formatted(s string) (out Text) {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := 0; i < len(lines); i++ {
		if end := fence(lines, i); end > 0 {
			out = join(out, marked(strings.Join(lines[i+1:end], "\n"), Block))
			i = end
		} else if m := heading.FindStringSubmatch(lines[i]); m != nil && m[1] != "" {
			h := inline(m[1])
			out = join(out, Text{h.Text, append([]Mark{{0, len(h.Text), Bold}}, h.Marks...)})
		} else {
			out = join(out, inline(lines[i]))
		}
		if i < len(lines)-1 {
			out.Text += "\n"
		}
	}
	return out
}

// fence is the line that closes the code block opened on line i, 0 when none
// is opened there or it is never closed.
func fence(lines []string, i int) int {
	open := strings.TrimSpace(lines[i])
	n := ticks(open)
	if n < 3 || strings.Contains(open[n:], "`") {
		return 0
	}
	for j := i + 1; j < len(lines); j++ {
		if end := strings.TrimSpace(lines[j]); ticks(end) == len(end) && len(end) >= n {
			return j
		}
	}
	return 0
}

// ticks is how many backticks s starts with.
func ticks(s string) int { return len(s) - len(strings.TrimLeft(s, "`")) }

// closing is where the next run of exactly n backticks begins at or after i,
// -1 for none.
func closing(s string, i, n int) int {
	for i < len(s) {
		if m := ticks(s[i:]); m == n {
			return i
		} else {
			i += max(m, 1)
		}
	}
	return -1
}

// inline formats one line. Nothing is read inside code.
func inline(s string) (out Text) {
	done := 0 // s up to here is in out
	for i := 0; i < len(s); {
		if n := ticks(s[i:]); n > 0 {
			j := closing(s, i+n, n)
			if j < 0 {
				i += n
				continue
			}
			code := s[i+n : j]
			if len(code) > 2 && code[0] == ' ' && code[len(code)-1] == ' ' {
				code = code[1 : len(code)-1]
			}
			out = join(out, plain(s[done:i]), marked(code, Code))
			i, done = j+n, j+n
		} else if j := boldEnd(s, i); j > 0 {
			b := inline(s[i+2 : j])
			out = join(out, plain(s[done:i]), Text{b.Text, append([]Mark{{0, len(b.Text), Bold}}, b.Marks...)})
			i, done = j+2, j+2
		} else if strings.HasPrefix(s[i:], "**") || strings.HasPrefix(s[i:], "__") {
			i += 2
		} else {
			i++
		}
	}
	return join(out, plain(s[done:]))
}

// boldEnd is where the bold that opens at i closes, 0 when none opens there.
// The signs stand apart from the word outside and close to the one inside, so
// that globs and powers are left alone; "__" takes two words or more, so that
// __init__ stays.
func boldEnd(s string, i int) int {
	if i+2 >= len(s) || s[i:i+2] != "**" && s[i:i+2] != "__" {
		return 0
	}
	sign := rune(s[i])
	outside := func(r rune) bool {
		return r != sign && r != '/' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}
	inside := func(r rune) bool { return r != sign && r != '/' && !unicode.IsSpace(r) }
	// At an end of the line r is utf8.RuneError, which is outside.
	before, _ := utf8.DecodeLastRuneInString(s[:i])
	first, _ := utf8.DecodeRuneInString(s[i+2:])
	if !outside(before) || !inside(first) {
		return 0
	}
	for j := i + 2; j+2 <= len(s); {
		if n := ticks(s[j:]); n > 0 {
			if k := closing(s, j+n, n); k >= 0 {
				j = k
			}
			j += n
			continue
		}
		last, _ := utf8.DecodeLastRuneInString(s[:j])
		after, _ := utf8.DecodeRuneInString(s[j+2:])
		if j > i+2 && s[j:j+2] == s[i:i+2] && inside(last) && outside(after) {
			if sign == '_' && !strings.Contains(s[i+2:j], " ") {
				return 0
			}
			return j
		}
		j++
	}
	return 0
}

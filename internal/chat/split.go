package chat

import (
	"strings"
	"unicode/utf16"
)

// split cuts text into pieces of at most n UTF-16 units, at a line break or
// else a space in a piece's second half, and inside a word only without one.
// Nothing is lost; a piece of blanks alone, which no service takes, is left
// out.
func split(s string, n int) []string {
	var out []string
	for s != "" {
		end, units := len(s), 0
		for i, r := range s {
			if units += utf16.RuneLen(r); units > n {
				end = i
				break
			}
		}
		if end < len(s) {
			if i := strings.LastIndexByte(s[:end], '\n'); i >= end/2 {
				end = i + 1
			} else if i := strings.LastIndexByte(s[:end], ' '); i >= end/2 {
				end = i + 1
			}
		}
		if strings.TrimSpace(s[:end]) != "" {
			out = append(out, s[:end])
		}
		s = s[end:]
	}
	return out
}

// pieces cuts t as split cuts its words, each with its part of the marks.
func pieces(t Text, n int) (out []Text) {
	at := 0
	for _, s := range split(t.Text, n) {
		at += strings.Index(t.Text[at:], s)
		out = append(out, t.slice(at, at+len(s)))
		at += len(s)
	}
	return out
}

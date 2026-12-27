package factory

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The search behind log_search, note_search and rig-roll log: any word may
// match and the best fit comes first (BM25). It is counted from the texts at
// each call, with nothing kept.

// term is one word of a query and how it is looked for.
type term struct {
	w        string
	whole    bool // two letters: only a word on its own
	anywhere bool // an id, or a query of little words only: as written, in the whole text
}

// littleWords say nothing about which text fits.
var littleWords = strings.Fields("the an and or of to in on for is are be it its this that with as at by from not")

func notWord(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }

func queryTerms(query string) []term {
	var out []term
	add := func(t term) {
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	fields := strings.Fields(strings.ToLower(query))
	for _, field := range fields {
		if id := strings.TrimFunc(field, notWord); logTaskRe.MatchString(id) {
			add(term{w: id, anywhere: true})
			continue
		}
		for _, w := range strings.FieldsFunc(field, notWord) {
			if n := utf8.RuneCountInString(w); n > 1 && !slices.Contains(littleWords, w) {
				add(term{w: w, whole: n == 2})
			}
		}
	}
	if len(out) == 0 {
		for _, w := range fields {
			add(term{w: w, anywhere: true})
		}
	}
	return out
}

// count is how often t is in a text, given in lower case with its words. A
// word of the text counts once, also when t is only a part of it.
func (t term) count(text string, words []string) int {
	if t.anywhere {
		return strings.Count(text, t.w)
	}
	n := 0
	for _, w := range words {
		if w == t.w || !t.whole && strings.Contains(w, t.w) {
			n++
		}
	}
	return n
}

// index is where t first is in a text in lower case, or -1.
func (t term) index(text string) int {
	for from := 0; ; {
		i := strings.Index(text[from:], t.w)
		if i < 0 {
			return -1
		}
		i += from
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(t.w):])
		// At an end of the text the rune is RuneError, which is not of a word.
		if !t.whole || notWord(before) && notWord(after) {
			return i
		}
		from = i + len(t.w)
	}
}

// ranked keeps the items that hold any word of query, the best fit first and
// equal fits in the order given. lacks tells an item the words it does not
// hold.
func ranked[T any](items []T, query string, text func(T) string, lacks func(*T, []string)) []T {
	const k1, b = 1.2, 0.75
	terms := queryTerms(query)
	tf := make([][]int, len(items)) // by item, then term
	size := make([]int, len(items))
	have := make([]int, len(terms)) // how many items hold each term
	total := 0
	for i, it := range items {
		s := strings.ToLower(text(it))
		words := strings.FieldsFunc(s, notWord)
		size[i] = len(words)
		total += len(words)
		tf[i] = make([]int, len(terms))
		for j, t := range terms {
			if tf[i][j] = t.count(s, words); tf[i][j] > 0 {
				have[j]++
			}
		}
	}
	type hit struct {
		item  T
		score float64
	}
	var hits []hit
	mean := float64(total) / float64(len(items))
	for i, it := range items {
		score := 0.0
		var missing []string
		for j, t := range terms {
			n := float64(tf[i][j])
			if n == 0 {
				missing = append(missing, t.w)
				continue
			}
			idf := math.Log(1 + (float64(len(items)-have[j])+0.5)/(float64(have[j])+0.5))
			score += idf * n * (k1 + 1) / (n + k1*(1-b+b*float64(size[i])/mean))
		}
		if score > 0 {
			lacks(&it, missing)
			hits = append(hits, hit{it, score})
		}
	}
	slices.SortStableFunc(hits, func(x, y hit) int { return cmp.Compare(y.score, x.score) })
	out := make([]T, len(hits))
	for i, h := range hits {
		out[i] = h.item
	}
	return out
}

// around is about 160 characters of text, on one line, around the first of
// the words in it, or its start when none is there.
func around(text string, terms []term) string {
	const most, before = 160, 60
	line := oneLine(text)
	lower := strings.ToLower(line)
	at := -1
	for _, t := range terms {
		if i := t.index(lower); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	r := []rune(line)
	from := 0
	if at >= 0 {
		// ToLower keeps the number of characters, not of bytes.
		from = utf8.RuneCountInString(lower[:at]) - before
	}
	from = max(0, min(from, len(r)-most))
	to := min(len(r), from+most)
	out := string(r[from:to])
	if from > 0 {
		out = "…" + out
	}
	if to < len(r) {
		out += "…"
	}
	return out
}

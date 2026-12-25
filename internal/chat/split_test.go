package chat

import (
	"slices"
	"strings"
	"testing"
)

func TestSplitCutsAtLinesAndLosesNothing(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want []string
	}{
		{"short", 10, []string{"short"}},
		{"one two\nthree", 10, []string{"one two\n", "three"}},
		{"one two three", 10, []string{"one two ", "three"}},
		{strings.Repeat("a", 7), 3, []string{"aaa", "aaa", "a"}},
		{"🙂🙂🙂", 4, []string{"🙂🙂", "🙂"}}, // two units each
		{"ab\n\n\n\n\ncd", 3, []string{"ab\n", "\ncd"}},
		{"", 3, nil},
	} {
		if got := split(c.in, c.n); !slices.Equal(got, c.want) {
			t.Errorf("split(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

package chat

import (
	"slices"
	"strings"
	"testing"
)

// marks gives each mark as its kind and the words it is on.
func marks(t Text) (out []string) {
	for _, m := range t.Marks {
		out = append(out, string(m.Kind)+":"+t.Text[m.At:m.At+m.Len])
	}
	return out
}

func TestMarkdownBecomesMarksAndNoSignsAreLeft(t *testing.T) {
	for _, c := range []struct {
		in, want string
		marks    []string
	}{
		{"**bold** and `code`.", "bold and code.", []string{"bold:bold", "code:code"}},
		{"# Head\n## Two ##\n- a\n- **b**\n1. c", "Head\nTwo\n- a\n- b\n1. c", []string{"bold:Head", "bold:Two", "bold:b"}},
		{"Run:\n```go\nx := `**1**`\n\n```\nafter", "Run:\nx := `**1**`\n\nafter", []string{"block:x := `**1**`\n"}},
		{"  ```sh\n  make\n  ```", "  make", []string{"block:  make"}},
		{"``a ` b`` and `` `x` ``", "a ` b and `x`", []string{"code:a ` b", "code:`x`"}},
		{"**run `go test` now**", "run go test now", []string{"bold:run go test now", "code:go test"}},
		{"(__very important__)", "(very important)", []string{"bold:very important"}},
		{"`**x**` stays", "**x** stays", []string{"code:**x**"}},
		{"__init__ and __main__", "__init__ and __main__", nil},
		{"2**10, src/**/*.go, **/*.ts and **/*.js", "2**10, src/**/*.go, **/*.ts and **/*.js", nil},
		{"a ** b ** c, **kwargs and **args", "a ** b ** c, **kwargs and **args", nil},
		{"a stray * and ` and ** and __ <b>x</b> &amp; ***", "a stray * and ` and ** and __ <b>x</b> &amp; ***", nil},
		{"an **unclosed and `one", "an **unclosed and `one", nil},
		{"```\nno end", "```\nno end", nil},
		{"#123 is not a heading\n#\n#x", "#123 is not a heading\n#\n#x", nil},
		{"## C#", "C#", []string{"bold:C#"}},
	} {
		got := formatted(c.in)
		if got.Text != c.want || !slices.Equal(marks(got), c.marks) {
			t.Errorf("formatted(%q) = %q %q, want %q %q", c.in, got.Text, marks(got), c.want, c.marks)
		}
	}
}

func TestACutTextKeepsItsMarksInEachPiece(t *testing.T) {
	got := pieces(formatted("**one two three** `four`"), 8)
	var all []string
	for _, p := range got {
		all = append(all, p.Text+"|"+strings.Join(marks(p), ","))
	}
	want := []string{"one two |bold:one two ", "three |bold:three", "four|code:four"}
	if !slices.Equal(all, want) {
		t.Fatalf("pieces: %q", all)
	}
}

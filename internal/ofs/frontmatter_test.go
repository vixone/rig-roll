package ofs

import "testing"

// The one cutter of a Markdown file at its --- fences: blanks after a fence
// count as none, and a closing fence with no line end keeps the front
// matter's own.
func TestSplitFrontTakesEveryFence(t *testing.T) {
	for src, want := range map[string][2]string{
		"---\na: 1\n---\nbody\n": {"a: 1\n", "body\n"},
		"---\r\na: 1\r\n---":     {"a: 1\n", ""},
		"--- \na: 1\n---\t\nb":   {"a: 1\n", "b"},
		"---\n---\nb":            {"", "b"},
		"---\n---":               {"", ""},
	} {
		front, body, err := splitFront(src)
		if err != nil || front != want[0] || body != want[1] {
			t.Errorf("%q: %q %q %v", src, front, body, err)
		}
	}
	for _, src := range []string{"", "---", "a: 1\n", "---\na: 1\n"} {
		if _, _, err := splitFront(src); err == nil {
			t.Errorf("%q was taken", src)
		}
	}
}

package skills

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// task-writing is carried in the binary: short, with the pointer the design
// gives it, and cheap on every turn.
func TestTheBuiltInTaskWritingSkill(t *testing.T) {
	text, description := Builtin("task-writing")
	front, err := parseFront(text)
	if err != nil {
		t.Fatal(err)
	}
	if front.name != "task-writing" || front.hidden {
		t.Fatalf("name %q, hidden %v", front.name, front.hidden)
	}
	if want := "Writing for agents: use when you write a task, a brief, done-criteria or a member's prompt."; description != want || front.description != want {
		t.Fatalf("description %q", description)
	}
	if n := utf8.RuneCountInString(description); n >= 1024 {
		t.Fatalf("description of %d characters", n)
	}
	_, body, _ := strings.Cut(string(text[3:]), "\n---")
	if n := len(strings.Fields(body)); n >= 600 {
		t.Fatalf("%d words", n)
	}
	// As Pi writes it in the prompt, counted as Settings counts an added
	// skill, with a path of 80 characters. The description is the design's
	// word for word, which puts it at 70.
	pointer := fmt.Sprintf("  <skill>\n    <name>%s</name>\n    <description>%s</description>\n    <location>%s</location>\n  </skill>\n", front.name, description, strings.Repeat("p", 80))
	if n := tokens(pointer); n > 70 {
		t.Fatalf("a pointer of %d tokens", n)
	}
}

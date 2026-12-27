package skills

import (
	"strings"
	"testing"
)

// slop-check is carried in the binary: a short SKILL.md that says when to open
// each file beside it, and no type of junk without saying when it is not one.
func TestTheBuiltInSlopCheckSkill(t *testing.T) {
	text, description := Builtin("slop-check")
	front, err := parseFront(text)
	if err != nil {
		t.Fatal(err)
	}
	if front.name != "slop-check" || front.hidden {
		t.Fatalf("name %q, hidden %v", front.name, front.hidden)
	}
	if !strings.Contains(description, "find or clean up junk") || Tokens(description) > 30 {
		t.Fatalf("description %q", description)
	}
	_, body, _ := strings.Cut(string(text[3:]), "\n---")
	if n := len(strings.Fields(body)); n > 1000 {
		t.Fatalf("%d words", n)
	}
	// language files list old forms and look-alikes, and clean-up.md how a
	// team runs a clean-up: neither holds types of junk.
	language := map[string]bool{"go.md": true, "javascript.md": true, "python.md": true, "clean-up.md": true}
	files := BuiltinFiles("slop-check")
	if len(files) != 14 {
		t.Fatalf("%d files", len(files))
	}
	types := 0
	for name, content := range files {
		if name == "SKILL.md" {
			continue
		}
		if !strings.Contains(string(text), "]("+name+")") {
			t.Errorf("SKILL.md does not say when to open %s", name)
		}
		if language[name] {
			continue
		}
		sections := strings.Split(string(content), "\n## ")[1:]
		if len(sections) < 2 || !strings.HasPrefix(sections[len(sections)-1], "Sources\n") {
			t.Fatalf("%s has no types or no sources at its end", name)
		}
		for _, s := range sections[:len(sections)-1] {
			types++
			kind, _, _ := strings.Cut(s, "\n")
			for _, part := range []string{"- Looks like: ", "- Check: ", "- Not junk when: "} {
				if !strings.Contains(s, part) {
					t.Errorf("%s: %s has no %q", name, kind, part)
				}
			}
		}
	}
	if types != 64 {
		t.Errorf("%d types", types)
	}
}

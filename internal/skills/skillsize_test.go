package skills

import (
	"os"
	"path/filepath"
	"testing"
)

// A skill on disk counts as one read from the internet does: the same listing,
// nothing for one Pi does not name in the prompt.
func TestASkillOnDiskCountsAsAnAddedOne(t *testing.T) {
	home := t.TempDir()
	text := "---\nname: tidy\ndescription: |\n  Tidies \"a\"  &\n  <b>.\n---\nTidy.\n"
	s := &Skill{Files: []File{{Path: "SKILL.md", data: []byte(text)}}}
	if _, err := s.finish(); err != nil {
		t.Fatal(err)
	}
	s.weigh(home)
	path := Main(home, s.folder())
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(text)
	for _, p := range []string{path, filepath.Dir(path)} {
		want := s.Tokens
		if p != path {
			want = Tokens(listing("tidy", s.Description, p))
		}
		if got := PromptTokens("tidy", p); got != want || got == 0 {
			t.Errorf("%s: %d tokens, want %d", p, got, want)
		}
	}
	write("---\nname: tidy\ndescription: Tidies.\ndisable-model-invocation: true\n---\n")
	if got := PromptTokens("tidy", path); got != 0 {
		t.Errorf("hidden: %d tokens", got)
	}
	gone := filepath.Join(home, "gone", "SKILL.md")
	if got, want := PromptTokens("tidy", gone), Tokens(listing("tidy", "", gone)); got != want {
		t.Errorf("unreadable: %d tokens, want %d", got, want)
	}
}

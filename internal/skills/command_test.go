package skills

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// The npx skills add command, in the forms skills.sh and the skills tool show.
func TestTheCommandIsReadForItsRepositoryAndSkill(t *testing.T) {
	tidy := address{repo: "ann/tools", name: "tidy"}
	for in, want := range map[string]address{
		"npx skills add https://github.com/ann/tools --skill tidy":              tidy,
		"$ npx skills add ann/tools --skill tidy":                               tidy,
		"npx skills add ann/tools --skill=tidy":                                 tidy,
		"npx skills add ann/tools -s tidy -g -y":                                tidy,
		"npx skills add -g --skill 'tidy' \"ann/tools\"":                        tidy,
		"npx skills add ann/tools@tidy":                                         tidy,
		"npx skills add ann/tools/tidy":                                         tidy,
		"npx skills add skills.sh/ann/tools/tidy":                               tidy,
		"npx -y skills@latest add ann/tools --skill tidy --copy -q -l":          tidy,
		"bunx skills a ann/tools --skill tidy --gitignore":                      tidy,
		"pnpm dlx skills add ann/tools --skill tidy --no-gitignore":             tidy,
		"yarn dlx skills add ann/tools --skill tidy --agent claude-code cursor": tidy,
		"npx skills add -a claude-code ann/tools --skill tidy":                  tidy,
		"DISABLE_TELEMETRY=1 npx skills add ann/tools --skill tidy":             tidy,
		"skills add ann/tools --skill tidy":                                     tidy,
		"npx skills add ann/tools \\\n  --skill tidy \\\r\n  -y":                tidy,
		"npx skills add ann/tools \\ --skill tidy":                              tidy, // a one-line box drops the line break
		"npx skills add ann/tools":                                              {repo: "ann/tools"},
		"npx skills add https://github.com/ann/tools/tree/main/skills/tidy":     {repo: "ann/tools", ref: "main", path: "skills/tidy"},
		"npx skills add ann/tools@v2 --skill tidy":                              {repo: "ann/tools", ref: "v2", name: "tidy"},
	} {
		if !isCommand(in) {
			t.Errorf("%q is not taken as a command", in)
		}
		got, err := parseCommand(in)
		if err != nil || got != want {
			t.Errorf("%q: %+v %v, want %+v", in, got, err, want)
		}
	}
}

func TestTheCommandIsRefusedInPlainWords(t *testing.T) {
	for in, want := range map[string]string{
		"npx create-react-app x": "reads only the command npx skills add",
		"npx skills remove tidy": "reads only the command npx skills add",
		"pnpm add skills":        "reads only the command npx skills add",
		"npx skills add":         "names no repository",
		"npx skills add ann/tools --skill tidy --skill loud": "one skill at a time",
		"npx skills add ann/tools --skill tidy loud":         "one skill at a time",
		"npx skills add ann/tools@loud --skill tidy --skill": "names no skill",
		"npx skills add ann/tools/loud --skill tidy":         "one skill at a time",
		"npx skills add ann/tools --skill '*'":               "one skill at a time",
		"npx skills add ann/tools --all":                     "one skill at a time",
		"npx skills add ann/tools --full-depth":              "does not know the option --full-depth",
		"npx skills add ann/tools other/repo":                "one repository",
		"npx skills add ann/tools && rm -rf /":               "one command",
		"npx skills add ann/tools; ls":                       "one command",
		"npx skills add ann/tools | sh":                      "one command",
		"npx skills add ann/tools\nnpx skills add ann/other": "one command",
		"npx skills add $(cat x)":                            "one command",
		"npx skills add 'ann/tools":                          "quote",
		"npx skills add ./my-skills":                         "folder of this computer",
		"npx skills add /Users/ann/skills":                   "folder of this computer",
		"npx skills add ~/skills":                            "folder of this computer",
		"npx skills add https://gitlab.com/ann/tools":        "github.com only",
		"npx skills add git@github.com:ann/tools.git":        "github.com only",
		"npx skills add ann/tools@-x --skill tidy":           "cannot read",
	} {
		_, err := parseCommand(in)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
	// An address or a SKILL.md is no command.
	for _, in := range []string{"ann/tools", "skills.sh/ann/tools/tidy", "npx/tools", skillMD} {
		if isCommand(in) {
			t.Errorf("%q is taken as a command", in)
		}
	}
}

func TestASkillIsReadFromTheCommand(t *testing.T) {
	_, sha := source(t, map[string]string{"skills/tidy/SKILL.md": skillMD, "more/two/SKILL.md": strings.Replace(skillMD, "tidy", "two", 1)})
	s, err := read("npx skills add https://github.com/ann/tools \\\n  --skill two")
	if err != nil || s.Name != "two" || s.Path != "more/two" || s.Commit != sha {
		t.Fatalf("%+v %v", s, err)
	}
	// Add sends the same text with what was shown.
	again, err := Read(context.Background(), "/h", Request{From: "npx skills add ann/tools --skill two", Path: s.Path, Commit: s.Commit, Hash: s.Hash})
	if err != nil || again.Hash != s.Hash {
		t.Fatal(err)
	}
	// A tree link narrows where --skill looks.
	if _, err := read("npx skills add https://github.com/ann/tools/tree/main/skills --skill two"); err == nil || !strings.Contains(err.Error(), "no skill called two") {
		t.Fatalf("outside the folder: %v", err)
	}
}

// The list of several says what each one does.
func TestAChoiceHasItsNameAndWhatItDoes(t *testing.T) {
	long := strings.Repeat("long ", 200)
	source(t, map[string]string{
		"skills/a/SKILL.md": "---\nname: tidy\ndescription: |\n  Keep it\n  small.\u202e\n---\n",
		"skills/b/SKILL.md": "---\nname: Not A Name\ndescription: " + long + "\n---\n",
		"skills/c/SKILL.md": "no block at all\n",
	})
	_, err := read("npx skills add ann/tools")
	var several *Several
	if !errors.As(err, &several) || len(several.Choices) != 3 {
		t.Fatal(err)
	}
	a, b, c := several.Choices[0], several.Choices[1], several.Choices[2]
	if a != (Choice{"tidy", "skills/a", "Keep it small.‹U+202E›"}) {
		t.Errorf("a: %+v", a)
	}
	if b.Name != "b" || len([]rune(b.Description)) != 401 || !strings.HasSuffix(b.Description, "…") {
		t.Errorf("b: %q, %d", b.Name, len([]rune(b.Description)))
	}
	if c != (Choice{"c", "skills/c", ""}) {
		t.Errorf("c: %+v", c)
	}
}

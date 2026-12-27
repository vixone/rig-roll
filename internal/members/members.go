// Package members holds the ready-made members the owner can add to a team:
// one worker file of the Open Factory Spec each, with an x-member part that
// says what the page shows and searches, and where in the work it steps in.
package members

import (
	"embed"
	"fmt"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed members/*.md
var files embed.FS

// Where a ready-made member steps in.
const (
	First = "first" // before anything else
	Plan  = "plan"  // after the plan, before the building
	Build = "build" // after the building, before the review
)

// Member is one ready-made member.
type Member struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Job   string `json:"job"`
	Words string `json:"words"` // what an owner may type to find it
	Role  string `json:"role"`  // its workerRole
	// Changes says it changes files; the others read and report.
	Changes bool     `json:"changes"`
	When    string   `json:"-"`
	Stage   string   `json:"-"`
	Prompt  string   `json:"-"` // the stage's prompt
	Tools   []string `json:"-"`
	Extras  []string `json:"-"`
	Body    string   `json:"-"`
}

// All lists the ready-made members, by file name.
func All() []Member { return all }

// Get is the member with this id.
func Get(id string) (Member, bool) {
	for _, m := range all {
		if m.ID == id {
			return m, true
		}
	}
	return Member{}, false
}

// first are the members most teams have a use for: they head the list, in
// this order, and the others follow by name.
var first = []string{"tester", "security-reviewer", "design-reviewer", "docs-writer", "researcher", "product-thinker", "architect", "test-writer", "simplifier", "copy-editor"}

var all = load()

func load() []Member {
	entries, _ := files.ReadDir("members")
	var out []Member
	for _, e := range entries {
		b, err := files.ReadFile("members/" + e.Name())
		if err != nil {
			panic(err)
		}
		m, err := parse(strings.TrimSuffix(path.Base(e.Name()), ".md"), string(b))
		if err != nil {
			panic(err) // a broken file in the binary; the tests load them all
		}
		out = append(out, m)
	}
	place := func(m Member) int {
		if i := slices.Index(first, m.ID); i >= 0 {
			return i
		}
		return len(first)
	}
	slices.SortStableFunc(out, func(a, b Member) int { return place(a) - place(b) })
	return out
}

func parse(id, text string) (Member, error) {
	front, body, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	if !ok {
		return Member{}, fmt.Errorf("member %s has no front matter", id)
	}
	var f struct {
		Role string `yaml:"workerRole"`
		Ext  struct {
			Tools  []string `yaml:"tools"`
			Extras []string `yaml:"extras"`
		} `yaml:"x-rig-roll"`
		Card struct {
			Name   string `yaml:"name"`
			Job    string `yaml:"job"`
			Words  string `yaml:"words"`
			When   string `yaml:"when"`
			Stage  string `yaml:"stage"`
			Prompt string `yaml:"prompt"`
		} `yaml:"x-member"`
	}
	if err := yaml.Unmarshal([]byte(front), &f); err != nil {
		return Member{}, fmt.Errorf("member %s: %w", id, err)
	}
	c := f.Card
	return Member{ID: id, Name: c.Name, Job: c.Job, Words: c.Words, Role: f.Role, Changes: len(f.Ext.Tools) == 0,
		When: c.When, Stage: c.Stage, Prompt: c.Prompt, Tools: f.Ext.Tools, Extras: f.Ext.Extras, Body: strings.TrimSpace(body) + "\n"}, nil
}

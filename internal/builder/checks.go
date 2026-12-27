package builder

// What rig-roll fills in for a custom team and what it refuses: the guide to a
// role prompt (internal/skills/skills/task-writing/role-prompts.md) where code
// can check it. Each refusal says how to mend the proposal.

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"rigroll/internal/factory"
)

// piTools are the tools of Pi a member's tool list can name.
var piTools = []string{"read", "bash", "edit", "write", "grep", "find", "ls"}

// manifests are the files that say a folder holds code, and of what kind.
var manifests = map[string]string{"go.mod": "Go", "package.json": "JavaScript or TypeScript (npm)", "pyproject.toml": "Python", "requirements.txt": "Python",
	"Cargo.toml": "Rust", "pom.xml": "Java (Maven)", "build.gradle": "Java or Kotlin (Gradle)", "Gemfile": "Ruby", "composer.json": "PHP", "mix.exs": "Elixir"}

var (
	shouting = regexp.MustCompile(`\b(CRITICAL|IMPORTANT|MUST|NEVER|ALWAYS)\b|(?i:\bbe careful\b)`)
	// always is a line of the Lead's "done" that every task is judged by.
	always = regexp.MustCompile(`(?m)^\s*-\s*Always:`)
)

func reviews(role string) bool { return role == "review" || role == "verify" }

// seated is a member of a custom team with what it left out filled in, by its
// role, and the tier of model it gets. A team that ends in a result (report)
// changes nothing. The Lead always has its own extras, besides any given.
func seated(m MemberSpec, report bool) (MemberSpec, string) {
	tools, extras, tier := []string(nil), []string{"web"}, ""
	switch {
	case m.Role == "foreman":
		tools, extras, tier = factory.ReadOnlyTools, []string{"writing", "web", "shell"}, "strong"
	case reviews(m.Role):
		tools, extras, tier = factory.ReadOnlyTools, []string{"git", "web", "shell"}, "review"
	case m.Role == "spec" || m.Role == "triage":
		tools, extras = factory.ReadOnlyTools, []string{"git", "web"}
	}
	if report {
		tools, extras = factory.ReadOnlyTools, []string{"web"}
		if m.Role == "foreman" {
			extras = nil
		}
	}
	if len(m.Tools) == 0 {
		m.Tools = tools
	}
	switch {
	case m.Role == "foreman":
		m.Extras = append(extras, m.Extras...)
	case m.Extras == nil:
		m.Extras = extras
	}
	m.Extras = slices.Clone(m.Extras)
	slices.Sort(m.Extras)
	m.Extras = slices.Compact(m.Extras)
	return m, tier
}

func exists(folder, name string) bool {
	_, err := os.Stat(filepath.Join(folder, name))
	return err == nil
}

func holdsCode(folder string) bool {
	for f := range manifests {
		if exists(folder, f) {
			return true
		}
	}
	return exists(folder, "Makefile")
}

// has says whether list holds one of names. A nil tool list is all of them.
func has(tools []string, names ...string) bool {
	return tools == nil || slices.ContainsFunc(names, func(n string) bool { return slices.Contains(tools, n) })
}

// checkMember is what is wrong with one seated member.
func checkMember(m MemberSpec, p Proposal) []string {
	var bad []string
	say := func(format string, a ...any) {
		bad = append(bad, fmt.Sprintf("Member %q ", m.Name)+fmt.Sprintf(format, a...))
	}
	if !nameRe.MatchString(m.Name) {
		say("needs a name of lower-case letters, digits and dashes, starting with a letter (for example tester).")
	}
	if !slices.Contains(specRoles, m.Role) {
		say("has the role %q: give it role: one of %s.", m.Role, strings.Join(specRoles, ", "))
	}
	for _, s := range [][2]string{
		{m.Job, "job: one line saying what this member does"},
		{m.Who, "who: one or two sentences on who it is, what it answers for and who reads its hand-over"},
		{m.Does, "does: its steps in order, with the judgment this job needs"},
		{m.Never, "never: the lines it must not cross"},
		{m.Report, "report: what its last message holds, most important first"},
		{m.Done, "done: what someone can check"},
	} {
		if strings.TrimSpace(s[0]) == "" {
			say("lacks %s. Add it.", s[1])
		}
	}
	for _, t := range m.Tools {
		if !slices.Contains(piTools, t) {
			say("has no tool %q: tools are %s; leave tools out for the role's own.", t, strings.Join(piTools, ", "))
		}
	}
	for _, e := range m.Extras {
		if _, ok := factory.ExtraTools[e]; !ok {
			say("has no extra %q: extras are %s.", e, strings.Join(slices.Sorted(maps.Keys(factory.ExtraTools)), ", "))
		}
	}
	switch {
	case m.Role == "foreman" && has(m.Tools, "edit", "write", "bash"):
		say("is the Lead, who does none of the work: leave edit, write and bash out of its tools, or leave tools out.")
	case reviews(m.Role) && has(m.Tools, "edit", "write"):
		say("reviews, so it must not change files: leave edit and write out of its tools, or leave tools out.")
	case m.Role == "implement" && p.Result:
		say("has the role implement, but a team that ends in a result changes nothing: give it role custom or spec.")
	case m.Role == "implement" && !has(m.Tools, "edit", "write"):
		say("has the role implement and cannot change files: give it edit and write, or leave tools out.")
	}
	if p.Result {
		if m.Role != "implement" && (has(m.Tools, "edit", "write", "bash") || slices.Contains(m.Extras, "shell")) {
			say("is in a team that ends in a result, which changes nothing and runs no commands: leave edit, write and bash out of its tools, and leave shell out of its extras.")
		}
	}
	if slices.Contains(m.Extras, "checks") && !exists(p.Folder, "go.mod") {
		say("has the extra checks, which can only run Go's tests and vet, and %s has no go.mod: give it shell in place of checks.", p.Folder)
	}
	if data, _ := os.ReadFile(filepath.Join(p.Folder, "go.mod")); slices.Contains(m.Extras, "browser") && !strings.HasPrefix(string(data), "module rigroll\n") {
		say("has the extra browser, which only drives rig-roll's own test copy: leave it out, and give shell to run the project.")
	}
	return bad
}

// checkTeam is what is wrong with a custom team as a whole. Its members are
// seated.
func checkTeam(p Proposal) []string {
	var bad []string
	foreman, names, roles := MemberSpec{}, map[string]bool{}, map[string]string{}
	for _, m := range p.Members {
		bad = append(bad, checkMember(m, p)...)
		if names[m.Name] {
			bad = append(bad, fmt.Sprintf("Two members are called %q.", m.Name))
		}
		names[m.Name], roles[m.Name] = true, m.Role
		if m.Role == "foreman" {
			if foreman.Name != "" {
				bad = append(bad, "Only one member can be the foreman (the Lead).")
			}
			foreman = m
		}
	}
	if foreman.Name == "" {
		bad = append(bad, "One member must have the role foreman: the Lead who talks to the owner.")
	}
	if len(p.Stages) == 0 {
		bad = append(bad, "Give at least one stage: which member works, in what order.")
	}
	stages, works := map[string]bool{}, map[string]bool{}
	for _, s := range p.Stages {
		if !nameRe.MatchString(s.Name) {
			bad = append(bad, fmt.Sprintf("Stage %q: name it with lower-case letters, digits and dashes.", s.Name))
		}
		if stages[s.Name] {
			bad = append(bad, fmt.Sprintf("Two stages are called %q.", s.Name))
		}
		if !names[s.Worker] {
			bad = append(bad, fmt.Sprintf("Stage %q is worked by %q, who is not one of the members.", s.Name, s.Worker))
		}
		if strings.TrimSpace(s.Prompt) == "" {
			bad = append(bad, fmt.Sprintf("Stage %q needs a prompt: what the member does in it.", s.Name))
		}
		if s.Back != "" && !stages[s.Back] {
			bad = append(bad, fmt.Sprintf("Stage %q sends work back to %q: name an earlier stage in back, or leave back out.", s.Name, s.Back))
		}
		if s.Back != "" && !reviews(roles[s.Worker]) {
			bad = append(bad, fmt.Sprintf("Stage %q has back, but only a review or verify stage sends work back: leave back out, or give the stage to a member with role review.", s.Name))
		}
		stages[s.Name], works[s.Worker] = true, true
	}
	for _, m := range p.Members {
		if m.Role != "foreman" && !works[m.Name] {
			bad = append(bad, fmt.Sprintf("Member %q works in no stage: give it a stage, or leave it out.", m.Name))
		}
	}
	builds := slices.ContainsFunc(p.Members, func(m MemberSpec) bool { return m.Role == "implement" })
	if builds && holdsCode(p.Folder) {
		if strings.TrimSpace(p.Facts) == "" {
			bad = append(bad, "The folder holds code: give facts, what inspect_project found on how it is built and tested.")
		}
		for _, m := range p.Members {
			if reviews(m.Role) && !slices.Contains(m.Extras, "shell") && !slices.Contains(m.Tools, "bash") {
				bad = append(bad, fmt.Sprintf("Member %q reviews code and cannot run it: add shell to its extras, or leave extras out.", m.Name))
			}
		}
	}
	if p.Result {
		if n := len(p.Stages); n > 0 && roles[p.Stages[n-1].Worker] != "review" {
			bad = append(bad, "A team that ends in a result gives it what its last stage hands over: make the last stage a check by a member with role review.")
		}
		// writeResult takes the first review stage for the checker.
		for i, s := range p.Stages {
			if i < len(p.Stages)-1 && roles[s.Worker] == "review" {
				bad = append(bad, fmt.Sprintf("Stage %q: in a team that ends in a result only the last stage is a check by a member with role review. Give this one to a member with role custom or spec, or leave it out.", s.Name))
			}
		}
		if foreman.Name != "" && !always.MatchString(foreman.Done) {
			bad = append(bad, fmt.Sprintf("Member %q: end done with a line or more that starts \"- Always:\", what every result holds.", foreman.Name))
		}
	}
	texts := []string{}
	for _, m := range p.Members {
		texts = append(texts, m.Job, m.Who, m.Does, m.Never, m.Report, m.Done)
	}
	for _, s := range p.Stages {
		texts = append(texts, s.Prompt, s.Ask)
	}
	said := map[string]bool{}
	for _, t := range texts {
		for _, w := range shouting.FindAllString(t, -1) {
			if !said[w] {
				said[w] = true
				bad = append(bad, fmt.Sprintf("A text says %q: write it in plain words, without capitals for stress, and say what careful means here.", w))
			}
		}
	}
	return bad
}

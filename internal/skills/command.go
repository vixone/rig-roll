package skills

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A skills.sh page gives a command to copy, npx skills add. rig-roll reads it
// for the repository and the skill it names, and never runs it.

const commandHelp = "rig-roll reads only the command npx skills add, for one skill, and never runs it. " + addressHelp

var (
	commandRE = regexp.MustCompile(`^(\$\s+)?([A-Za-z_][A-Za-z0-9_]*=\S*\s+)*(npx|bunx|pnpm|yarn|skills)(\s|$)`)
	envRE     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	atRE      = regexp.MustCompile(`^([A-Za-z0-9-]+/[A-Za-z0-9._-]+)@([^@]+)$`)
)

// isCommand says whether what was pasted is meant as a command.
func isCommand(s string) bool { return commandRE.MatchString(s) }

var errOneCommand = errors.New("Paste one command at a time, with nothing like ;, && or | after it.")

// words splits a command as a shell would, as far as skills.sh needs it:
// quotes, and \ at the end of a line. What a shell would act on is refused.
func words(s string) ([]string, error) {
	var out []string
	var w strings.Builder
	var quote rune
	started := false
	end := func() {
		// A lone \ is what is left of a line's end in a one-line box.
		if started && w.String() != `\` {
			out = append(out, w.String())
		}
		w.Reset()
		started = false
	}
	for _, r := range strings.NewReplacer("\\\r\n", " ", "\\\n", " ").Replace(s) {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			w.WriteRune(r)
		case r == '\'' || r == '"':
			quote, started = r, true
		case r == ' ' || r == '\t' || r == '\r':
			end()
		case strings.ContainsRune(";&|<>()`\n", r):
			return nil, errOneCommand
		default:
			w.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, errors.New("The command has a quote that is not closed.")
	}
	end()
	return out, nil
}

// parseCommand takes apart npx skills add <source>, with --skill.
func parseCommand(command string) (address, error) {
	var none address
	notOurs := errors.New(commandHelp)
	w, err := words(command)
	if err != nil {
		return none, err
	}
	if len(w) > 0 && w[0] == "$" {
		w = w[1:]
	}
	for len(w) > 0 && envRE.MatchString(w[0]) {
		w = w[1:]
	}
	switch {
	case len(w) > 0 && (w[0] == "npx" || w[0] == "bunx"):
		w = w[1:]
	case len(w) > 1 && (w[0] == "pnpm" || w[0] == "yarn") && w[1] == "dlx":
		w = w[2:]
	}
	for len(w) > 0 && (w[0] == "-y" || w[0] == "--yes") {
		w = w[1:]
	}
	if len(w) < 2 || w[0] != "skills" && !strings.HasPrefix(w[0], "skills@") || w[1] != "add" && w[1] != "a" {
		return none, notOurs
	}
	w = w[2:]
	source := ""
	var named []string
	// value says whether the word after i belongs to the option before it.
	value := func(i int) bool { return i+1 < len(w) && !strings.HasPrefix(w[i+1], "-") }
	for i := 0; i < len(w); i++ {
		if !strings.HasPrefix(w[i], "-") {
			if source != "" {
				return none, fmt.Errorf("The command names more than one repository (%s and %s). %s", source, w[i], commandHelp)
			}
			source = w[i]
			continue
		}
		option, v, has := strings.Cut(w[i], "=")
		switch option {
		case "-s", "--skill":
			if !has {
				if !value(i) {
					return none, fmt.Errorf("The command's %s names no skill.", option)
				}
				i++
				v = w[i]
			}
			named = append(named, v)
			// The tool takes several; after the repository they are all skills.
			for source != "" && value(i) {
				i++
				named = append(named, w[i])
			}
		case "-a", "--agent": // which program's folder it would be put in
			if !has && value(i) {
				i++
				for source != "" && value(i) {
					i++
				}
			}
		case "-g", "--global", "-y", "--yes", "--copy", "-q", "--quiet", "-l", "--list", "--gitignore", "--no-gitignore":
		case "--all":
			return none, errors.New("rig-roll adds one skill at a time, not --all. Name one with --skill, or leave --all out and pick from the list.")
		default:
			return none, fmt.Errorf("rig-roll does not know the option %s. %s", option, commandHelp)
		}
	}
	slices.Sort(named)
	named = slices.Compact(named)
	oneSkill := errors.New("rig-roll adds one skill at a time. Name one with --skill, or none and pick from the list.")
	switch {
	case len(named) > 1 || len(named) == 1 && named[0] == "*":
		return none, oneSkill
	case source == "":
		return none, fmt.Errorf("The command names no repository. %s", commandHelp)
	case strings.HasPrefix(source, ".") || strings.HasPrefix(source, "/") || strings.HasPrefix(source, "~") || strings.Contains(source, `\`):
		return none, fmt.Errorf("rig-roll does not read a folder of this computer (%s). %s", source, commandHelp)
	}
	// owner/repo@x: x is a skill's name, or a branch or tag beside --skill.
	ref, at := "", ""
	if m := atRE.FindStringSubmatch(source); m != nil {
		source, at = m[1], m[2]
		if len(named) == 0 {
			named = []string{at}
		} else if ref = at; !refRE.MatchString(ref) {
			return none, fmt.Errorf("rig-roll cannot read the branch or tag %s. %s", ref, commandHelp)
		}
	}
	a, err := parseAddress(source)
	if err != nil {
		return none, err
	}
	if ref != "" {
		a.ref = ref
	}
	if len(named) == 1 {
		if a.name != "" && a.name != named[0] {
			return none, oneSkill
		}
		a.name = named[0]
	}
	return a, nil
}

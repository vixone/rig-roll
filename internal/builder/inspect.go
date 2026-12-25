package builder

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Templates lists the templates for the builder, with their members.
func (b *Builder) Templates() string {
	var s strings.Builder
	for _, t := range b.opt.Hub.Templates() {
		fmt.Fprintf(&s, "## %s (id %s)\n%s\nMembers: %s\n\n", t.Name, t.ID, t.Blurb, strings.Join(t.Roles, ", "))
	}
	return s.String()
}

// Inspect describes a project folder: what is in it, how it is built, and
// whether a factory already works there. It reads only.
func (b *Builder) Inspect(dir string) (string, error) {
	folder, isNew, err := b.opt.Hub.Folder(dir)
	if err != nil {
		return "", err
	}
	if isNew {
		return folder + " does not exist yet. rig-roll makes it, with any missing folder above it, as a git repository of its own when the owner launches.", nil
	}
	var s strings.Builder
	fmt.Fprintf(&s, "Folder: %s\n", folder)
	if name := b.factoryIn(folder); name != "" {
		fmt.Fprintf(&s, "A factory already works here: %q. One folder has one factory.\n", name)
	}
	if _, err := os.Stat(filepath.Join(folder, ".git")); err == nil {
		s.WriteString("Git repository: yes (the team works on a branch in a worktree and you approve each merge).\n")
	} else {
		s.WriteString("Git repository: no (the team works in the folder itself).\n")
	}
	entries, _ := os.ReadDir(folder)
	var names []string
	for _, e := range entries {
		n := e.Name()
		if n == ".git" || n == ".rig-roll" {
			continue
		}
		if e.IsDir() {
			n += "/"
		}
		names = append(names, n)
	}
	sort.Strings(names)
	more := ""
	if len(names) > 80 {
		more = fmt.Sprintf(" … and %d more", len(names)-80)
		names = names[:80]
	}
	if len(names) == 0 {
		s.WriteString("It is empty.\n")
	} else {
		fmt.Fprintf(&s, "Top level: %s%s\n", strings.Join(names, ", "), more)
	}
	var found []string
	for f, k := range manifests {
		if exists(folder, f) {
			found = append(found, k+" ("+f+")")
		}
	}
	sort.Strings(found)
	if len(found) > 0 {
		fmt.Fprintf(&s, "Looks like: %s\n", strings.Join(found, ", "))
	}
	howBuilt(&s, folder)
	for _, r := range []string{"README.md", "README", "readme.md"} {
		if firstLines(&s, folder, r) {
			break
		}
	}
	firstLines(&s, folder, "AGENTS.md")
	return s.String(), nil
}

func firstLines(s *strings.Builder, folder, name string) bool {
	data, err := os.ReadFile(filepath.Join(folder, name))
	if err != nil {
		return false
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 40 {
		lines = append(lines[:40], "…")
	}
	fmt.Fprintf(s, "\n%s, first lines:\n%s\n", name, strings.Join(lines, "\n"))
	return true
}

var makeTarget = regexp.MustCompile(`(?m)^([A-Za-z0-9][A-Za-z0-9_.-]*)[ \t]*:(?:[^=]|$)`)

// howBuilt writes the commands the project names for itself: package.json's
// scripts and the Makefile's targets.
func howBuilt(s *strings.Builder, folder string) {
	var pkg struct{ Scripts map[string]string }
	data, _ := os.ReadFile(filepath.Join(folder, "package.json"))
	if json.Unmarshal(data, &pkg) == nil && len(pkg.Scripts) > 0 {
		s.WriteString("package.json scripts:\n")
		for _, name := range slices.Sorted(maps.Keys(pkg.Scripts)) {
			fmt.Fprintf(s, "  %s: %s\n", name, pkg.Scripts[name])
		}
	}
	data, _ = os.ReadFile(filepath.Join(folder, "Makefile"))
	var targets []string
	for _, m := range makeTarget.FindAllStringSubmatch(string(data), 40) {
		targets = append(targets, m[1])
	}
	if len(targets) > 0 {
		fmt.Fprintf(s, "Makefile targets: %s\n", strings.Join(targets, ", "))
	}
}

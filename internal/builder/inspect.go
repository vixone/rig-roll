package builder

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"rigroll/internal/hub"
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
	folder, isNew, err := hub.Folder(dir)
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
	kinds := map[string]string{"go.mod": "Go", "package.json": "JavaScript or TypeScript (npm)", "pyproject.toml": "Python", "requirements.txt": "Python",
		"Cargo.toml": "Rust", "pom.xml": "Java (Maven)", "build.gradle": "Java or Kotlin (Gradle)", "Gemfile": "Ruby", "composer.json": "PHP", "mix.exs": "Elixir"}
	var found []string
	for f, k := range kinds {
		if _, err := os.Stat(filepath.Join(folder, f)); err == nil {
			found = append(found, k+" ("+f+")")
		}
	}
	sort.Strings(found)
	if len(found) > 0 {
		fmt.Fprintf(&s, "Looks like: %s\n", strings.Join(found, ", "))
	}
	for _, r := range []string{"README.md", "README", "readme.md", "AGENTS.md"} {
		data, err := os.ReadFile(filepath.Join(folder, r))
		if err != nil {
			continue
		}
		lines := strings.Split(string(data), "\n")
		if len(lines) > 40 {
			lines = append(lines[:40], "…")
		}
		fmt.Fprintf(&s, "\n%s, first lines:\n%s\n", r, strings.Join(lines, "\n"))
		break
	}
	return s.String(), nil
}

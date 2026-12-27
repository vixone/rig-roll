package factory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"rigroll/internal/ofs"
	"rigroll/internal/platform"
)

// Bringing the team's live definition (.rig-roll/factory) up to date from
// the folder it came from, such as factory/ in rig-roll's own checkout.
// The merge rules are in ofs (update.go): shared workers and factory.yaml's spec version only, the owner's
// bounds kept, the owner's prompt kept unless prompts is asked for. Models,
// thinking, names and switched-off tools live in state.json and are never
// touched. After the files are written the definition is loaded again;
// every member is marked to restart, which happens only when it is idle
// (Member.ensure), so no working copy is cut.
//
// The Lead's worker keeps extras [git] in rig-roll's own factory/: the
// Lead has no task folder of its own, a test hub does not start from the
// owner's checkout, and the browser only opens a test hub, so a browser
// would give the Lead nothing. It sees pages in the screenshots the
// Builder and the Reviewer send. The extra "shell" (bash) needs no task
// folder: it works in .rig-roll/lead-scratch (scratchOf), so the Lead has it.

// redefMu keeps two updates or undos from running at once.
var redefMu sync.Mutex

// DefBackups is where the files an update replaced are kept.
func DefBackups(project string) string {
	return filepath.Join(project, ".rig-roll", "factory-backups")
}

// DefinitionSource is the folder an update reads: dir, or the project's
// factory/ when dir is empty and that folder has a factory.yaml. A
// relative dir is in the project.
func (f *Factory) DefinitionSource(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		def := filepath.Join(f.Project, "factory")
		if _, err := os.Stat(filepath.Join(def, "factory.yaml")); err != nil {
			return "", errors.New("Name the folder the team's definition comes from (it has a factory.yaml in it).")
		}
		return def, nil
	}
	dir, _ = platform.ExpandHome(dir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(f.Project, dir)
	}
	dir = filepath.Clean(dir)
	if _, err := os.Stat(filepath.Join(dir, "factory.yaml")); err != nil {
		return "", fmt.Errorf("%s has no factory.yaml, so it is not a team's definition. %s", dir, ofs.NothingChanged)
	}
	return dir, nil
}

// DefinitionPreview says what updating the definition from dir would
// change, and writes nothing. current: the team is already up to date.
func (f *Factory) DefinitionPreview(dir string, prompts bool) (text string, current bool, err error) {
	src, err := f.DefinitionSource(dir)
	if err != nil {
		return "", false, err
	}
	p, err := ofs.PlanUpdate(src, DefDir(f.Project), prompts)
	if err != nil {
		return "", false, err
	}
	text = p.Text()
	if len(p.Files) > 0 {
		if tools := f.toolChanges(p); tools != "" {
			text += "\n\n" + tools
		}
	}
	return text, len(p.Files) == 0, nil
}

// DefinitionFiles names the files an update from dir would change, one
// line each, such as "Builder (workers/builder/worker.md)". It writes
// nothing.
func (f *Factory) DefinitionFiles(dir string, prompts bool) ([]string, error) {
	src, err := f.DefinitionSource(dir)
	if err != nil {
		return nil, err
	}
	p, err := ofs.PlanUpdate(src, DefDir(f.Project), prompts)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, fu := range p.Files {
		out = append(out, fu.Label())
	}
	return out, nil
}

// DefinitionUpdate brings the definition up to date from dir: checked
// first, the old files kept for Undo, then loaded again.
func (f *Factory) DefinitionUpdate(dir string, prompts bool) (string, error) {
	redefMu.Lock()
	defer redefMu.Unlock()
	f.yamlMu.Lock() // The update may write factory.yaml.
	defer f.yamlMu.Unlock()
	src, err := f.DefinitionSource(dir)
	if err != nil {
		return "", err
	}
	live := DefDir(f.Project)
	p, err := ofs.PlanUpdate(src, live, prompts)
	if err != nil {
		return "", err
	}
	if len(p.Files) == 0 {
		return p.Text(), nil
	}
	def, err := ofs.TryUpdate(p)
	if err != nil {
		return "", err
	}
	if err := CheckRunnable(def); err != nil {
		return "", fmt.Errorf("The updated definition could not run: %v\n%s", err, ofs.NothingChanged)
	}
	tools := f.toolChanges(p)
	backup, err := ofs.WriteUpdate(p, DefBackups(f.Project))
	if err != nil {
		return "", err
	}
	if err := f.Reload(); err != nil {
		if rerr := ofs.RestoreBackup(backup, live); rerr != nil { // the backup is the only copy: keep it
			return "", fmt.Errorf("The team could not load the updated definition: %v\nThe old files could not all be put back: %v. They are kept in %s.", err, rerr, relTo(f.Project, backup))
		}
		os.RemoveAll(backup)
		f.Reload()
		return "", fmt.Errorf("The team could not load the updated definition, so the old files were put back: %v\n%s", err, ofs.NothingChanged)
	}
	var names []string
	for _, fu := range p.Files {
		if fu.Worker == "" {
			names = append(names, fu.Path)
			continue
		}
		names = append(names, f.MemberName(fu.Worker))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Updated %s from %s.", joinAnd(names), src)
	if tools != "" {
		b.WriteString("\n" + tools)
	}
	b.WriteString("\nEach member works with its new definition from its next start: a copy that is idle restarts before its next turn, and a fresh start does it at once. Nothing that is working was restarted.")
	fmt.Fprintf(&b, "\nThe old files are kept in %s; Undo the last update puts them back.", relTo(f.Project, backup))
	return b.String(), nil
}

// DefinitionUndo puts back the files of the last update. The small route and
// auto mode are in factory.yaml too, but no update sets them, so they stay as
// the owner has them now: an undo must not switch auto mode on.
func (f *Factory) DefinitionUndo() (string, error) {
	redefMu.Lock()
	defer redefMu.Unlock()
	f.yamlMu.Lock()
	defer f.yamlMu.Unlock()
	live := DefDir(f.Project)
	now := f.Config() // The definition in memory may be older than a switch.
	dir, m, err := ofs.UndoUpdate(live, DefBackups(f.Project))
	if err != nil {
		return "", err
	}
	if err := keepSwitches(live, !now.NoRoute, now.Auto); err != nil {
		return "", fmt.Errorf("The old files are back, but the small route and auto mode could not be kept as they were just now: %v", err)
	}
	if err := f.Reload(); err != nil {
		return "", fmt.Errorf("The old files are back, but the team could not load them: %v", err)
	}
	return fmt.Sprintf("Put back %s as they were before the update of %s (from %s). Changes made to these files since then, such as bounds or prompt edits, went back too; the small route and auto mode stay as they are. Each member works with them from its next start; nothing that is working was restarted.",
		strings.Join(m.Files, ", "), m.Time.Local().Format("2 Jan 15:04"), relTo(f.Project, dir)), nil
}

// keepSwitches writes the small route and auto mode into the folder where
// it says otherwise; a folder that agrees is not touched.
func keepSwitches(live string, smallRoute, autoMode bool) error {
	def, err := ofs.Load(live)
	if err != nil {
		return err
	}
	var route, auto *bool
	if def.SmallRoute != smallRoute {
		route = &smallRoute
	}
	if def.Auto != autoMode {
		auto = &autoMode
	}
	return ofs.SetSwitches(live, route, auto)
}

// toolChanges says, member by member, which tools an update gives or takes
// away, and what the Lead gets.
func (f *Factory) toolChanges(p *ofs.UpdatePlan) string {
	def, err := ofs.TryUpdate(p)
	if err != nil {
		return ""
	}
	old := f.Def()
	var lines []string
	for _, fu := range p.Files {
		before, after := toolSet(old.Workers[fu.Worker]), toolSet(def.Workers[fu.Worker])
		var added, gone []string
		for _, t := range after {
			if !slices.Contains(before, t) {
				added = append(added, t)
			}
		}
		for _, t := range before {
			if !slices.Contains(after, t) {
				gone = append(gone, t)
			}
		}
		var parts []string
		if len(added) > 0 {
			parts = append(parts, "gets "+strings.Join(added, ", "))
		}
		if len(gone) > 0 {
			parts = append(parts, "loses "+strings.Join(gone, ", "))
		}
		if len(parts) > 0 {
			lines = append(lines, f.MemberName(fu.Worker)+" "+strings.Join(parts, " and ")+".")
		}
	}
	if w := def.Workers[def.Foreman]; len(lines) > 0 && w != nil && len(def.Workers) > 1 && !slices.Contains(extOf(w).Extras, "browser") {
		lines = append(lines, "The Lead gets no browser: it has no test hub of its own, so it sees pages in the screenshots the other members send.")
	}
	if len(lines) == 0 {
		return ""
	}
	return "Tools: " + strings.Join(lines, " ")
}

// toolSet is a worker's tools as its spec gives them: its Pi tools ("all of
// Pi's" when not limited) and rig-roll's extra tools.
func toolSet(w *ofs.Worker) []string {
	if w == nil {
		return nil
	}
	e := extOf(w)
	out := slices.Clone(e.Tools)
	if e.Tools == nil {
		out = []string{"all of Pi's tools"}
	}
	return append(out, extraToolNames(e.Extras)...)
}

func relTo(base, path string) string {
	if r, err := filepath.Rel(base, path); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return path
}

package factory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"rigroll/internal/skills"
	"rigroll/internal/store"
)

// Which skills a member's Pi loads. rig-roll always starts Pi with
// --no-skills and one --skill for each skill that is on, so a skill nobody
// chose never loads. A member's skills are:
//
//   - the ones its Pi found on this computer until T-165 (MemberState.Skills):
//     they stay as they were, and no new one is found;
//   - the ones its spec's extras bring: design impeccable (offered.go),
//     writing rig-roll's own task-writing, carried in the binary;
//   - rig-roll's own slop-check, carried in the binary too: every member of a
//     team that does not end in a report has it, with no line in its files;
//   - the ones the owner added from the internet (State.AddedSkills), whose
//     files are the hub's (internal/skills). One whose files changed on this
//     computer is not loaded.
//
// The switch of each is skill:<name> in the member's toolsOff.

// removedSkill is what a Remove took, kept in memory until rig-roll stops so
// that Undo can put it back without a fetch.
type removedSkill struct {
	skill AddedSkill
	off   bool
}

// AddedSkill is a skill added from the internet and the roles that have it.
type AddedSkill struct {
	SkillRow
	Folder string   `json:"folder"` // under <hub home>/skills
	Hash   string   `json:"hash"`
	Added  string   `json:"added"`
	Roles  []string `json:"roles"`
}

// SkillRow is an added skill as the page shows it.
type SkillRow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"`
	Commit      string `json:"commit,omitempty"`
	Licence     string `json:"licence"`
	Tokens      int    `json:"tokens"`
	// Fault says why it is not loaded: its files changed on this computer,
	// or are gone. It is looked up each time, never kept.
	Fault string `json:"fault,omitempty"`
}

// memberSkill is one skill of a role: Path is what Pi gets with --skill,
// about the description of one rig-roll carries, "" otherwise.
type memberSkill struct {
	name, path, about string
	added             *AddedSkill
}

const (
	// taskWriting is the built-in skill of the extra "writing".
	taskWriting = "task-writing"
	// slopCheck is the built-in skill for finding and removing junk code.
	slopCheck = "slop-check"
	// oldWriting is the owner's skill that extra brought until T-181.
	oldWriting = "writing-for-agents"
)

// builtinFolder is where a built-in skill is written for Pi to load.
func (f *Factory) builtinFolder(name string) string {
	return filepath.Join(f.dir, "run", "skills", name)
}

// writeBuiltinSkills writes the built-in skills from the binary. Every member
// start does it, so a new rig-roll brings the new text.
func (f *Factory) writeBuiltinSkills() error {
	for _, name := range []string{taskWriting, slopCheck} {
		for file, text := range skills.BuiltinFiles(name) {
			if err := store.WriteFile(filepath.Join(f.builtinFolder(name), file), text); err != nil {
				return err
			}
		}
	}
	return nil
}

// dropOldWriting moves a seat with the extra "writing" from the owner's
// writing-for-agents to task-writing: switched off stays off, and the copy its
// Pi had found is forgotten. One the owner added himself stays as it is.
func (f *Factory) dropOldWriting() {
	for role, ms := range f.st.Members {
		if !f.opt.TeamTools || !contains(extOf(f.def.Workers[role]).Extras, "writing") ||
			slices.ContainsFunc(f.st.AddedSkills, func(a *AddedSkill) bool { return a.Name == oldWriting && contains(a.Roles, role) }) {
			continue
		}
		delete(ms.Skills, oldWriting)
		for i, t := range ms.ToolsOff {
			if strings.TrimPrefix(t, "skill:") == oldWriting {
				ms.ToolsOff[i] = "skill:" + taskWriting
			}
		}
	}
}

// addSkill puts a skill that was not added from the internet in Settings' rows.
func (info *MemberInfo) addSkill(s memberSkill) {
	info.Skills = append(info.Skills, s.name)
	if s.about == "" {
		return
	}
	if info.BuiltinSkills == nil {
		info.BuiltinSkills = map[string]string{}
	}
	info.BuiltinSkills[s.name] = s.about
}

// skillsOf are a role's skills, on or off, by name within each kind. dir is
// the folder its Pi runs in. Call with f.mu held.
func (f *Factory) skillsOf(role, dir string) []memberSkill {
	var out []memberSkill
	extra := map[string]string{} // the skills rig-roll gives it, "" when not installed
	if f.opt.TeamTools {
		extras := extOf(f.def.Workers[role]).Extras
		if contains(extras, "design") {
			extra["impeccable"], _ = f.findImpeccable()
		}
		if contains(extras, "writing") && !f.alone() {
			extra[taskWriting] = f.builtinFolder(taskWriting)
		}
		// One of the name that the owner added stands in: Pi loads only one.
		if !f.def.Report && !slices.ContainsFunc(f.st.AddedSkills, func(a *AddedSkill) bool { return a.Name == slopCheck && contains(a.Roles, role) }) {
			extra[slopCheck] = f.builtinFolder(slopCheck)
		}
	}
	if ms := f.st.Members[role]; ms != nil {
		for n, p := range ms.Skills {
			p = f.keptPath(p, dir)
			// One whose file is gone is no skill of the member: it has no row,
			// and its name is free.
			if _, err := os.Stat(p); err != nil {
				continue
			}
			if _, ok := extra[n]; !ok {
				out = append(out, memberSkill{name: n, path: p})
			}
		}
	}
	for n, p := range extra {
		if p != "" {
			s := memberSkill{name: n, path: p}
			_, s.about = skills.Builtin(n) // "" for one it does not carry
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	for _, a := range f.st.AddedSkills {
		if contains(a.Roles, role) {
			out = append(out, memberSkill{name: a.Name, path: skills.Main(f.opt.HubHome, a.Folder), added: a})
		}
	}
	return out
}

// keptPath is where a skill Pi found in a member's folder is now. Pi named it
// in the worktree it ran in then; it is a file of the project, so the member
// gets the one in the folder it runs in now.
func (f *Factory) keptPath(p, dir string) string {
	rel, err := filepath.Rel(f.dir, p)
	if err != nil {
		return p
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	switch {
	case parts[0] == "work" && len(parts) > 1:
		return filepath.Join(dir, filepath.Join(parts[1:]...))
	case parts[0] == "tasks" && len(parts) > 2:
		return filepath.Join(dir, filepath.Join(parts[2:]...))
	}
	return p
}

// toolsOff is what is switched off for a role. A name stored without skill:
// that is one of its skills and no tool of its Pi is read as that skill.
// Call with f.mu held.
func (f *Factory) toolsOff(role string) []string {
	ms := f.st.Members[role]
	if ms == nil {
		return []string{}
	}
	is := map[string]bool{}
	for _, s := range f.skillsOf(role, f.work) {
		is[s.name] = true
	}
	for _, t := range ms.Tools {
		delete(is, t.Name)
	}
	out := []string{}
	for _, t := range ms.ToolsOff {
		if is[t] {
			t = "skill:" + t
		}
		out = append(out, t)
	}
	return out
}

// fault says why a skill is not loaded, or "".
func (f *Factory) skillFault(s memberSkill) string {
	if s.added == nil {
		return ""
	}
	if err := skills.Verify(f.opt.HubHome, s.added.Folder, s.added.Hash); err != nil {
		return err.Error()
	}
	return ""
}

// skillArgs is what Pi is started with: no skill it finds itself, and one
// --skill for each skill that is on and whose files are there and unchanged.
// Call with f.mu held.
func (f *Factory) skillArgs(role, dir string) []string {
	args := []string{"--no-skills"}
	off := f.toolsOff(role)
	for _, s := range f.skillsOf(role, dir) {
		if contains(off, "skill:"+s.name) || s.name == "impeccable" && s.added == nil && (contains(off, "design") || contains(off, "extra:design")) {
			continue
		}
		if f.skillFault(s) != "" {
			continue
		}
		args = append(args, "--skill", s.path)
	}
	return args
}

// ReadSkill reads a skill from the internet for the owner to look at, for
// one member. Nothing is kept.
func (f *Factory) ReadSkill(ctx context.Context, r skills.Request, member string) (*skills.Skill, error) {
	role := f.RoleOf(member)
	if role == "" {
		return nil, fmt.Errorf("This team has no member called %q.", member)
	}
	s, err := skills.Read(ctx, f.opt.HubHome, r)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	has, err := f.hasSkill(role, s)
	if err == nil && has {
		err = fmt.Errorf("%s already has the skill %s from this commit.", f.memberName(role), s.Name)
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

// hasSkill says whether a role has this very skill already. A different one
// of the same name is an error: Pi loads only one of a name. Call with f.mu
// held.
func (f *Factory) hasSkill(role string, s *skills.Skill) (bool, error) {
	for _, m := range f.skillsOf(role, f.work) {
		switch {
		case m.name != s.Name:
		case m.added == nil:
			return false, fmt.Errorf("%s already has a skill called %s, and Pi loads only one skill of a name.", f.memberName(role), s.Name)
		case m.added.Hash == s.Hash && m.added.Source == s.Source() && m.added.Commit == s.Commit:
			return true, nil
		default:
			return false, fmt.Errorf("%s already has a skill called %s, from %s. Remove that one first.", f.memberName(role), s.Name, m.added.Source)
		}
	}
	return false, nil
}

// AddSkill gives members a skill the owner looked at: r pins its commit and
// the hash of its files. It is read again and refused when anything differs.
// It loads at each member's next start; a stage under way goes on.
func (f *Factory) AddSkill(ctx context.Context, r skills.Request, members []string) (string, error) {
	if r.Hash == "" {
		return "", errors.New("Look at the skill before you add it.")
	}
	var roles, names []string
	for _, m := range members {
		role := f.RoleOf(m)
		if role == "" {
			return "", fmt.Errorf("This team has no member called %q.", m)
		}
		if !contains(roles, role) {
			roles, names = append(roles, role), append(names, f.MemberName(role))
		}
	}
	if len(roles) == 0 {
		return "", errors.New("Say which members get the skill.")
	}
	s, err := skills.Read(ctx, f.opt.HubHome, r)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	for _, role := range roles {
		if _, err := f.hasSkill(role, s); err != nil {
			f.mu.Unlock()
			return "", err
		}
	}
	folder, err := s.Store(f.opt.HubHome)
	if err != nil {
		f.mu.Unlock()
		return "", err
	}
	var a *AddedSkill
	for _, x := range f.st.AddedSkills {
		if x.Folder == folder && x.Hash == s.Hash {
			a = x
		}
	}
	if a == nil {
		a = &AddedSkill{SkillRow: SkillRow{Name: s.Name, Description: s.Description, Source: s.Source(), Commit: s.Commit, Licence: s.Licence, Tokens: s.Tokens},
			Folder: folder, Hash: s.Hash, Added: now()}
		f.st.AddedSkills = append(f.st.AddedSkills, a)
	}
	for _, role := range roles {
		if !contains(a.Roles, role) {
			a.Roles = append(a.Roles, role)
		}
		// It starts switched on, whatever an earlier one of its name was.
		if ms := f.st.Members[role]; ms != nil {
			ms.ToolsOff = without(f.toolsOff(role), "skill:"+s.Name)
		}
		f.restartIdle(role)
	}
	f.saveState()
	f.mu.Unlock()
	f.changed()
	return fmt.Sprintf("Added the skill %s. It loads at the next start of %s.", s.Name, strings.Join(names, ", ")), nil
}

// RemoveSkill takes an added skill from one member. Its files stay on this
// computer, where another member or team may use them.
func (f *Factory) RemoveSkill(member, name string) error {
	role := f.RoleOf(member)
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, a := range f.st.AddedSkills {
		if a.Name != name || !contains(a.Roles, role) {
			continue
		}
		if f.removed == nil {
			f.removed = map[string]removedSkill{}
		}
		f.removed[role+"/"+name] = removedSkill{skill: *a, off: contains(f.toolsOff(role), "skill:"+name)}
		if ms := f.st.Members[role]; ms != nil {
			ms.ToolsOff = without(f.toolsOff(role), "skill:"+name)
		}
		if a.Roles = without(a.Roles, role); len(a.Roles) == 0 {
			f.st.AddedSkills = append(f.st.AddedSkills[:i], f.st.AddedSkills[i+1:]...)
		}
		f.restartIdle(role)
		f.saveState()
		f.changed()
		return nil
	}
	return fmt.Errorf("%s has no added skill called %s.", member, name)
}

// UndoSkill puts back the skill RemoveSkill last took from a member by this
// name: the same files and commit, switched as it was.
func (f *Factory) UndoSkill(member, name string) error {
	role := f.RoleOf(member)
	f.mu.Lock()
	defer f.mu.Unlock()
	was, ok := f.removed[role+"/"+name]
	if !ok {
		return fmt.Errorf("There is nothing to undo: rig-roll keeps a removed skill only until it stops. Add %s again.", name)
	}
	for _, s := range f.skillsOf(role, f.work) {
		if s.name == name {
			return fmt.Errorf("%s has a skill called %s again, so the removed one is not put back.", f.memberName(role), name)
		}
	}
	var a *AddedSkill
	for _, x := range f.st.AddedSkills {
		if x.Folder == was.skill.Folder && x.Hash == was.skill.Hash {
			a = x
		}
	}
	if a == nil {
		a = &was.skill
		a.Roles = nil
		f.st.AddedSkills = append(f.st.AddedSkills, a)
	}
	a.Roles = append(a.Roles, role)
	if ms := f.st.Members[role]; ms != nil {
		ms.ToolsOff = without(f.toolsOff(role), "skill:"+name)
		if was.off {
			ms.ToolsOff = append(ms.ToolsOff, "skill:"+name)
		}
	}
	delete(f.removed, role+"/"+name)
	f.restartIdle(role)
	f.saveState()
	f.changed()
	return nil
}

// restartIdle has a role's copies start their Pi again when they are next
// idle and asked something. Call with f.mu held.
func (f *Factory) restartIdle(role string) {
	if r := f.role(role); r != nil {
		for _, m := range r.copies {
			m.mu.Lock()
			m.needRestart = true
			m.mu.Unlock()
		}
	}
}

func without(list []string, s string) []string {
	out := []string{}
	for _, x := range list {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}

package backup

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"rigroll/internal/factory"
	"rigroll/internal/worktree"
)

// Saved is a save file read to its end and found whole.
type Saved struct {
	path     string
	Manifest Manifest
}

func damaged(file string, why error) error {
	return fmt.Errorf("%s is damaged, was not written to the end, or is not a team's save. Nothing was changed. (%v)", file, why)
}

// each reads the file's entries in order, and then the rest of it, so that
// gzip's checksum of the whole is looked at.
func each(file string, fn func(h *tar.Header, r io.Reader) error) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	in := bufio.NewReader(f)
	zr, err := gzip.NewReader(in)
	if err != nil {
		return damaged(file, err)
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return damaged(file, err)
		}
		if err := fn(h, tr); err != nil {
			return err
		}
	}
	if _, err := io.Copy(io.Discard, zr); err != nil {
		return damaged(file, err)
	}
	return nil
}

// safe says whether an entry's name is one a save writes: a file that
// stays inside the folder it goes to.
func safe(h *tar.Header) bool {
	if h.Typeflag != tar.TypeReg {
		return false
	}
	if h.Name == manifestName || h.Name == packName || h.Name == endName {
		return true
	}
	top, rel, _ := strings.Cut(h.Name, "/")
	if (top != "team" && top != "skills") || path.Clean(rel) != rel || !filepath.IsLocal(filepath.FromSlash(rel)) || rel == "." {
		return false
	}
	parts := strings.Split(rel, "/")
	for i := range parts {
		if top == "team" && out(strings.Join(parts[:i+1], "/"), i+1 < len(parts)) || parts[i] == ".git" {
			return false
		}
	}
	return true
}

// Read reads a save file through and refuses one that is not whole. It
// writes nothing.
func Read(file string) (*Saved, error) {
	s := &Saved{path: file}
	first, end := true, false
	err := each(file, func(h *tar.Header, r io.Reader) error {
		if !safe(h) || end || first != (h.Name == manifestName) {
			return damaged(file, fmt.Errorf("the entry %q does not belong there", h.Name))
		}
		end = h.Name == endName
		if first {
			first = false
			if err := json.NewDecoder(r).Decode(&s.Manifest); err != nil {
				return damaged(file, err)
			}
		}
		if _, err := io.Copy(io.Discard, r); err != nil {
			return damaged(file, err)
		}
		return nil
	})
	if err == nil && !end {
		err = damaged(file, errors.New("its end is missing"))
	}
	if err != nil {
		return nil, err
	}
	m := &s.Manifest
	if m.Format > factory.FileFormat {
		return nil, fmt.Errorf("%s was saved by a newer rig-roll (format %d; this one reads up to %d). Nothing was changed. Update rig-roll.", file, m.Format, factory.FileFormat)
	}
	if m.Format < factory.OldestFormat {
		return nil, fmt.Errorf("%s holds a team whose files are from before the first release of rig-roll. Nothing was changed. Start that team once with rig-roll v0.1.0 where it came from, then save it again with this rig-roll.", file)
	}
	if m.Team.ID == "" || m.Team.ID != filepath.Base(m.Team.ID) {
		return nil, damaged(file, errors.New("it names no team"))
	}
	if m.Git != nil {
		for rel := range m.Git.Worktrees {
			if rel != "work" && (path.Dir(rel) != "tasks" || !filepath.IsLocal(rel)) {
				return nil, damaged(file, fmt.Errorf("the folder %q does not belong there", rel))
			}
		}
	}
	return s, nil
}

// Restored is a restore that has written everything. Undo takes it back;
// Done keeps it.
type Restored struct {
	Notes []string
	undo  []func()
	mark  string
}

// Undo takes back what the restore made.
func (r *Restored) Undo() {
	for i := len(r.undo) - 1; i >= 0; i-- {
		r.undo[i]()
	}
	r.undo = nil
}

// Done marks the restore as whole.
func (r *Restored) Done() { os.Remove(r.mark) }

// plan is what a restore finds in the folder before it writes anything.
type plan struct {
	missing  bool // the folder is not there
	ownRepo  bool // it is the top of a git repository
	fresh    bool // it has no files of its own and no commit
	leftOver bool // a restore that was cut short is in it
	refs     map[string]string
}

// look refuses a folder the team cannot be restored into. It only reads.
func (s *Saved) look(project string) (p plan, err error) {
	entries, err := os.ReadDir(project)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		p.missing = true
	case err != nil:
		return p, fmt.Errorf("The team cannot be restored into %s: %w", project, err)
	}
	dir := factory.StateDir(project)
	if _, err := os.Lstat(dir); err == nil {
		if info, err := os.Lstat(filepath.Join(dir, marker)); err != nil || !info.Mode().IsRegular() {
			return p, fmt.Errorf("%s already has a team, or what one left, in .rig-roll. Nothing was changed. Restore into another folder.", project)
		}
		p.leftOver = true
	}
	g := s.Manifest.Git
	if g == nil {
		return p, nil
	}
	empty := !slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
		return e.Name() != ".git" && !(p.leftOver && e.Name() == ".rig-roll")
	})
	p.ownRepo = !p.missing && worktree.Top(project)
	if p.ownRepo {
		_, err := worktree.Head(project, "HEAD")
		p.fresh = empty && err != nil
	} else if p.fresh = empty; !empty {
		return p, fmt.Errorf("%s has files and is not the top folder of a git repository. Nothing was changed. Restore into an empty folder or into a clone of the project.", project)
	}
	if !p.ownRepo {
		return p, nil
	}
	if p.refs, err = worktree.Refs(project); err != nil {
		return p, err
	}
	for name, id := range g.Refs {
		short, head := strings.CutPrefix(name, "refs/heads/")
		if !head || p.refs[name] == "" || p.refs[name] == id {
			continue
		}
		if strings.HasPrefix(short, "rig-roll/") {
			return p, fmt.Errorf("%s already has a branch %s with other commits. Nothing was changed. Restore into another folder.", project, short)
		}
		if other := p.refs[restoredName(short)]; other != "" && other != id {
			return p, fmt.Errorf("%s already has a branch %s with other commits. Nothing was changed. Rename it, or restore into another folder.", project, strings.TrimPrefix(restoredName(short), "refs/heads/"))
		}
	}
	return p, nil
}

func restoredName(branch string) string { return "refs/heads/rig-roll/restored/" + branch }

// Check refuses, writing nothing, what Restore would refuse.
func (s *Saved) Check(project string) error {
	_, err := s.look(project)
	return err
}

// Restore puts the team into project, a full path; home is rig-roll's own
// folder, for the added skills. With held the team waits for a release. On
// an error it has taken back what it made.
func (s *Saved) Restore(project, home string, held bool) (_ *Restored, err error) {
	p, err := s.look(project)
	if err != nil {
		return nil, err
	}
	dir := factory.StateDir(project)
	res := &Restored{mark: filepath.Join(dir, marker)}
	defer func() {
		if err != nil {
			res.Undo()
			err = fmt.Errorf("The team could not be restored, and nothing was kept: %w", err)
		}
	}()
	undo := func(f func()) { res.undo = append(res.undo, f) }
	if p.leftOver {
		for _, tree := range worktree.Under(project, dir) {
			worktree.RemoveSnap(project, tree)
		}
		if err := os.RemoveAll(dir); err != nil {
			return nil, err
		}
	}
	if p.missing {
		if err := os.MkdirAll(project, 0o755); err != nil {
			return nil, err
		}
		undo(func() { os.Remove(project) })
	}
	g := s.Manifest.Git
	if g != nil && !p.ownRepo {
		if err := worktree.Init(project); err != nil {
			return nil, err
		}
		undo(func() { os.RemoveAll(filepath.Join(project, ".git")) })
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return nil, err
	}
	undo(func() { os.RemoveAll(dir) })
	if err := os.WriteFile(res.mark, nil, 0o600); err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(project)
	if err != nil {
		return nil, err
	}
	if g != nil {
		if err := s.restoreGit(res, p, project); err != nil {
			return nil, err
		}
	}
	if err := s.restoreFiles(res, project, home); err != nil {
		return nil, err
	}
	// The folders the team came from, when this is not one of them.
	var from []string
	for _, old := range []string{s.Manifest.RealProject, s.Manifest.Team.Project} {
		if old != "" && !overlaps(old, project) && !overlaps(old, real) {
			from = append(from, old)
		}
	}
	if err := movePaths(dir, []string{s.Manifest.RealProject, s.Manifest.Team.Project}, real); err != nil {
		return nil, err
	}
	if err := factory.Restored(project, from, held); err != nil {
		return nil, err
	}
	off, err := factory.SwitchOffSchedules(project)
	if err != nil {
		return nil, err
	}
	if len(off) > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf("The team's schedules that were on (%s) are now switched off, so that two copies of the team do not both run them. Switch them on in Settings, Schedules.", strings.Join(off, ", ")))
	}
	return res, nil
}

// overlaps says whether one folder is the other or lies in it.
func overlaps(a, b string) bool {
	a, b = filepath.Clean(a)+string(filepath.Separator), filepath.Clean(b)+string(filepath.Separator)
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func (s *Saved) restoreGit(res *Restored, p plan, project string) error {
	g := s.Manifest.Git
	undo := func(f func()) { res.undo = append(res.undo, f) }
	err := each(s.path, func(h *tar.Header, r io.Reader) error {
		if h.Name == packName {
			return worktree.Unpack(project, r)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if p.fresh && g.Shallow != "" {
		at, err := worktree.ShallowFile(project)
		if err != nil {
			return err
		}
		if err := os.WriteFile(at, []byte(g.Shallow), 0o644); err != nil {
			return err
		}
	}
	renamed := map[string]string{}
	names := make([]string, 0, len(g.Refs))
	for name := range g.Refs {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		id, to := g.Refs[name], name
		if has := p.refs[name]; has == id {
			continue
		} else if has != "" {
			short, head := strings.CutPrefix(name, "refs/heads/")
			if !head {
				res.Notes = append(res.Notes, fmt.Sprintf("%s was here already with other commits and was left as it was.", name))
				continue
			}
			to = restoredName(short)
			renamed[short] = strings.TrimPrefix(to, "refs/heads/")
			res.Notes = append(res.Notes, fmt.Sprintf("The branch %s here has other commits than the saved one, so it was left as it is. The saved one is the branch %s.", short, renamed[short]))
			if p.refs[to] == id {
				continue
			}
		}
		if err := worktree.SetRef(project, to, id); err != nil {
			return err
		}
		undo(func() { worktree.DropRef(project, to, id) })
	}
	if err := worktree.Exclude(project, "/.rig-roll/"); err != nil {
		return err
	}
	if p.fresh {
		undo(func() { // the files checked out into the empty folder
			entries, _ := os.ReadDir(project)
			for _, e := range entries {
				if e.Name() != ".git" && e.Name() != ".rig-roll" {
					os.RemoveAll(filepath.Join(project, e.Name()))
				}
			}
		})
		if err := worktree.CheckOutFresh(project, g.Branch, g.Head); err != nil {
			return err
		}
	} else if branch, _, err := worktree.HeadOf(project); err == nil && branch != g.Branch {
		res.Notes = append(res.Notes, fmt.Sprintf("The team was saved with the project on %q; this folder is on %q. Its finished work is merged into the branch the folder is on.", g.Branch, branch))
	}
	for rel, snap := range g.Worktrees {
		if to := renamed[snap.Branch]; to != "" {
			snap.Branch = to
		}
		at := filepath.Join(factory.StateDir(project), filepath.FromSlash(rel))
		if err := worktree.AddSnap(project, at, snap); err != nil {
			return err
		}
		undo(func() { worktree.RemoveSnap(project, at) })
	}
	return nil
}

// restoreFiles writes the team's folder and its added skills. A skill
// folder that is here already is left as it is.
func (s *Saved) restoreFiles(res *Restored, project, home string) error {
	team, err := os.OpenRoot(factory.StateDir(project)) // no link leads out of it
	if err != nil {
		return err
	}
	defer team.Close()
	if err := os.MkdirAll(filepath.Join(home, "skills"), 0o755); err != nil {
		return err
	}
	skills, err := os.OpenRoot(filepath.Join(home, "skills"))
	if err != nil {
		return err
	}
	defer skills.Close()
	mine := map[string]bool{} // skill folders this restore makes, or not
	return each(s.path, func(h *tar.Header, r io.Reader) error {
		if !safe(h) {
			return damaged(s.path, fmt.Errorf("the entry %q does not belong there", h.Name))
		}
		top, rel, ok := strings.Cut(h.Name, "/")
		if !ok {
			return nil
		}
		into := team
		if top == "skills" {
			into = skills
			folder, _, _ := strings.Cut(rel, "/")
			if _, seen := mine[folder]; !seen {
				_, err := skills.Lstat(folder)
				if mine[folder] = errors.Is(err, fs.ErrNotExist); mine[folder] {
					res.undo = append(res.undo, func() { os.RemoveAll(filepath.Join(home, "skills", folder)) })
				}
			}
			if !mine[folder] {
				return nil
			}
		}
		rel = filepath.FromSlash(rel)
		if err := into.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
			return err
		}
		into.Remove(rel) // a file the checkout made
		f, err := into.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fs.FileMode(h.Mode)&0o777|0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, r)
		return errors.Join(err, f.Close())
	})
}

// quoted is s as it stands inside a JSON string.
func quoted(s string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(s)
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(b.String()), `"`), `"`)
}

// movePaths gives the restored team's files the new folder where they name
// the old one: the .rig-roll paths in tasks, state and the Lead's messages,
// and the folder each Pi session was made in, which is the only one Pi finds
// it from (design 4.6).
func movePaths(dir string, old []string, now string) error {
	slices.SortFunc(old, func(a, b string) int { return len(b) - len(a) }) // /private/tmp/x before /tmp/x
	var pairs []string
	for _, o := range slices.Compact(old) {
		if o == "" {
			continue
		}
		pairs = append(pairs, quoted(filepath.Join(o, ".rig-roll")), quoted(filepath.Join(now, ".rig-roll")))
	}
	paths := strings.NewReplacer(pairs...)
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			// The worktrees hold the project's files, not the team's.
			if rel == "work" || rel == "tasks" {
				return fs.SkipDir
			}
			return nil
		}
		top, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
		named := rel == "state.json" || top == "items" || top == "lead-mail"
		if !d.Type().IsRegular() || !named && !strings.HasSuffix(rel, ".jsonl") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var next []byte
		if named {
			next = []byte(paths.Replace(string(b)))
		} else {
			next = moveSession(b, old, now)
		}
		if bytes.Equal(b, next) {
			return nil
		}
		return os.WriteFile(p, next, 0o600)
	})
}

// moveSession gives a session file's first line the new folder. Any other
// file is given back as it is.
func moveSession(b []byte, old []string, now string) []byte {
	line, rest, ok := bytes.Cut(b, []byte("\n"))
	var head struct{ Type, Cwd string }
	if !ok || json.Unmarshal(line, &head) != nil || head.Type != "session" {
		return b
	}
	for _, o := range old {
		if o == "" || head.Cwd != o && !strings.HasPrefix(head.Cwd, o+string(filepath.Separator)) {
			continue
		}
		next := bytes.Replace(line, []byte(`"cwd":"`+quoted(head.Cwd)+`"`), []byte(`"cwd":"`+quoted(now+head.Cwd[len(o):])+`"`), 1)
		return append(append(next, '\n'), rest...)
	}
	return b
}

// Package backup saves a whole team to one file and restores it (design
// 4.11): the team's own folder, the skills the owner added for it, and the
// project's git branches and worktrees. The file is a gzipped tar:
// manifest.json, team/…, skills/…, git.pack, end. Gzip's own checksum
// covers all of it, so a file cut short or changed is refused.
package backup

import (
	"archive/tar"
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
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/worktree"
)

// Team is the registry's entry for the team.
type Team struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Project string `json:"project"`
	Created string `json:"created"`
}

// Manifest is the file's first entry.
type Manifest struct {
	Format      int      `json:"format"` // the saved files' format (factory.FileFormat)
	Made        string   `json:"made"`
	Team        Team     `json:"team"`
	RealProject string   `json:"realProject"` // Team.Project without links
	Git         *Git     `json:"git,omitempty"`
	SignIns     []string `json:"signIns,omitempty"`  // model providers to sign in to
	Packages    []string `json:"packages,omitempty"` // to install again
	Warnings    []string `json:"warnings,omitempty"` // what is not in the file
}

// Git is what the file holds of the repository; the objects are git.pack.
type Git struct {
	Branch    string                   `json:"branch,omitempty"` // the checkout's, "" when detached
	Head      string                   `json:"head"`
	Refs      map[string]string        `json:"refs"`
	Worktrees map[string]worktree.Snap `json:"worktrees"` // by folder under .rig-roll
	Shallow   string                   `json:"shallow,omitempty"`
}

const (
	manifestName = "manifest.json"
	packName     = "git.pack"
	endName      = "end"
	marker       = "restoring" // in .rig-roll while a restore is under way
)

// out says whether a path under .rig-roll stays out of the file: what a
// restore builds again, what belongs to this computer, and sign-ins.
func out(rel string, dir bool) bool {
	parts := strings.Split(rel, "/")
	name := parts[len(parts)-1]
	if name == ".git" {
		return true
	}
	if dir {
		return len(parts) == 1 && (name == "check" || name == "look" || name == "tasks" || name == "work" || name == "run" || strings.HasSuffix(name, "-scratch")) ||
			len(parts) == 2 && parts[0] == "backups" && strings.HasPrefix(name, "format-") ||
			rel == "mocks/.impeccable/live"
	}
	switch name {
	case "auth.json", "models.json":
		return true
	}
	if rel == "hub.lock" || rel == marker || strings.HasSuffix(name, ".tmp") {
		return true
	}
	// Of the agents' logs only what the page shows again is kept, not Pi's
	// raw output and errors.
	return len(parts) > 2 && slices.Contains(parts[:len(parts)-1], "agents") &&
		(parts[0] == "logs" || parts[0] == "retired") &&
		(strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, ".log")) && !strings.Contains(name, ".events-")
}

// frozen are read while the team changes nothing: its state, tasks,
// messages, notes, definition, decisions and schedules.
var frozen = []string{"state.json", "items", "lead-mail", "notes", "factory", "decisions.jsonl", "schedules.json"}

type file struct {
	b    []byte
	mode fs.FileMode
}

// read is a file as the file to save takes it: an append-only log ends at
// its last whole line.
func read(p string) (file, error) {
	info, err := os.Lstat(p)
	if err != nil {
		return file{}, err
	}
	b, err := os.ReadFile(p)
	if strings.HasSuffix(p, ".jsonl") {
		b = b[:bytes.LastIndexByte(b, '\n')+1]
	}
	return file{b, info.Mode().Perm()}, err
}

// walk gives every file under dir/root that goes into the save.
func walk(dir, root string, each func(rel string) error) error {
	return filepath.WalkDir(filepath.Join(dir, root), func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // tidied away meanwhile
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); rel == "." {
			return nil
		}
		if out(rel, d.IsDir()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() { // no links: they point at this computer
			return each(rel)
		}
		return nil
	})
}

// Save writes the team to target, which only its owner can read. hold runs
// what it is given while the team writes nothing; home is rig-roll's own
// folder, for the added skills. The team goes on meanwhile.
func Save(team Team, home, target string, hold func(func())) (_ *Manifest, err error) {
	dir := factory.StateDir(team.Project)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("The team's folder %s is not there.", dir)
	}
	if target, err = filepath.Abs(target); err != nil {
		return nil, err
	}
	if worktree.Inside(dir, target) {
		return nil, fmt.Errorf("Save the file outside the team's folder %s.", dir)
	}
	if info, err := os.Stat(target); err == nil && info.IsDir() {
		return nil, fmt.Errorf("%s is a folder. Name a file.", target)
	}
	isGit := worktree.IsRepo(team.Project)
	if isGit && !worktree.Top(team.Project) {
		return nil, fmt.Errorf("%s is a folder inside a git repository, not its top folder. rig-roll cannot save such a team.", team.Project)
	}

	kept := map[string]file{}
	hold(func() {
		for _, root := range frozen {
			if err != nil {
				return
			}
			err = walk(dir, root, func(rel string) error {
				f, err := read(filepath.Join(dir, filepath.FromSlash(rel)))
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				kept[rel] = f
				return err
			})
		}
	})
	if err != nil {
		return nil, err
	}

	m := &Manifest{Format: factory.FileFormat, Made: time.Now().UTC().Format(time.RFC3339), Team: team, RealProject: team.Project}
	if r, err := filepath.EvalSymlinks(team.Project); err == nil {
		m.RealProject = r
	}
	needs, err := factory.Needs(team.Project, kept["state.json"].b)
	if err != nil {
		return nil, err
	}
	m.SignIns, m.Packages = needs.Providers, needs.Packages

	tmp, err := os.CreateTemp(filepath.Dir(target), ".rig-roll-save-*") // mode 0600
	if err != nil {
		return nil, fmt.Errorf("The file cannot be written: %w", err)
	}
	defer func() {
		tmp.Close()
		os.Remove(tmp.Name())
	}()
	var pack *os.File
	if isGit {
		if pack, err = os.CreateTemp(filepath.Dir(target), ".rig-roll-pack-*"); err != nil {
			return nil, err
		}
		defer func() {
			pack.Close()
			os.Remove(pack.Name())
		}()
		if m.Git, err = saveGit(team.Project, pack); err != nil {
			return nil, fmt.Errorf("The project's git branches could not be saved: %w", err)
		}
		m.Warnings = gitWarnings(team.Project)
		for rel, snap := range m.Git.Worktrees {
			for _, folder := range snap.Skipped {
				m.Warnings = append(m.Warnings, fmt.Sprintf("Not in the file: %s, a git repository of its own.", path.Join(".rig-roll", rel, folder)))
			}
		}
	} else {
		m.Warnings = []string{"The project's own files are not in the file: the folder is not a git repository."}
	}

	zw, _ := gzip.NewWriterLevel(tmp, gzip.BestSpeed)
	tw := tar.NewWriter(zw)
	add := func(name string, f file) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: int64(f.mode), Size: int64(len(f.b)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err := tw.Write(f.b)
		return err
	}
	head, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	if err := add(manifestName, file{head, 0o600}); err != nil {
		return nil, err
	}
	for rel, f := range kept {
		if err := add("team/"+rel, f); err != nil {
			return nil, err
		}
	}
	// copyFile puts a file under base into the tar; one gone meanwhile is left.
	copyFile := func(base, rel, as string) error {
		f, err := read(filepath.Join(base, filepath.FromSlash(rel)))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return add(as, f)
	}
	err = walk(dir, ".", func(rel string) error {
		if _, ok := kept[rel]; ok || slices.Contains(frozen, strings.SplitN(rel, "/", 2)[0]) {
			return nil
		}
		return copyFile(dir, rel, "team/"+rel)
	})
	if err != nil {
		return nil, err
	}
	for _, folder := range needs.Skills {
		base := filepath.Join(home, "skills")
		err := walk(base, folder, func(rel string) error { return copyFile(base, rel, path.Join("skills", rel)) })
		if err != nil {
			return nil, err
		}
	}
	if pack != nil {
		size, err := pack.Seek(0, io.SeekEnd)
		if err != nil {
			return nil, err
		}
		if _, err := pack.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		if err := tw.WriteHeader(&tar.Header{Name: packName, Mode: 0o600, Size: size, Typeflag: tar.TypeReg}); err != nil {
			return nil, err
		}
		if _, err := io.Copy(tw, pack); err != nil {
			return nil, err
		}
	}
	if err := add(endName, file{mode: 0o600}); err != nil {
		return nil, err
	}
	for _, close := range []func() error{tw.Close, zw.Close, tmp.Sync, tmp.Close} {
		if err := close(); err != nil {
			return nil, fmt.Errorf("The file could not be written: %w", err)
		}
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return nil, err
	}
	return m, nil
}

// saveGit writes the pack and says what it holds. The worktrees are read
// first: a task that ends meanwhile commits its work to its branch, which
// the refs read after it then hold.
func saveGit(project string, pack io.Writer) (*Git, error) {
	dir := factory.StateDir(project)
	g := &Git{Worktrees: map[string]worktree.Snap{}}
	folders := []string{"work"}
	tasks, err := os.ReadDir(filepath.Join(dir, "tasks"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, t := range tasks {
		folders = append(folders, "tasks/"+t.Name())
	}
	for _, rel := range folders {
		at := filepath.Join(dir, filepath.FromSlash(rel))
		if !worktree.IsTask(project, at) {
			continue
		}
		s, err := worktree.Snapshot(at)
		if err != nil {
			if !worktree.IsTask(project, at) {
				continue // its task ended
			}
			return nil, fmt.Errorf("%s: %w", at, err)
		}
		g.Worktrees[rel] = s
	}
	if g.Branch, g.Head, err = worktree.HeadOf(project); err != nil {
		return nil, err
	}
	if g.Refs, err = worktree.Refs(project); err != nil {
		return nil, err
	}
	ids := []string{g.Head}
	for _, s := range g.Worktrees {
		// The branch as its worktree was read: a later commit would look
		// like work taken back.
		if s.Branch != "" {
			g.Refs["refs/heads/"+s.Branch] = s.Head
		}
		ids = append(ids, s.Objects()...)
	}
	for _, id := range g.Refs {
		ids = append(ids, id)
	}
	if p, err := worktree.ShallowFile(project); err == nil {
		b, _ := os.ReadFile(p)
		g.Shallow = string(b)
	}
	slices.Sort(ids)
	return g, worktree.Pack(project, slices.Compact(ids), pack)
}

func gitWarnings(project string) []string {
	var w []string
	if files, err := worktree.Uncommitted(project); err == nil && len(files) > 0 {
		w = append(w, fmt.Sprintf("Changes in %s that are not committed are not in the file (%d files). Work in the tasks' folders is.", project, len(files)))
	}
	if _, err := os.Stat(filepath.Join(project, ".gitmodules")); err == nil {
		w = append(w, "The files of git submodules are not in the file.")
	}
	if b, _ := os.ReadFile(filepath.Join(project, ".gitattributes")); strings.Contains(string(b), "filter=lfs") {
		w = append(w, "The files git LFS keeps are not in the file.")
	}
	return w
}

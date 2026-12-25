package factory

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rigroll/internal/worktree"
)

// The fence around the owner's checkout. Pi's tool_call hook asks Guard
// before every edit, write and shell command (rigroll-tools.ts). It stops
// mistakes; it is not a sandbox, since a shell can get round it.
//
// Two places are read only for a member: the checkout of a git project
// (all of it but the member's own folders), and every project folder that a
// linked team passed work from (State.LinkedFolders).

type fence struct {
	root   string   // the checkout; "" when the project is not a git repository
	given  string   // the project folder as the owner named it
	data   string   // .rig-roll
	cwd    string   // the folder the member's Pi runs in
	work   string   // where the member works: named in a refusal
	open   []string // what the member may write to inside a read-only folder
	linked []string
}

// fenceFor is the fence for one copy, as it stands now. Call with f.mu held.
func (f *Factory) fenceFor(m *Member) fence {
	m.mu.Lock()
	cwd, current := m.dir, m.current
	m.mu.Unlock()
	fc := fence{given: f.Project, data: f.dir, cwd: cwd, linked: f.st.LinkedFolders}
	it := f.items[current]
	fc.work = cwd
	if w := f.workOf(it); it != nil && w != f.work {
		fc.work = w
	}
	if fc.cwd == "" {
		fc.cwd = fc.work
	}
	if f.git {
		f.checkout.once.Do(func() { f.checkout.root = worktree.Root(f.Project) })
		fc.root = f.checkout.root
	} else {
		fc.open = append(fc.open, f.Project)
	}
	fc.open = append(fc.open, fc.work, f.scratchOf(m), f.mocksDir())
	if fc.root == "" || !same(fc.cwd, fc.root) {
		fc.open = append(fc.open, fc.cwd)
	}
	if current != "" {
		fc.open = append(fc.open, f.convDir(current))
	}
	// The task whose worktree the Pi runs in, should a side message have
	// moved current elsewhere.
	if filepath.Dir(fc.cwd) == filepath.Join(f.dir, "tasks") {
		fc.open = append(fc.open, f.convDir(filepath.Base(fc.cwd)))
	}
	return fc
}

// Guard says why a member's call may not run, in words the member can act
// on, or "" when it may.
func (f *Factory) Guard(copyName, tool, path, command string) string {
	f.mu.Lock()
	m := f.member(copyName)
	if m == nil {
		f.mu.Unlock()
		return ""
	}
	fc := f.fenceFor(m)
	reads := f.webReader(m)
	f.mu.Unlock()
	if reads && slices.Contains([]string{"edit", "write", "bash", "powershell"}, tool) {
		return noWebWrites
	}
	switch tool {
	case "edit", "write":
		return fc.file(path)
	case "bash", "powershell":
		why, _ := fc.shell(command)
		if why == noPush {
			why = f.Named(why)
		}
		return why
	}
	return ""
}

const (
	onlyByMerge = "rig-roll did not allow this: the owner's checkout changes only by the owner's merge."
	readOnly    = "rig-roll did not allow this: %s is another team's project folder, which your team may read but not change."
)

// file judges the path of an edit or a write, read as Pi reads it.
func (fc fence) file(path string) string {
	if path == "" {
		return ""
	}
	p := realPath(absPath(fc.cwd, path))
	if fc.isOpen(p) {
		return ""
	}
	if dir := fc.linkedOver(p); dir != "" {
		return strings.Replace(readOnly, "%s", dir, 1) + " Your own work goes in your worktree: " + fc.work
	}
	if fc.root == "" || !inside(fc.root, p) {
		return ""
	}
	rel, err := filepath.Rel(realPath(fc.root), p)
	if err != nil || strings.HasPrefix(rel, "..") {
		rel = filepath.Base(p)
	}
	if inside(fc.data, p) {
		// Another task's worktree holds the same file; rig-roll's own
		// files have none.
		in, err := filepath.Rel(realPath(fc.data), p)
		parts := strings.Split(filepath.ToSlash(in), "/")
		switch {
		case err == nil && len(parts) > 2 && parts[0] == "tasks":
			rel = filepath.Join(parts[2:]...)
		case err == nil && len(parts) > 1 && parts[0] == "work":
			rel = filepath.Join(parts[1:]...)
		default:
			return onlyByMerge + " " + p + " is rig-roll's own. Write in your worktree: " + fc.work
		}
	}
	return onlyByMerge + " The same file in your worktree is " + filepath.Join(fc.work, rel) + " : go on there."
}

// absPath is path as Pi's file tools take it: ~ and file:// expanded, a
// relative one from the member's folder, and .. cleaned away.
func absPath(cwd, path string) string {
	if strings.HasPrefix(path, "file://") {
		if u, err := url.Parse(path); err == nil {
			path = u.Path
		}
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = home + path[1:]
		}
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	return filepath.Clean(path)
}

// realPath follows the links in an absolute path, also a link whose target
// is not there yet; what does not exist stays as written.
func realPath(p string) string {
	for hops := 0; hops < 40; hops++ {
		done := filepath.VolumeName(p) + string(filepath.Separator)
		rest := strings.Split(strings.TrimPrefix(p, done), string(filepath.Separator))
		followed := false
		for i, part := range rest {
			next := filepath.Join(done, part)
			to, err := os.Readlink(next)
			if err != nil {
				done = next
				continue
			}
			if !filepath.IsAbs(to) {
				to = filepath.Join(done, to)
			}
			p, followed = filepath.Join(append([]string{to}, rest[i+1:]...)...), true
			break
		}
		if !followed {
			return done
		}
	}
	return p
}

// inside reports whether p is dir or under it. Folders are compared as
// files, so another spelling of the same folder counts (case, /private).
func inside(dir, p string) bool {
	dir = realPath(filepath.Clean(dir))
	di, derr := os.Stat(dir)
	for a := p; ; a = filepath.Dir(a) {
		if a == dir {
			return true
		}
		if ai, err := os.Stat(a); err == nil && derr == nil && os.SameFile(di, ai) {
			return true
		}
		if filepath.Dir(a) == a {
			return false
		}
	}
}

func same(a, b string) bool {
	a, b = realPath(filepath.Clean(a)), realPath(filepath.Clean(b))
	return inside(a, b) && inside(b, a)
}

func (fc fence) isOpen(p string) bool {
	for _, d := range fc.open {
		if d != "" && inside(d, p) {
			return true
		}
	}
	return false
}

func (fc fence) linkedOver(p string) string {
	for _, d := range fc.linked {
		if inside(d, p) {
			return d
		}
	}
	return ""
}

// inCheckout reports whether p is one of the checkout's own files: not
// rig-roll's, and not in a folder that is the member's.
func (fc fence) inCheckout(p string) bool {
	return fc.root != "" && inside(fc.root, p) && !inside(fc.data, p) && !fc.isOpen(p)
}

// keepLinked remembers a linked team's project folder.
func (f *Factory) keepLinked(folder string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if folder != "" && !contains(f.st.LinkedFolders, folder) {
		f.st.LinkedFolders = append(append([]string(nil), f.st.LinkedFolders...), folder)
		f.saveState()
	}
}

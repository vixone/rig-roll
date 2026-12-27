package offered

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// OwnExt is one Pi extension of the owner's own: a package his Pi's settings
// list, or a file or folder in its extensions folder. Only its extensions are
// loaded, never its skills.
type OwnExt struct {
	ID    string // npm:<name>, git:<host>/<path>, or the path
	Name  string
	From  string   // where it comes from, as the page says it
	Root  string   // its folder, or the file itself
	Files []string // what Pi is given with -e
}

// listed is one entry of the packages in a Pi folder's settings.json.
type listed struct {
	Source     string    `json:"source"`
	Extensions *[]string `json:"extensions"`
	Autoload   *bool     `json:"autoload"`
}

// settings reads what a Pi folder's settings.json lists. A field that reads
// wrong leaves the others.
func settings(base string) (packages []listed, extensions []string) {
	var st struct {
		Packages   []json.RawMessage `json:"packages"`
		Extensions []string          `json:"extensions"`
	}
	if raw, err := os.ReadFile(filepath.Join(base, "settings.json")); err == nil {
		json.Unmarshal(raw, &st)
	}
	for _, p := range st.Packages {
		var o listed
		if json.Unmarshal(p, &o.Source) != nil {
			json.Unmarshal(p, &o)
		}
		packages = append(packages, o)
	}
	return packages, st.Extensions
}

// Own lists the extensions that the Pi of the folder agentDir loads for every
// project, but those rig-roll offers itself (Extras). It only reads.
func Own(agentDir string) []OwnExt {
	var out []OwnExt
	add := func(e OwnExt) {
		for _, x := range Extras {
			// An offered package has its own row, under Extras.
			if e.Name == x.Name || filepath.Base(e.Root) == x.Name {
				return
			}
		}
		if len(e.Files) > 0 && !slices.ContainsFunc(out, func(o OwnExt) bool { return o.ID == e.ID }) {
			out = append(out, e)
		}
	}
	packages, extensions := settings(agentDir)
	for _, o := range packages {
		if o.Autoload != nil && !*o.Autoload && o.Extensions == nil {
			continue
		}
		add(ownPackage(agentDir, strings.TrimSpace(o.Source), o.Extensions))
	}
	// Of the patterns in settings, those that switch a found file off or on.
	var over []string
	for _, p := range extensions {
		if p != "" && strings.ContainsAny(p[:1], "!+-") {
			over = append(over, p)
		}
	}
	dir := filepath.Join(agentDir, "extensions")
	one := func(p string, files []string) {
		add(OwnExt{ID: p, Name: strings.TrimSuffix(strings.TrimSuffix(filepath.Base(p), ".ts"), ".js"),
			From: "your Pi's extensions folder", Root: p, Files: applyPatterns(files, over, agentDir)})
	}
	if files := entryFiles(dir); files != nil {
		one(dir, files)
		return out
	}
	for _, p := range children(dir) {
		switch {
		case isDir(p):
			one(p, entryFiles(p))
		case isScript(p):
			one(p, []string{p})
		}
	}
	return out
}

// ownPackage reads one package of the settings; with nothing to load it has no
// Files.
func ownPackage(agentDir, src string, filter *[]string) OwnExt {
	var e OwnExt
	root := packageDir(agentDir, src)
	if root == "" {
		return e
	}
	local := false
	switch {
	case strings.HasPrefix(src, "npm:"):
		rel, _ := filepath.Rel(filepath.Join(agentDir, "npm", "node_modules"), root)
		e.ID = "npm:" + filepath.ToSlash(rel)
	case isGit(src):
		rel, _ := filepath.Rel(filepath.Join(agentDir, "git"), root)
		e.ID = "git:" + filepath.ToSlash(rel)
	default:
		e.ID, local = root, true
	}
	var pkg struct {
		Name    string                     `json:"name"`
		Version string                     `json:"version"`
		Pi      map[string]json.RawMessage `json:"pi"`
	}
	if raw, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
		json.Unmarshal(raw, &pkg)
	}
	e.Name, e.Root = path.Base(pkg.Name), root
	if pkg.Name == "" {
		e.Name = filepath.Base(root)
	}
	switch {
	case strings.HasPrefix(e.ID, "npm:"):
		e.From = strings.TrimSpace(e.ID+" "+pkg.Version) + " · from your Pi"
	case isGit(src):
		e.From = e.ID + " · from your Pi"
	default:
		e.From = tilde(root) + " · a folder your Pi loads"
	}
	if isFile(root) {
		e.Name = strings.TrimSuffix(strings.TrimSuffix(filepath.Base(root), ".ts"), ".js")
		if isScript(root) {
			e.Files = []string{root}
		}
		return e
	}
	var listed []string
	manifest, resources := false, false
	for _, kind := range []string{"extensions", "skills", "prompts", "themes"} {
		if raw, ok := pkg.Pi[kind]; ok {
			resources = true
			if kind == "extensions" {
				manifest = json.Unmarshal(raw, &listed) == nil
			}
		}
	}
	var files []string
	switch {
	case manifest:
		files = manifestFiles(root, listed)
	case resources:
		// A manifest without extensions has none.
	case isDir(filepath.Join(root, "extensions")):
		files = autoFiles(filepath.Join(root, "extensions"))
	case local && !isDir(filepath.Join(root, "skills")) && !isDir(filepath.Join(root, "prompts")) && !isDir(filepath.Join(root, "themes")):
		files = entryFiles(root)
	}
	if filter != nil {
		if len(*filter) == 0 {
			files = nil
		} else {
			files = applyPatterns(files, *filter, root)
		}
	}
	e.Files = files
	return e
}

// manifestFiles are the files a package.json's pi.extensions names.
// shortcut: a ** in a pattern matches one folder only.
func manifestFiles(root string, entries []string) []string {
	var all, over []string
	for _, entry := range entries {
		if entry == "" {
			continue
		}
		if strings.ContainsAny(entry[:1], "!+-") {
			over = append(over, entry)
			continue
		}
		matches := []string{filepath.Join(root, filepath.FromSlash(entry))}
		if strings.ContainsAny(entry, "*?[") {
			matches, _ = filepath.Glob(matches[0])
		}
		for _, m := range matches {
			switch {
			case isDir(m):
				all = append(all, autoFiles(m)...)
			case isFile(m):
				all = append(all, m)
			}
		}
	}
	return applyPatterns(all, over, root)
}

// entryFiles are what a folder names as its extensions: its package.json's, or
// its index file.
func entryFiles(dir string) []string {
	var pkg struct {
		Pi struct {
			Extensions []string `json:"extensions"`
		} `json:"pi"`
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil && json.Unmarshal(raw, &pkg) == nil {
		var out []string
		for _, e := range pkg.Pi.Extensions {
			if p := filepath.Join(dir, filepath.FromSlash(e)); isFile(p) {
				out = append(out, p)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	for _, name := range []string{"index.ts", "index.js"} {
		if p := filepath.Join(dir, name); isFile(p) {
			return []string{p}
		}
	}
	return nil
}

// autoFiles are the extensions Pi finds in a folder of them.
func autoFiles(dir string) []string {
	if files := entryFiles(dir); files != nil {
		return files
	}
	var out []string
	for _, p := range children(dir) {
		switch {
		case isDir(p):
			out = append(out, entryFiles(p)...)
		case isScript(p):
			out = append(out, p)
		}
	}
	return out
}

// applyPatterns is Pi's filter: plain patterns include, ! excludes, + adds a
// path back and - takes one away.
func applyPatterns(files, patterns []string, base string) []string {
	var in, not, plus, minus []string
	for _, p := range patterns {
		switch {
		case strings.HasPrefix(p, "!"):
			not = append(not, p[1:])
		case strings.HasPrefix(p, "+"):
			plus = append(plus, p[1:])
		case strings.HasPrefix(p, "-"):
			minus = append(minus, p[1:])
		default:
			in = append(in, p)
		}
	}
	match := func(file string, patterns []string) bool {
		rel, err := filepath.Rel(base, file)
		if err != nil {
			rel = file
		}
		return slices.ContainsFunc(patterns, func(p string) bool {
			p = strings.TrimPrefix(p, "./")
			for _, s := range []string{filepath.ToSlash(rel), filepath.Base(file), filepath.ToSlash(file)} {
				if ok, _ := path.Match(p, s); ok || p == s {
					return true
				}
			}
			return false
		})
	}
	var out []string
	for _, f := range files {
		on := (len(in) == 0 || match(f, in)) && !match(f, not)
		if (on || match(f, plus)) && !match(f, minus) {
			out = append(out, f)
		}
	}
	return out
}

// children are the entries of a folder a Pi looks at.
func children(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") && e.Name() != "node_modules" {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func isScript(p string) bool {
	return isFile(p) && (strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".js"))
}

func tilde(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + filepath.ToSlash(p[len(home):])
	}
	return p
}

func isGit(src string) bool {
	return strings.HasPrefix(src, "git:") || strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "ssh://")
}

// gitDir is <host>/<path> of a git source, as Pi keeps its checkout under
// git/, or "".
func gitDir(src string) string {
	s := strings.TrimPrefix(src, "git:")
	if _, rest, ok := strings.Cut(s, "://"); ok {
		s = rest
	}
	host, p, ok := strings.Cut(s, "/")
	if at := strings.LastIndex(host, "@"); at >= 0 {
		host = host[at+1:]
	}
	if h, first, scp := strings.Cut(host, ":"); scp { // git@host:user/repo
		host = h
		if strings.Trim(first, "0123456789") != "" { // not a port
			p, ok = strings.TrimSuffix(first+"/"+p, "/"), true
		}
	}
	p, _, _ = strings.Cut(p, "@") // a ref
	p = strings.TrimSuffix(strings.Trim(p, "/"), ".git")
	if !ok || host == "" || p == "" || strings.Contains(host+"/"+p, "..") {
		return ""
	}
	return filepath.Join(host, filepath.FromSlash(p))
}

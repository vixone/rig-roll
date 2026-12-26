// Package offered is the packages of others that rig-roll offers but does not
// ship: where each is found, and its install on the owner's click into
// rig-roll's own folder, <home>/offered/<extra>. Each extra has a folder of
// its own, so a package never loads for a member that did not ask for it.
package offered

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"rigroll/internal/pirun"
	"rigroll/internal/platform"
)

// Extra is one offered package and what the page says about it.
type Extra struct {
	ID, Title     string
	Name, Version string // the package as the page names it, and the version rig-roll was tested with
	Source        string // what Pi installs, the version fixed
	About         string // who it is by, its licence and size
	Before, After string // the row before and after the install
}

const (
	webVersion    = "0.49.0"
	designVersion = "0.8.0"
)

// Extras are the offered packages, by the extra that needs each.
var Extras = []Extra{
	{ID: "design", Title: "Mock pages", Name: "pi-impeccable", Version: designVersion,
		Source: "npm:@herbertgao/pi-impeccable@" + designVersion,
		About:  "pi-impeccable " + designVersion + " (Impeccable by Paul Bakaus), Apache-2.0, about 2 MB",
		Before: "The Lead makes mock pages you pick from in your browser, with the Impeccable design skill. Its first use downloads a small engine.",
		After:  "The Lead can make mock pages for you to pick from."},
	{ID: "web", Title: "Web search", Name: "pi-web-access", Version: webVersion,
		Source: "npm:pi-web-access@" + webVersion,
		About:  "pi-web-access " + webVersion + " by Nico Bailon, MIT, about 70 MB with what it needs",
		Before: "Members with web search can search the web and read pages as text. Free search, no key needed; this computer must be online.",
		After:  "Members with web search can search the web and read pages."},
}

// Get is the offered package of an extra.
func Get(id string) (Extra, bool) {
	for _, e := range Extras {
		if e.ID == id {
			return e, true
		}
	}
	return Extra{}, false
}

// Find looks for an extra's package among those the settings of a Pi folder
// list. It gives what a member's Pi loads (web: the package's folder, design:
// the skill's folder) and the version there, or "". It only reads.
func Find(id, agentDir string) (path, version string) {
	for _, src := range packages(agentDir) {
		dir := packageDir(agentDir, src)
		if dir == "" {
			continue
		}
		var pkg struct {
			Version string `json:"version"`
			Pi      struct {
				Extensions []string `json:"extensions"`
				Skills     []string `json:"skills"`
			} `json:"pi"`
		}
		raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
		if err == nil {
			err = json.Unmarshal(raw, &pkg)
		}
		switch id {
		case "web":
			if err != nil || filepath.Base(dir) != "pi-web-access" || len(pkg.Pi.Extensions) == 0 {
				continue
			}
			for _, e := range pkg.Pi.Extensions {
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(e))); err != nil {
					return "", ""
				}
			}
			return dir, pkg.Version
		case "design":
			if skill := impeccableIn(dir, pkg.Pi.Skills); skill != "" {
				return skill, pkg.Version
			}
		}
	}
	return "", ""
}

// packages are the package sources a Pi folder's settings list.
func packages(base string) []string {
	raw, err := os.ReadFile(filepath.Join(base, "settings.json"))
	if err != nil {
		return nil
	}
	var st struct {
		Packages []json.RawMessage `json:"packages"`
	}
	if json.Unmarshal(raw, &st) != nil {
		return nil
	}
	var out []string
	for _, p := range st.Packages {
		var src string
		if json.Unmarshal(p, &src) != nil {
			var o struct {
				Source string `json:"source"`
			}
			json.Unmarshal(p, &o)
			src = o.Source
		}
		out = append(out, src)
	}
	return out
}

// packageDir is where Pi keeps a package named in its settings.
func packageDir(base, src string) string {
	src = strings.TrimSpace(src)
	switch {
	case strings.HasPrefix(src, "npm:"):
		name := strings.TrimPrefix(src, "npm:")
		if i := strings.LastIndex(name, "@"); i > 0 {
			name = name[:i] // a fixed version
		}
		if name == "" || strings.Contains(name, "..") {
			return ""
		}
		return filepath.Join(base, "npm", "node_modules", filepath.FromSlash(name))
	case isGit(src):
		if d := gitDir(src); d != "" {
			return filepath.Join(base, "git", d)
		}
		return ""
	case strings.HasPrefix(src, "~/"):
		home, _ := os.UserHomeDir()
		return filepath.Join(home, src[2:])
	case filepath.IsAbs(src):
		return src
	case src != "" && !strings.Contains(src, ":"):
		return filepath.Join(base, src) // a path from the settings' folder
	}
	return ""
}

// impeccableIn is the impeccable skill's folder in a package, or "".
func impeccableIn(dir string, skills []string) string {
	if len(skills) == 0 {
		skills = []string{"skills"}
	}
	isFile := func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && !st.IsDir()
	}
	for _, s := range skills {
		root := filepath.Join(dir, filepath.FromSlash(s))
		for _, d := range []string{filepath.Join(root, "impeccable"), root} {
			if filepath.Base(d) == "impeccable" && isFile(filepath.Join(d, "SKILL.md")) && isFile(filepath.Join(d, "scripts", "impeccable")) {
				return d
			}
		}
	}
	return ""
}

// installMost is the longest one install may take.
const installMost = 5 * time.Minute

// Store holds what rig-roll installed on this computer, for every team.
type Store struct {
	dir     string
	changed func(id string, files bool)
	ctx     context.Context
	stop    context.CancelFunc
	wg      sync.WaitGroup

	mu     sync.Mutex
	busy   map[string]bool
	failed map[string]string // the last line of the last failed install
}

// NewStore is the store of rig-roll's folder home. changed is told when an
// operation on an extra begins, and when it has ended, with files true when
// what is installed may have changed.
func NewStore(home string, changed func(id string, files bool)) *Store {
	if changed == nil {
		changed = func(string, bool) {}
	}
	ctx, stop := context.WithCancel(context.Background())
	return &Store{dir: filepath.Join(home, "offered"), changed: changed, ctx: ctx, stop: stop, busy: map[string]bool{}, failed: map[string]string{}}
}

// Find is rig-roll's own copy of an extra, as Find; a nil store has none.
func (s *Store) Find(id string) (path, version string) {
	if s == nil {
		return "", ""
	}
	return Find(id, filepath.Join(s.dir, id))
}

// Status says whether an install runs now, and why the last one failed.
func (s *Store) Status(id string) (installing bool, failure string) {
	if s == nil {
		return false, ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy[id], s.failed[id]
}

// Start begins an install and returns at once.
func (s *Store) Start(id string) error {
	e, err := s.begin(id)
	if err != nil {
		return err
	}
	s.changed(id, false)
	go s.run(e)
	return nil
}

// Install installs an extra and returns when it has ended.
func (s *Store) Install(id string) error {
	e, err := s.begin(id)
	if err != nil {
		return err
	}
	s.changed(id, false)
	return s.run(e)
}

// Remove takes rig-roll's copy of an extra away.
func (s *Store) Remove(id string) error {
	e, err := s.begin(id)
	if err != nil {
		return err
	}
	defer s.wg.Done()
	// Renamed first: a folder half deleted never counts as installed.
	old := filepath.Join(s.dir, "."+e.ID+".old")
	os.RemoveAll(old)
	err = os.Rename(filepath.Join(s.dir, e.ID), old)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err == nil {
		err = os.RemoveAll(old)
	}
	s.mu.Lock()
	delete(s.busy, id)
	s.mu.Unlock()
	s.changed(id, true)
	return err
}

// Close stops the installs under way and waits for them.
func (s *Store) Close() {
	s.mu.Lock()
	s.stop()
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *Store) begin(id string) (Extra, error) {
	e, ok := Get(id)
	if !ok {
		return e, fmt.Errorf("rig-roll offers no package for %q; it offers web and design.", id)
	}
	if s == nil {
		return e, errors.New("rig-roll cannot install packages here.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return e, errors.New("rig-roll is stopping.")
	}
	if s.busy[id] {
		return e, fmt.Errorf("%s is being installed now.", e.Title)
	}
	s.busy[id] = true
	delete(s.failed, id)
	s.wg.Add(1)
	return e, nil
}

func (s *Store) run(e Extra) error {
	defer s.wg.Done()
	err := s.install(e)
	s.mu.Lock()
	delete(s.busy, e.ID)
	if err != nil {
		s.failed[e.ID] = err.Error()
	}
	s.mu.Unlock()
	s.changed(e.ID, err == nil)
	return err
}

// install has Pi install the package in a folder of its own, and puts that
// folder in place only when the package is there.
func (s *Store) install(e Extra) error {
	staging := filepath.Join(s.dir, "."+e.ID+".new")
	os.RemoveAll(staging)
	defer os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(s.ctx, installMost)
	defer cancel()
	pi := pirun.Command()
	cmd := exec.CommandContext(ctx, pi[0], append(pi[1:], "--agent-dir", staging, "install", e.Source)...)
	cmd.Dir = s.dir
	// Pi runs npm: stopping it stops npm too.
	platform.Group(cmd)
	cmd.Cancel = func() error { return platform.Kill(cmd) }
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		return fmt.Errorf("It took more than %d minutes and was stopped.", int(installMost.Minutes()))
	case ctx.Err() != nil:
		return errors.New("rig-roll stopped before it was done.")
	case err != nil:
		if line := lastLine(string(out)); line != "" {
			return errors.New(line)
		}
		return err
	}
	if p, _ := Find(e.ID, staging); p == "" {
		return errors.New("Pi ended without an error, but the package is not there.")
	}
	dest := filepath.Join(s.dir, e.ID)
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	return os.Rename(staging, dest)
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

// lastLine is the last line of a program's output with words in it, cut short
// when it is very long.
func lastLine(out string) string {
	lines := strings.FieldsFunc(ansi.ReplaceAllString(out, ""), func(r rune) bool { return r == '\n' || r == '\r' })
	for i := len(lines) - 1; i >= 0; i-- {
		if l := []rune(strings.TrimSpace(lines[i])); len(l) > 0 {
			if len(l) > 300 {
				return string(l[:300]) + "…"
			}
			return string(l)
		}
	}
	return ""
}

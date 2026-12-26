// Package ofs is rig-roll's reader and writer for team folders in the Open
// Factory Spec (OFS 0.1 and 0.2.0): it reads a team folder, checks it against the
// spec's schemas and rules, imports a folder as a team, and writes a team
// back out as a folder.
package ofs

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Problem describes one error in a factory tree.
type Problem struct {
	File    string // Relative to the factory root; empty for a tree-wide error.
	Message string
	// Hook is the setting a hook stands in, such as "hooks" or
	// "workerDefaults.hooks"; empty when the problem is not a hook.
	Hook string
}

// InvalidError lists the problems that prevented loading a factory.
type InvalidError struct {
	Problems []Problem
	// Unsupported: the folder follows the spec, but asks for hooks or
	// shared parts, which rig-roll cannot honour. Problems names each one.
	Unsupported bool
}

// HooksOnly: the folder is refused for its hooks and nothing else, so
// ImportWithoutHooks can still take it.
func (e *InvalidError) HooksOnly() bool {
	for _, p := range e.Problems {
		if p.Hook == "" {
			return false
		}
	}
	return e.Unsupported && len(e.Problems) != 0
}

// sharedAdvice ends the message of a folder with shared parts.
const sharedAdvice = "rig-roll does not fetch shared parts from another place. In this folder, write each shared part out in full where it is used, delete imports/ and every workers/@ folder, and then try again."

func (e *InvalidError) Error() string {
	var b strings.Builder
	shared := false
	if e.Unsupported {
		b.WriteString("This folder asks for things rig-roll cannot do, so it was not loaded. Take these out first:")
	} else {
		fmt.Fprintf(&b, "invalid OFS factory (%d problems)", len(e.Problems))
	}
	for _, p := range e.Problems {
		b.WriteString("\n")
		if p.File != "" {
			b.WriteString(p.File + ": ")
		}
		b.WriteString(p.Message)
		shared = shared || (e.Unsupported && p.Hook == "" && p.File != "")
	}
	if shared {
		b.WriteString("\n" + sharedAdvice)
	}
	return b.String()
}

// Factory is a validated OFS tree.
type Factory struct {
	Root          string
	Name          string
	SchemaVersion string
	Revision      string // SHA-256 of sorted file paths, whether each may be executed, and bytes; paths and bytes are prefixed by a big-endian uint64 length.
	Workers       map[string]*Worker
	Foreman       string
	Blueprint     *Blueprint
	// AskLead is x-rig-roll.leadRoutes: ask in factory.yaml: the Lead is
	// asked every route and writes every report, even when the Reviewer's
	// verdict leaves nothing to choose.
	AskLead bool
	// SmallRoute and Auto are x-rig-roll.smallRoute (true when not set) and
	// x-rig-roll.auto (false when not set) in factory.yaml (switches.go).
	SmallRoute, Auto bool
	// Scaling is x-rig-roll.scaling (false when not set): whether a new team
	// starts with Scaling on.
	Scaling bool
	// Report is x-rig-roll.ends: report: a task ends in a result kept in the
	// project's results folder, not in a merge.
	Report bool
	// Goals is x-rig-roll.goals: a task is a goal that the Lead splits into
	// pieces (switches.go).
	Goals bool
	// ModelFallbacks are x-rig-roll.modelFallbacks: the model a member
	// moves to when its Anthropic model nears its own usage limit.
	ModelFallbacks []ModelFallback
	Raw            map[string]any
	// Warnings are things in the tree that were ignored, in plain words.
	Warnings []string

	Runners, Automations, Scorers, Webhooks, Benchmarks, Skills, Routers []string
	// Crons are the cron times of the automations (schedules.go).
	Crons []Cron

	// Advisories are parts of the tree that are read and checked but not
	// acted on, sorted by where they are.
	Advisories []Advisory

	// Ignored says in plain words which parts of the tree rig-roll does not
	// use, one sentence per kind (ignored.go).
	Ignored []string
}

// Worker is a path-named worker and its Markdown instructions.
type Worker struct {
	Name   string
	Role   string
	Prompt string
	Front  map[string]any
	// Lowest and Highest are how few and how many copies of the worker
	// may run at once, from x-rig-roll.scale; both 1 when it is not set.
	Lowest, Highest int
}

// Blueprint is a workflow driven by the foreman.
type Blueprint struct {
	Worker string
	Root   *Scope
}

// Scope contains entry edges and stages in declaration order.
type Scope struct {
	Start  []Edge
	Stages []*Stage
}

// Stage is either a leaf with a resolved prompt or a nested scope.
type Stage struct {
	Name, Worker, Prompt string
	To                   []Edge
	Gates                []Gate
	Nested               *Scope

	// DisplayName, Description, Inputs and Outputs are the blueprint's own
	// words for the stage; the stage brief names each one that is set.
	DisplayName, Description, Inputs, Outputs string
}

// Edge targets a sibling or the end of the scope.
type Edge struct {
	Stage string
	When  string // Empty for an unconditional edge.
}

// Gate describes a pause for human input and the expected response.
type Gate struct{ Name, When, Prompt, Outputs string }

type loader struct {
	f        *Factory
	tree     *os.Root
	files    map[string]fs.FileInfo
	digests  map[string][sha256.Size]byte
	docs     map[string]document
	problems []Problem
	stages   map[string]bool
}

// Load reads and validates the factory rooted at root. Invalid trees return an
// InvalidError with all problems found; no partial factory is returned.
func Load(root string) (*Factory, error) {
	l := loader{
		f:     &Factory{Root: root, Workers: make(map[string]*Worker)},
		files: make(map[string]fs.FileInfo), docs: make(map[string]document),
		stages: make(map[string]bool), digests: make(map[string][sha256.Size]byte),
	}
	// Use a directory handle so reads cannot escape the root, even if a path changes.
	if root == "" {
		return nil, &InvalidError{Problems: []Problem{{Message: "Provide a factory root directory."}}}
	}
	root = filepath.Clean(root)
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		l.problem("", "The factory root must be a readable directory, not a symlink.")
		return nil, &InvalidError{Problems: l.problems}
	}
	var err error
	l.tree, err = os.OpenRoot(root)
	if err != nil {
		l.problem("", "Cannot open the factory root: %v.", err)
		return nil, &InvalidError{Problems: l.problems}
	}
	defer l.tree.Close()
	version := declaredVersion(l.tree)
	if version == Dialect020 {
		// Alone: other problems would only be what follows from these.
		if found := unsupported(l.tree); len(found) != 0 {
			return nil, &InvalidError{Problems: found, Unsupported: true}
		}
	}
	compiled := schemaSets[version]
	if compiled == nil {
		compiled = schemaSets[Dialect020] // loadCore refuses the version.
	}
	schemas, err := compiled()
	if err != nil {
		return nil, err
	}
	l.scan(schemas)
	if _, ok := l.files["factory.yaml"]; !ok {
		l.problem("factory.yaml", "Add a regular factory.yaml file at the factory root.")
	}
	l.loadCore()
	l.validateResources()
	l.collectAdvisories()
	if len(l.problems) != 0 {
		sort.Slice(l.problems, func(i, j int) bool {
			a, b := l.problems[i], l.problems[j]
			if a.File != b.File {
				return a.File < b.File
			}
			return a.Message < b.Message
		})
		return nil, &InvalidError{Problems: l.problems}
	}
	l.f.Ignored = l.f.ignored()
	return l.f, nil
}

// declaredVersion is the schemaVersion factory.yaml names, "" when it cannot
// be read. It only picks the schemas; the checks themselves come after.
func declaredVersion(tree *os.Root) string {
	data, err := importRead(tree, manifest)
	if err != nil {
		return ""
	}
	doc, err := parseMapping(data)
	if err != nil {
		return ""
	}
	version, _ := scalar(get(doc, "schemaVersion"))
	return version
}

func (l *loader) problem(file, format string, args ...any) {
	l.problems = append(l.problems, Problem{File: file, Message: fmt.Sprintf(format, args...)})
}

func (l *loader) scan(schemas schemaSet) {
	var names []string
	fs.WalkDir(l.tree.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			l.problem(name, "Cannot read this path: %v.", err)
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			l.problem(name, "Symlinks are not allowed in a factory tree.")
			return nil
		}
		if d.IsDir() {
			if name == "skills" || (strings.HasPrefix(name, "workers/") && strings.Count(name, "/") == 2 && path.Base(name) == "skills") {
				l.advise(name, "Skills directory")
			}
			return nil
		}
		if !d.Type().IsRegular() {
			l.problem(name, "Use a regular file at this path.")
			return nil
		}
		info, err := d.Info()
		if err != nil {
			l.problem(name, "Cannot inspect this file: %v.", err)
			return nil
		}
		l.files[name] = info
		names = append(names, name)
		return nil
	})
	// A lexical sort of full paths is different from walking directories in order.
	sort.Strings(names)
	l.findSkills(names)
	h := sha256.New()
	for _, name := range names {
		info := l.files[name]
		kind := resourceKind(name)
		writeLength := func(n uint64) { h.Write(binary.BigEndian.AppendUint64(nil, n)) }
		writeLength(uint64(len(name)))
		io.WriteString(h, name)
		// A file that can be run is a different file from one that cannot.
		if info.Mode().Perm()&0o111 != 0 {
			h.Write([]byte{1})
		} else {
			h.Write([]byte{0})
		}
		writeLength(uint64(info.Size()))
		file, err := l.open(name)
		if err != nil {
			l.problem(name, "Cannot open this file: %v.", err)
			continue
		}
		digest := sha256.New()
		r := io.TeeReader(io.LimitReader(file, info.Size()+1), io.MultiWriter(h, digest))
		var data []byte
		var n int64
		if kind != "" {
			data, err = io.ReadAll(r)
			n = int64(len(data))
		} else {
			n, err = io.Copy(io.Discard, r)
		}
		file.Close()
		if err != nil || n != info.Size() {
			l.problem(name, "Cannot read the complete file; check whether it changed during loading.")
			continue
		}
		l.digests[name] = [sha256.Size]byte(digest.Sum(nil))
		if kind != "" {
			l.docs[name] = l.decode(name, data, schemas[kind])
		}
	}
	l.f.Revision = fmt.Sprintf("%x", h.Sum(nil))
}

func (l *loader) open(name string) (*os.File, error) {
	for part := name; part != "."; part = path.Dir(part) {
		info, err := l.tree.Lstat(part)
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 || (part == name && !info.Mode().IsRegular()) {
			return nil, fmt.Errorf("%q is a symlink or is not a regular file", part)
		}
	}
	file, err := l.tree.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !os.SameFile(info, l.files[name]) || !info.Mode().IsRegular() {
		file.Close()
		return nil, fmt.Errorf("the file changed during loading")
	}
	return file, nil
}

func resourceKind(name string) string {
	if name == "factory.yaml" {
		return "factory"
	}
	p := strings.Split(name, "/")
	switch len(p) {
	case 2:
		if strings.HasSuffix(p[1], ".yaml") && len(p[1]) > len(".yaml") {
			switch p[0] {
			case "runners":
				return "runner"
			case "webhooks":
				return "webhook"
			}
		}
	case 3:
		switch p[0] + "/" + p[2] {
		case "workers/worker.md":
			return "worker"
		case "automations/automation.md":
			return "automation"
		case "scorers/scorer.md":
			return "scorer"
		case "benchmarks/suite.yaml":
			return "benchmark-suite"
		}
	case 4:
		if p[0] == "benchmarks" && p[2] == "tasks" && strings.HasSuffix(p[3], ".yaml") && len(p[3]) > len(".yaml") {
			return "benchmark-task"
		}
	}
	return ""
}

func object(v any) map[string]any { m, _ := v.(map[string]any); return m }
func array(v any) []any           { a, _ := v.([]any); return a }
func text(v any) string           { s, _ := v.(string); return s }

func stringsIn(v any) []string {
	var out []string
	for _, item := range array(v) {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

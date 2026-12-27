// Package skills brings a skill from the internet to this computer: it
// reads one from a public GitHub repository, or from the text of a
// SKILL.md, shows all of it, and keeps it under <home>/skills at the commit
// that was shown.
//
// A skill is text from strangers that members act on, so the fetch is
// narrow: https to github.com only, with limits on size, number of files
// and time. The repository is never checked out and nothing of it is run:
// git fetches into a bare folder that is thrown away, and the files are read
// out of it one by one.
package skills

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"rigroll/internal/platform"
)

// The limits of one fetch, variables so tests can shorten them.
var (
	maxTime  = time.Minute
	maxRepo  = int64(50 << 20)
	maxFiles = 100
	maxFile  = 512 << 10
	maxTotal = 2 << 20
)

// maxTree is the most git may say about a repository's files, and maxNames
// the most skills whose names are looked up or listed.
const (
	maxTree  = 16 << 20
	maxNames = 200
)

// Remote is the address a repository (owner/repo) is fetched from, and
// Protocol the only one git may use. Tests replace both to fetch from a
// repository on this computer.
var (
	Remote   = func(repo string) string { return "https://github.com/" + repo + ".git" }
	Protocol = "https"
)

// Request asks for one skill. From is what was pasted: an address, an npx
// skills add command (command.go) or the text of a SKILL.md. Path (a folder of the repository, "." for its top) and
// Commit pin what was picked and shown; with Hash, Read refuses files that
// are not the ones shown.
type Request struct {
	From   string `json:"from"`
	Path   string `json:"path,omitempty"`
	Commit string `json:"commit,omitempty"`
	Hash   string `json:"hash,omitempty"`
}

// File is one file of a skill. Text is what the owner reads; a file that is
// not text has none and is only named.
type File struct {
	Path   string `json:"path"`
	Size   int    `json:"size"`
	Binary bool   `json:"binary,omitempty"`
	Text   string `json:"text"`
	data   []byte
}

// Skill is one skill as it was read, before it is kept.
type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Repo is owner/repo on GitHub, Path the skill's folder in it ("." is
	// the top); both and Commit are empty for pasted text.
	Repo    string `json:"repo,omitempty"`
	Path    string `json:"path,omitempty"`
	Commit  string `json:"commit,omitempty"`
	Licence string `json:"licence"`
	Hash    string `json:"hash"`
	// Tokens is what the skill adds to every turn (its name, description
	// and path in the prompt), BodyTokens what reading its SKILL.md takes.
	Tokens     int    `json:"tokens"`
	BodyTokens int    `json:"bodyTokens"`
	Files      []File `json:"files"`
	hidden     bool   // disable-model-invocation: Pi does not name it in the prompt
}

// NoLicence is the licence of a skill that names none.
const NoLicence = "No licence found"

// Source says where the skill comes from, in words for the owner.
func (s *Skill) Source() string {
	switch {
	case s.Repo == "":
		return "pasted text"
	case s.Path == ".":
		return "github.com/" + s.Repo
	}
	return "github.com/" + s.Repo + "/" + s.Path
}

// Choice is one of several skills in a repository.
type Choice struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Description is the SKILL.md's own, one line; "" when it cannot be read.
	Description string `json:"description"`
}

// maxAbout is the most of a description the list of several carries.
const maxAbout = 400

// Several is the error when a repository holds more than one skill that
// fits: the owner picks one.
type Several struct {
	Repo    string
	Choices []Choice
}

func (e *Several) Error() string {
	var paths []string
	for _, c := range e.Choices {
		paths = append(paths, c.Path)
	}
	return fmt.Sprintf("%s has %d skills that fit. Pick one of these folders: %s.", e.Repo, len(e.Choices), strings.Join(paths, ", "))
}

// Read reads the skill a request asks for and checks it. home is the hub's
// data folder; nothing is written there.
func Read(ctx context.Context, home string, r Request) (*Skill, error) {
	from := strings.TrimSpace(r.From)
	var s *Skill
	var err error
	switch {
	case from == "":
		return nil, errors.New("Paste an address or the text of a SKILL.md first.")
	case isCommand(from):
		var a address
		if a, err = parseCommand(from); err == nil {
			s, err = fromRepo(ctx, a, r)
		}
	case strings.HasPrefix(from, "---") || strings.Contains(from, "\n"):
		s, err = fromText(from + "\n")
	default:
		var a address
		if a, err = parseAddress(from); err == nil {
			s, err = fromRepo(ctx, a, r)
		}
	}
	if err != nil {
		return nil, err
	}
	if r.Hash != "" && r.Hash != s.Hash {
		return nil, errors.New("The skill's files are not the ones that were shown. Look at it again before you add it.")
	}
	s.weigh(home)
	return s, nil
}

func fromText(text string) (*Skill, error) {
	if len(text) > maxFile {
		return nil, fmt.Errorf("This text is larger than %s, the most one file of a skill may have.", sizeText(int64(maxFile)))
	}
	s := &Skill{Licence: NoLicence, Files: []File{{Path: "SKILL.md", data: []byte(text)}}}
	front, err := s.finish()
	if err != nil {
		return nil, fmt.Errorf("This text is not a SKILL.md: %w", err)
	}
	if front.licence != "" {
		s.Licence = front.licence
	}
	return s, nil
}

// address is a pasted address, taken apart.
type address struct {
	repo string // owner/repo
	ref  string // branch, tag or commit; "" is the default branch
	path string // a folder of the repository, "" when none was named
	name string // a skill's name, as skills.sh gives it
}

var (
	ownerRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)
	repoRE   = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	refRE    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
	commitRE = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	nameRE   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

const addressHelp = "Paste a skills.sh page or the npx skills add command it shows, owner/repo/skill, or a GitHub link to a skill's folder or its SKILL.md."

// parseAddress takes apart a skills.sh page, owner/repo/skill or a GitHub
// link.
func parseAddress(s string) (address, error) {
	var a address
	bad := fmt.Errorf("rig-roll cannot read this address. %s", addressHelp)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	s, _, _ = strings.Cut(s, "#")
	s, _, _ = strings.Cut(s, "?")
	s, err := url.PathUnescape(strings.Trim(s, "/"))
	if err != nil || strings.ContainsAny(s, " \t\\") {
		return a, bad
	}
	parts := strings.Split(s, "/")
	github := false
	if strings.Contains(parts[0], ".") { // an owner's name has no dot, a host has
		switch strings.TrimPrefix(strings.ToLower(parts[0]), "www.") {
		case "github.com":
			github = true
		case "skills.sh":
		default:
			return a, fmt.Errorf("rig-roll fetches skills from github.com only, not from %s. %s", parts[0], addressHelp)
		}
		parts = parts[1:]
	}
	if len(parts) < 2 || !ownerRE.MatchString(parts[0]) {
		return a, bad
	}
	repo := strings.TrimSuffix(parts[1], ".git")
	if !repoRE.MatchString(repo) || repo == "." || repo == ".." {
		return a, bad
	}
	a.repo, parts = parts[0]+"/"+repo, parts[2:]
	if github && len(parts) > 0 {
		kind := parts[0]
		if len(parts) < 2 || kind != "tree" && kind != "blob" || !refRE.MatchString(parts[1]) {
			return a, bad
		}
		a.ref, parts = parts[1], parts[2:]
		if kind == "blob" {
			if len(parts) == 0 || parts[len(parts)-1] != "SKILL.md" {
				return a, errors.New("This link is to a file that is not a SKILL.md. " + addressHelp)
			}
			parts = parts[:len(parts)-1]
			a.path = "."
		}
	}
	switch {
	case len(parts) == 1 && !github:
		a.name = parts[0]
	case len(parts) > 0:
		a.path = strings.Join(parts, "/")
	}
	if a.path != "" && !fs.ValidPath(a.path) || a.name == "." || a.name == ".." {
		return a, bad
	}
	return a, nil
}

var errTooBig = errors.New("too big")

func fromRepo(ctx context.Context, a address, r Request) (*Skill, error) {
	if r.Path != "" { // a pick: the folder says which, whatever name was given
		if !fs.ValidPath(r.Path) {
			return nil, errors.New("The skill's folder is not a path inside the repository.")
		}
		a.path, a.name = r.Path, ""
	}
	if r.Commit != "" {
		if !commitRE.MatchString(r.Commit) {
			return nil, errors.New("The commit is not a full commit id.")
		}
		a.ref = r.Commit
	}
	dir, err := os.MkdirTemp("", "rigroll-skill-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	ctx, stop := context.WithTimeout(ctx, maxTime)
	defer stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go watchSize(ctx, dir, cancel)
	g := &repo{ctx: ctx, dir: dir, name: a.repo}
	if err := g.fetch(a.ref); err != nil {
		return nil, err
	}
	dirName, err := g.pick(a)
	if err != nil {
		return nil, err
	}
	return g.skill(dirName)
}

// watchSize stops a fetch whose folder grows past maxRepo: git itself has no
// such limit.
func watchSize(ctx context.Context, dir string, cancel context.CancelCauseFunc) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
		if dirSize(dir) > maxRepo {
			cancel(errTooBig)
			return
		}
	}
}

func dirSize(dir string) int64 {
	var size int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if i, err := d.Info(); err == nil {
				size += i.Size()
			}
		}
		return nil
	})
	return size
}

// repo is one fetched commit in a bare folder.
type repo struct {
	ctx    context.Context
	dir    string
	name   string // owner/repo
	commit string
	files  []entry
}

// entry is one line of git ls-tree.
type entry struct {
	mode, id, path string
	size           int64
}

// capped keeps at most most bytes; git is stopped when it writes more.
type capped struct {
	bytes.Buffer
	most int
	over bool
}

func (c *capped) Write(b []byte) (int, error) {
	if c.Len()+len(b) > c.most {
		c.over = true
		return 0, errTooBig
	}
	return c.Buffer.Write(b)
}

// git runs git in the bare folder with none of this computer's git settings,
// logins, hooks or prompts.
func (g *repo) git(most int, args ...string) ([]byte, string, error) {
	cmd := exec.CommandContext(g.ctx, "git", append([]string{"-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	cmd.Dir = g.dir
	for _, kv := range os.Environ() {
		if k := strings.ToUpper(kv); !strings.HasPrefix(k, "GIT_") && !strings.HasPrefix(k, "HOME=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "HOME="+g.dir, "GIT_DIR="+g.dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "GIT_ALLOW_PROTOCOL="+Protocol, "LC_ALL=C")
	platform.Group(cmd)
	cmd.Cancel = func() error { return platform.Kill(cmd) }
	cmd.WaitDelay = 5 * time.Second
	out, said := &capped{most: most}, &capped{most: 64 << 10}
	cmd.Stdout, cmd.Stderr = out, said
	err := cmd.Run()
	if out.over {
		err = errTooBig
	}
	return out.Bytes(), said.String(), err
}

// fetch gets one commit, without its history, and the list of its files.
func (g *repo) fetch(ref string) error {
	if _, err := exec.LookPath("git"); err != nil {
		return errors.New("git is not installed on this computer, and rig-roll needs it to fetch a skill.")
	}
	want := ref
	if want == "" {
		want = "HEAD"
	}
	if _, said, err := g.git(4096, "init", "-q", "--bare", "--template=", "."); err != nil {
		return g.failed(ref, said, err)
	}
	if _, said, err := g.git(4096, "fetch", "-q", "--depth=1", "--no-tags", "--no-recurse-submodules", Remote(g.name), want); err != nil {
		return g.failed(ref, said, err)
	}
	if dirSize(g.dir) > maxRepo {
		return g.failed(ref, "", errTooBig)
	}
	out, said, err := g.git(4096, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err != nil {
		return g.failed(ref, said, err)
	}
	g.commit = strings.TrimSpace(string(out))
	out, said, err = g.git(maxTree, "ls-tree", "-r", "-l", "-z", "--full-tree", g.commit)
	if err != nil {
		return g.failed(ref, said, err)
	}
	for line := range strings.SplitSeq(string(out), "\x00") {
		meta, p, ok := strings.Cut(line, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 4 {
			continue
		}
		size, _ := strconv.ParseInt(f[3], 10, 64)
		g.files = append(g.files, entry{mode: f[0], id: f[2], path: p, size: size})
	}
	return nil
}

// failed says in plain words why git did not do it.
func (g *repo) failed(ref, said string, err error) error {
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(said, w) })
	}
	switch {
	case errors.Is(err, errTooBig) || context.Cause(g.ctx) == errTooBig:
		return fmt.Errorf("The repository %s is larger than %s, so rig-roll does not fetch it.", g.name, sizeText(maxRepo))
	case errors.Is(g.ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("Fetching %s took longer than %s, so rig-roll stopped it. Try again later.", g.name, maxTime)
	case g.ctx.Err() != nil:
		return errors.New("The fetch was stopped.")
	case has("could not read Username", "Authentication failed", "not found", "does not appear to be a git repository", "does not exist"):
		return fmt.Errorf("GitHub has no public repository called %s.", g.name)
	case has("couldn't find remote ref", "not our ref") && ref == "":
		return fmt.Errorf("The repository %s is empty.", g.name)
	case has("couldn't find remote ref", "not our ref"):
		return fmt.Errorf("%s has no branch, tag or commit called %s.", g.name, ref)
	case has("Could not resolve", "Failed to connect", "Couldn't connect", "Could not connect", "unreachable", "timed out"):
		return errors.New("rig-roll cannot reach github.com. Check that this computer is online, then try again.")
	}
	lines := strings.Split(strings.TrimSpace(said), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if last == "" {
		last = err.Error()
	}
	return fmt.Errorf("Fetching %s did not work. Git said: %s", g.name, last)
}

func hidden(p string) bool { return strings.HasPrefix(p, ".") || strings.Contains(p, "/.") }

// pick is the folder of the skill an address names.
func (g *repo) pick(a address) (string, error) {
	var all []string
	for _, f := range g.files {
		if path.Base(f.path) == "SKILL.md" {
			all = append(all, path.Dir(f.path))
		}
	}
	where := g.name
	found := all
	if a.path != "" {
		where += "/" + a.path
		found = nil
		for _, d := range all {
			if d == a.path && a.name == "" {
				return d, nil
			}
			if d == a.path || a.path != "." && strings.HasPrefix(d, a.path+"/") {
				found = append(found, d)
			}
		}
	}
	if a.name != "" { // a command's --skill looks in the link's folder only
		found = g.named(found, a.name)
	}
	// Tools keep copies of their skills in folders like .openclaw; the
	// repository's own are meant.
	var plain []string
	for _, d := range found {
		if d == "." || !hidden(d) {
			plain = append(plain, d)
		}
	}
	if len(plain) > 0 {
		found = plain
	}
	switch len(found) {
	case 0:
		if len(all) > 0 && a.name != "" {
			return "", fmt.Errorf("%s has no skill called %s. Paste github.com/%s to see the skills it has.", g.name, a.name, g.name)
		}
		return "", fmt.Errorf("There is no SKILL.md in %s, so there is no skill to add.", where)
	case 1:
		return found[0], nil
	}
	if len(found) > maxNames {
		return "", fmt.Errorf("%s has %d skills, too many to list. Paste the link to one skill's folder.", g.name, len(found))
	}
	e := &Several{Repo: g.name}
	for _, d := range found {
		c := Choice{Name: path.Base(d), Path: d}
		if d == "." {
			c.Name = path.Base(g.name)
		}
		if fr, ok := g.front(d); ok {
			if len(fr.name) <= 64 && nameRE.MatchString(fr.name) {
				c.Name = fr.name
			}
			c.Description = shown(strings.Join(strings.Fields(fr.description), " "))
			if about := []rune(c.Description); len(about) > maxAbout {
				c.Description = string(about[:maxAbout]) + "…"
			}
		}
		e.Choices = append(e.Choices, c)
	}
	return "", e
}

// named are the folders of the skills with a name: the folder's own name, or
// else the name in the SKILL.md.
func (g *repo) named(all []string, name string) []string {
	var out []string
	for _, d := range all {
		if path.Base(d) == name {
			out = append(out, d)
		}
	}
	if len(out) > 0 || len(all) > maxNames {
		return out
	}
	for _, d := range all {
		if fr, ok := g.front(d); ok && fr.name == name {
			out = append(out, d)
		}
	}
	return out
}

// front is what the SKILL.md in folder dir says about itself.
func (g *repo) front(dir string) (front, bool) {
	for _, f := range g.files {
		if f.path != path.Join(dir, "SKILL.md") || f.size > int64(maxFile) {
			continue
		}
		if b, err := g.read(f); err == nil {
			fr, err := parseFront(b)
			return fr, err == nil
		}
	}
	return front{}, false
}

func (g *repo) read(f entry) ([]byte, error) {
	out, said, err := g.git(maxFile, "cat-file", "blob", f.id)
	if err != nil {
		return nil, g.failed("", said, err)
	}
	return out, nil
}

// skill reads every file of the skill in folder dir.
func (g *repo) skill(dir string) (*Skill, error) {
	s := &Skill{Repo: g.name, Path: dir, Commit: g.commit}
	var own []entry
	seen := map[string]bool{}
	total := int64(0)
	for _, f := range g.files {
		p := f.path
		if dir != "." {
			var in bool
			if p, in = strings.CutPrefix(p, dir+"/"); !in {
				continue
			}
		}
		if path.Base(p) == ".DS_Store" {
			continue // Finder's own, and it writes them on this computer too (hashDir)
		}
		switch {
		case f.mode == "120000":
			return nil, fmt.Errorf("The skill has a link to another file (%s). rig-roll adds only skills made of plain files.", shown(p))
		case f.mode == "160000":
			return nil, fmt.Errorf("The skill has another repository in it (%s). rig-roll adds only skills made of plain files.", shown(p))
		case !safePath(f.path) || seen[strings.ToLower(p)]:
			return nil, fmt.Errorf("The skill has a file whose name is not safe on this computer (%s), so rig-roll does not add it.", shown(p))
		case f.size > int64(maxFile):
			return nil, fmt.Errorf("The skill's file %s is larger than %s, the most one file may have.", p, sizeText(int64(maxFile)))
		}
		seen[strings.ToLower(p)] = true
		total += f.size
		f.path = p
		own = append(own, f)
	}
	if len(own) > maxFiles {
		return nil, fmt.Errorf("The skill has %d files. rig-roll adds skills of at most %d files.", len(own), maxFiles)
	}
	if total > int64(maxTotal) {
		return nil, fmt.Errorf("The skill's files are larger than %s together, the most a skill may have.", sizeText(int64(maxTotal)))
	}
	for _, f := range own {
		b, err := g.read(f)
		if err != nil {
			return nil, err
		}
		s.Files = append(s.Files, File{Path: f.path, data: b})
	}
	front, err := s.finish()
	if err != nil {
		return nil, fmt.Errorf("The SKILL.md in %s cannot be used: %w", s.Source(), err)
	}
	s.Licence = g.licence(s, front)
	return s, nil
}

// safePath says whether a path from a repository can be a file under the
// skill's folder on every system, and nowhere else.
func safePath(p string) bool {
	if !fs.ValidPath(p) || !utf8.ValidString(p) || strings.ContainsAny(p, `\:*?"<>|`) {
		return false
	}
	for _, r := range p {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	for part := range strings.SplitSeq(p, "/") {
		if strings.EqualFold(part, ".git") || strings.HasSuffix(part, ".") || strings.TrimSpace(part) != part {
			return false
		}
	}
	return true
}

var licenceRE = regexp.MustCompile(`(?i)^(licen[cs]e|copying)([.-][a-z0-9.-]+)?$`)

// licence is the skill's licence: the file in its folder, else the one at
// the top of the repository, else what its SKILL.md says.
func (g *repo) licence(s *Skill, front front) string {
	for _, f := range s.Files {
		if licenceRE.MatchString(f.Path) {
			return licenceName(f.data) + " (" + f.Path + ")"
		}
	}
	for _, f := range g.files {
		if licenceRE.MatchString(f.path) && f.size <= int64(maxFile) && strings.HasPrefix(f.mode, "100") {
			if b, err := g.read(f); err == nil {
				return licenceName(b) + " (the repository's " + f.path + ")"
			}
		}
	}
	if front.licence != "" {
		return front.licence + " (its SKILL.md says so)"
	}
	return NoLicence
}

// licenceName is the name of a licence text, by the words only it has.
func licenceName(text []byte) string {
	t := strings.ToLower(strings.Join(strings.Fields(string(text)), " "))
	name, first := "A licence rig-roll does not know", len(t)
	for _, l := range [][2]string{
		{"Apache License Version 2.0", "Apache-2.0"},
		{"GNU AFFERO GENERAL PUBLIC LICENSE", "AGPL"},
		{"GNU LESSER GENERAL PUBLIC LICENSE", "LGPL"},
		{"GNU GENERAL PUBLIC LICENSE", "GPL"},
		{"Mozilla Public License", "MPL"},
		{"Permission is hereby granted, free of charge, to any person obtaining a copy", "MIT"},
		{"Permission to use, copy, modify, and/or distribute this software", "ISC"},
		{"Redistribution and use in source and binary forms", "BSD"},
		{"This is free and unencumbered software released into the public domain", "Unlicense"},
		{"Creative Commons", "Creative Commons"},
	} {
		// The first one in the text: the GPL names the AGPL further down.
		if i := strings.Index(t, strings.ToLower(l[0])); i >= 0 && i < first {
			name, first = l[1], i
		}
	}
	return name
}

// front is what a SKILL.md says about itself.
type front struct {
	name, description, licence string
	hidden                     bool // disable-model-invocation: Pi does not name it in the prompt
}

func parseFront(b []byte) (front, error) {
	var f front
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	if !utf8.Valid(b) || !strings.HasPrefix(text, "---\n") {
		return f, errors.New("it has to start with a block between two --- lines that gives its name and description.")
	}
	block, _, ok := strings.Cut(text[3:], "\n---")
	if !ok {
		return f, errors.New("the block at its start is not closed with a --- line.")
	}
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(block), &raw); err != nil {
		return f, fmt.Errorf("the block at its start cannot be read (%s).", strings.Join(strings.Fields(err.Error()), " "))
	}
	str := func(k string) string { v, _ := raw[k].(string); return strings.TrimSpace(v) }
	f.name, f.description, f.licence = str("name"), str("description"), shown(str("license"))
	f.hidden, _ = raw["disable-model-invocation"].(bool)
	return f, nil
}

// PromptTokens is what a skill on this computer adds to every turn, counted
// as an added one is. path is its SKILL.md or the folder of it; one that
// cannot be read counts without a description.
func PromptTokens(name, path string) int {
	file := path
	if !strings.HasSuffix(file, ".md") {
		file = filepath.Join(file, "SKILL.md")
	}
	var f front
	if b, err := os.ReadFile(file); err == nil {
		f, _ = parseFront(b)
	}
	if f.hidden {
		return 0
	}
	return Tokens(listing(name, about(f.description), path))
}

// about is a description as it is kept: on one line, nothing hidden.
func about(text string) string { return shown(strings.Join(strings.Fields(text), " ")) }

// finish reads the SKILL.md, and fills what follows from the files.
func (s *Skill) finish() (front, error) {
	var f front
	sums := map[string][32]byte{}
	for i := range s.Files {
		file := &s.Files[i]
		file.Size = len(file.data)
		// Not text means not UTF-8 and nothing else: parseFront refuses such a
		// SKILL.md, so what members act on is always shown.
		if !utf8.Valid(file.data) {
			file.Binary = true
		} else {
			file.Text = shown(string(file.data))
		}
		sums[file.Path] = sha256.Sum256(file.data)
	}
	s.Hash = hashOf(sums)
	// The SKILL.md comes first, then the others by name.
	sort.SliceStable(s.Files, func(i, j int) bool {
		a, b := s.Files[i].Path, s.Files[j].Path
		if (a == "SKILL.md") != (b == "SKILL.md") {
			return a == "SKILL.md"
		}
		return a < b
	})
	f, err := parseFront(s.Files[0].data)
	if err != nil {
		return f, err
	}
	switch {
	case f.name == "":
		return f, errors.New("it gives no name.")
	case len(f.name) > 64 || !nameRE.MatchString(f.name):
		return f, fmt.Errorf("its name %q is not one Pi takes: lowercase letters, numbers and single hyphens, at most 64.", f.name)
	case f.description == "":
		return f, errors.New("it gives no description, and Pi does not load a skill without one.")
	}
	s.Name, s.Description = f.name, about(f.description)
	s.hidden = f.hidden
	return f, nil
}

// shown is text as the owner reads it: characters that do not show, or that
// turn the text around, are named instead, so nothing in a skill is hidden.
func shown(text string) string {
	var b strings.Builder
	for i, r := range text {
		odd := unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point) || unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r'
		if r == '\u200d' || r == '\ufe0f' { // they join and colour emoji
			odd = false
		}
		if r == '\ufeff' && i == 0 {
			odd = false
		}
		if odd {
			fmt.Fprintf(&b, "‹U+%04X›", r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// weigh counts the skill's tokens, characters divided by 4: what Pi writes
// into the prompt of every turn, and the SKILL.md itself.
func (s *Skill) weigh(home string) {
	if !s.hidden {
		s.Tokens = Tokens(listing(s.Name, s.Description, Main(home, s.folder())))
	}
	s.BodyTokens = Tokens(string(s.Files[0].data))
}

// listing is what Pi writes into the prompt for one skill.
func listing(name, about, location string) string {
	xml := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return fmt.Sprintf("  <skill>\n    <name>%s</name>\n    <description>%s</description>\n    <location>%s</location>\n  </skill>\n",
		xml.Replace(name), xml.Replace(about), xml.Replace(location))
}

// Tokens is a text's size in estimated tokens.
func Tokens(s string) int { return (utf8.RuneCountInString(s) + 3) / 4 }

func sizeText(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d KB", n>>10)
}

// folder is where the skill is kept, under <home>/skills.
func (s *Skill) folder() string {
	if s.Repo == "" {
		return path.Join("pasted", s.Name+"@"+s.Hash[:12])
	}
	return path.Join("github.com", s.Repo, s.Path) + "@" + s.Commit
}

// Main is the SKILL.md of a kept skill, as Pi gets it.
func Main(home, folder string) string {
	return filepath.Join(home, "skills", filepath.FromSlash(folder), "SKILL.md")
}

// Store keeps the skill's files on this computer and gives their folder,
// relative to <home>/skills. They are written beside it first and moved into
// place whole, so a failure leaves nothing.
func (s *Skill) Store(home string) (string, error) {
	if home == "" {
		return "", errors.New("rig-roll has no data folder to keep the skill in.")
	}
	rel := s.folder()
	if Verify(home, rel, s.Hash) == nil {
		return rel, nil // another team added the same one
	}
	root := filepath.Join(home, "skills")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(root, ".new-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	for _, f := range s.Files {
		p := filepath.Join(tmp, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		// Never executable: rig-roll runs nothing of a skill.
		if err := os.WriteFile(p, f.data, 0o644); err != nil {
			return "", err
		}
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return "", err
	}
	if h, err := hashDir(tmp); err != nil || h != s.Hash {
		return "", errors.New("The skill's files could not be kept unchanged on this computer, so it was not added.")
	}
	dst := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.RemoveAll(dst); err != nil { // changed files of the same commit
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	return rel, os.Rename(tmp, dst)
}

// Verify says in plain words why a kept skill is not loaded: its files are
// gone, or not the ones that were added. nil when they are.
func Verify(home, folder, hash string) error {
	const again = " Remove it and add it again."
	if !filepath.IsLocal(filepath.FromSlash(folder)) {
		return errors.New("Not loaded: its folder is not under rig-roll's skills." + again)
	}
	h, err := hashDir(filepath.Join(home, "skills", filepath.FromSlash(folder)))
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("Not loaded: its files are gone from this computer." + again)
	}
	if err != nil || h != hash {
		return errors.New("Not loaded: its files on this computer changed after you added it." + again)
	}
	return nil
}

// hashDir is hashOf for a folder on disk. A link, or more than a skill may
// hold, is an error: no skill rig-roll kept has one.
func hashDir(dir string) (string, error) {
	sums := map[string][32]byte{}
	total := int64(0)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Name() == ".DS_Store" {
			return nil
		}
		i, err := d.Info()
		if err != nil {
			return err
		}
		if total += i.Size(); !i.Mode().IsRegular() || total > int64(maxTotal) || len(sums) >= maxFiles {
			return errors.New("not a skill rig-roll kept")
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		sums[filepath.ToSlash(rel)] = sha256.Sum256(b)
		return nil
	})
	return hashOf(sums), err
}

// hashOf is the hash over a skill's files: SHA-256 over one line per file,
// by path, with the file's own SHA-256.
func hashOf(sums map[string][32]byte) string {
	h := sha256.New()
	for _, n := range slices.Sorted(maps.Keys(sums)) {
		sum := sums[n]
		fmt.Fprintf(h, "%s  %s\n", hex.EncodeToString(sum[:]), n)
	}
	return hex.EncodeToString(h.Sum(nil))
}

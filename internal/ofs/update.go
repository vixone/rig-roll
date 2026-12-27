package ofs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Bringing a team's live definition up to date from its source folder.
//
// Only workers that are in both folders are updated, and in each only its
// worker.md. The new worker.md is the source's front matter, with the live
// x-rig-roll.scale kept when the live file has one (the owner's bounds),
// and the live prompt body kept unless Prompts is asked for (the owner's
// prompt sections are written into that body). The Rules section is the
// owner's own and is kept either way. Workers in only one of the
// two folders and factory.yaml's blueprint and settings are left alone; the
// preview names them. factory.yaml changes only when the source is written
// in "0.2.0" and the live one in "0.1": it then says "0.2.0", and the two
// placeholders "0.1" asked for are emptied (see toSpec020). The merged tree is loaded in a copy before anything is
// written, the files it replaces are kept in a backup folder, and the last
// update can be undone from it.

// UpdatePlan is what an update would change.
type UpdatePlan struct {
	Source, Live string
	// Prompts: the source's prompt text replaces the live one.
	Prompts bool
	Files   []FileUpdate
	// NotTouched says, one line each, what differs but is left alone.
	NotTouched []string
}

// FileUpdate is one file the update replaces: a worker.md, or factory.yaml
// with no Worker.
type FileUpdate struct {
	Worker string
	Path   string // relative to the factory root, slash-separated
	Old    []byte
	New    []byte
	// Lines are the removed ("- ") and added ("+ ") lines.
	Lines []string
	// PromptKept: the prompt text differs from the source's and the live
	// one is kept.
	PromptKept bool
}

// UpdateBackup is a backup folder's manifest.json.
type UpdateBackup struct {
	Time   time.Time `json:"time"`
	Source string    `json:"source"`
	Files  []string  `json:"files"`
	Undone bool      `json:"undone,omitempty"`
}

// NothingChanged ends every refusal of an update, so the owner knows the
// team is as it was.
const NothingChanged = "Nothing was changed."

// PlanUpdate works out what bringing the definition in live up to date from
// src would change. It writes nothing. A source folder that does not load
// is refused with its problems.
func PlanUpdate(src, live string, prompts bool) (*UpdatePlan, error) {
	if SameFile(src, live) {
		return nil, fmt.Errorf("%s is the team's own definition; name the folder it comes from. %s", src, NothingChanged)
	}
	sdef, err := Load(src)
	if err != nil {
		return nil, fmt.Errorf("The folder %s cannot be used: %s\n%s", src, problemsText(err), NothingChanged)
	}
	ldef, err := Load(live)
	if err != nil {
		return nil, fmt.Errorf("The team's definition in %s cannot be read: %s\n%s", live, problemsText(err), NothingChanged)
	}
	p := &UpdatePlan{Source: src, Live: live, Prompts: prompts}
	var names []string
	for n := range sdef.Workers {
		names = append(names, n)
	}
	for n := range ldef.Workers {
		if sdef.Workers[n] == nil {
			p.NotTouched = append(p.NotTouched, fmt.Sprintf("%s is only in your team: kept as it is.", displayName(n)))
		}
	}
	sort.Strings(names)
	for _, n := range names {
		if ldef.Workers[n] == nil {
			p.NotTouched = append(p.NotTouched, fmt.Sprintf("%s is only in %s: not added.", displayName(n), src))
			continue
		}
		rel := "workers/" + n + "/worker.md"
		sb, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		lb, err := os.ReadFile(filepath.Join(live, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		fu, err := mergeWorker(n, rel, sb, lb, prompts)
		if err != nil {
			return nil, fmt.Errorf("%s: %w\n%s", displayName(n), err, NothingChanged)
		}
		if fu != nil {
			p.Files = append(p.Files, *fu)
		}
	}
	sort.Strings(p.NotTouched)
	sy, _ := os.ReadFile(filepath.Join(src, "factory.yaml"))
	ly, _ := os.ReadFile(filepath.Join(live, "factory.yaml"))
	if sdef.SchemaVersion == Dialect020 && ldef.SchemaVersion == Dialect01 {
		ny, err := toSpec020(ly)
		if err != nil {
			return nil, fmt.Errorf("factory.yaml: %w\n%s", err, NothingChanged)
		}
		p.Files = append([]FileUpdate{{Path: manifest, Old: ly, New: ny, Lines: diffLines(string(ly), string(ny))}}, p.Files...)
		if !bytes.Equal(sy, ny) {
			p.NotTouched = append(p.NotTouched, "The rest of factory.yaml (the blueprint and the stages) differs: not touched.")
		}
	} else if !bytes.Equal(sy, ly) {
		p.NotTouched = append(p.NotTouched, "factory.yaml (the blueprint and the stages) differs: not touched.")
	}
	return p, nil
}

// toSpec020 is a "0.1" factory.yaml as "0.2.0". Only the version and the two
// placeholders that "0.1" asked for and nothing reads change: repositories
// that are all of the owner "any" become an empty list, and workerDefaults
// with only the model "included" an empty mapping. The rest of the text,
// comments too, stays byte for byte.
func toSpec020(live []byte) ([]byte, error) {
	doc, err := frontDoc(string(live))
	if err != nil {
		return nil, err
	}
	root := doc.Content[0]
	if root.Style&yaml.FlowStyle != 0 {
		return nil, errors.New("it is written in one pair of braces, so its spec version cannot be changed; put each key on a line of its own")
	}
	lines := strings.SplitAfter(string(live), "\n")
	set := map[string]string{"schemaVersion": `"` + Dialect020 + `"`}
	if anyRepositories(valueOf(root, "repositories")) {
		set["repositories"] = "[]"
	}
	if d := valueOf(root, "workerDefaults"); d != nil && d.Kind == yaml.MappingNode && len(d.Content) == 2 {
		if m := valueOf(d, "model"); m != nil && m.Value == "included" {
			set["workerDefaults"] = "{}"
		}
	}
	// From the bottom up, so the line numbers above stay right.
	for i := len(root.Content) - 2; i >= 0; i -= 2 {
		key, value := root.Content[i], root.Content[i+1]
		to, ok := set[key.Value]
		if !ok {
			continue
		}
		first, end := key.Line-1, len(lines)
		if i+2 < len(root.Content) {
			end = root.Content[i+2].Line - 1
		}
		for end > first+1 && blankOrComment(lines[end-1]) {
			end-- // They belong to what comes next.
		}
		line := key.Value + ": " + to
		if value.LineComment != "" {
			line += " " + value.LineComment
		}
		last := lines[end-1]
		line += last[len(strings.TrimRight(last, "\r\n")):]
		lines = append(lines[:first:first], append([]string{line}, lines[end:]...)...)
	}
	return []byte(strings.Join(lines, "")), nil
}

func blankOrComment(line string) bool {
	line = strings.TrimSpace(line)
	return line == "" || strings.HasPrefix(line, "#")
}

func anyRepositories(n *yaml.Node) bool {
	if n == nil || n.Kind != yaml.SequenceNode {
		return false
	}
	for _, r := range n.Content {
		if o := valueOf(r, "owner"); o == nil || o.Value != "any" {
			return false
		}
	}
	return true
}

// SameFile says whether both paths are there and name one file or folder.
func SameFile(a, b string) bool {
	ai, err1 := os.Stat(a)
	bi, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(ai, bi)
}

func problemsText(err error) string {
	var inv *InvalidError
	if !errors.As(err, &inv) {
		return err.Error()
	}
	var lines []string
	for _, p := range inv.Problems {
		if p.File != "" {
			lines = append(lines, p.File+": "+p.Message)
		} else {
			lines = append(lines, p.Message)
		}
	}
	return "\n" + strings.Join(lines, "\n")
}

// Label names the file for the owner: "Builder (workers/builder/worker.md)",
// or only its path when it is no worker's.
func (f FileUpdate) Label() string {
	if f.Worker == "" {
		return f.Path
	}
	return displayName(f.Worker) + " (" + f.Path + ")"
}

// mergeWorker is one worker's new worker.md, or nil when it stays as it is.
func mergeWorker(name, rel string, src, live []byte, prompts bool) (*FileUpdate, error) {
	sfront, sbody, err := splitFront(string(src))
	if err != nil {
		return nil, fmt.Errorf("the source's worker.md: %w", err)
	}
	lfront, lbody, err := splitFront(string(live))
	if err != nil {
		return nil, fmt.Errorf("your worker.md: %w", err)
	}
	front, err := keepScale(sfront, lfront)
	if err != nil {
		return nil, err
	}
	body := lbody
	lrest, rules := cutRules(lbody)
	srest, _ := cutRules(sbody)
	if prompts {
		body = sbody
		if rules != "" {
			body = strings.TrimRight(srest, "\n") + "\n\n" + rules
		}
	}
	out := "---\n" + front + "---\n" + body
	norm := strings.ReplaceAll(string(live), "\r\n", "\n")
	if out == norm {
		return nil, nil
	}
	fu := &FileUpdate{Worker: name, Path: rel, Old: live, New: []byte(out)}
	fu.Lines = diffLines(lfront, front)
	if prompts {
		fu.Lines = append(fu.Lines, diffLines(lbody, body)...)
	} else {
		fu.PromptKept = strings.TrimSpace(lrest) != strings.TrimSpace(srest)
	}
	return fu, nil
}

// RulesHeading is the heading of the section of a worker's prompt that
// holds the owner's rules.
const RulesHeading = "Rules"

// cutRules takes the Rules section, its heading included, out of a prompt.
func cutRules(body string) (rest, rules string) {
	in := false
	for _, line := range strings.SplitAfter(body, "\n") {
		if h, ok := strings.CutPrefix(line, "## "); ok {
			in = strings.EqualFold(strings.TrimSpace(h), RulesHeading)
		}
		if in {
			rules += line
		} else {
			rest += line
		}
	}
	return rest, rules
}

// keepScale is the source's front matter with the live x-rig-roll.scale in
// it when the live file has one. The source's text is kept as it is when
// the scale needs no change.
func keepScale(sfront, lfront string) (string, error) {
	lscale, err := scaleNode(lfront)
	if err != nil {
		return "", fmt.Errorf("your worker.md's front matter cannot be read: %w", err)
	}
	sdoc, err := frontDoc(sfront)
	if err != nil {
		return "", fmt.Errorf("the source's front matter cannot be read: %w", err)
	}
	if lscale == nil {
		return sfront, nil
	}
	sscale, _ := scaleNode(sfront)
	if sscale != nil && sameNode(sscale, lscale) {
		return sfront, nil
	}
	ext := mapChild(sdoc.Content[0], "x-rig-roll")
	set := false
	for i := 0; i+1 < len(ext.Content); i += 2 {
		if ext.Content[i].Value == "scale" {
			ext.Content[i+1] = lscale
			set = true
		}
	}
	if !set {
		ext.Content = append(ext.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "scale"}, lscale)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(sdoc); err != nil {
		return "", err
	}
	enc.Close()
	return buf.String(), nil
}

func frontDoc(front string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(front), &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	return &doc, nil
}

// scaleNode is x-rig-roll.scale in a front matter, nil when it has none.
func scaleNode(front string) (*yaml.Node, error) {
	doc, err := frontDoc(front)
	if err != nil {
		return nil, err
	}
	ext := valueOf(doc.Content[0], "x-rig-roll")
	if ext == nil {
		return nil, nil
	}
	return valueOf(ext, "scale"), nil
}

func valueOf(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func sameNode(a, b *yaml.Node) bool {
	var x, y any
	a.Decode(&x)
	b.Decode(&y)
	xb, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xb, yb)
}

// diffLines is a plain line diff: "- " for a removed line, "+ " for an
// added one, in order.
func diffLines(a, b string) []string {
	x := strings.Split(strings.TrimRight(a, "\n"), "\n")
	y := strings.Split(strings.TrimRight(b, "\n"), "\n")
	if a == "" {
		x = nil
	}
	if b == "" {
		y = nil
	}
	// lcs[i][j] is the longest common run of x[i:] and y[j:].
	lcs := make([][]int, len(x)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(y)+1)
	}
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < len(x) || j < len(y) {
		switch {
		case i < len(x) && j < len(y) && x[i] == y[j]:
			i, j = i+1, j+1
		case i < len(x) && (j == len(y) || lcs[i+1][j] >= lcs[i][j+1]):
			out = append(out, "- "+x[i])
			i++
		default:
			out = append(out, "+ "+y[j])
			j++
		}
	}
	return out
}

// Text is the plan in plain words: what would change, line by line, and
// what is left alone.
func (p *UpdatePlan) Text() string {
	var b strings.Builder
	if len(p.Files) == 0 {
		fmt.Fprintf(&b, "Already up to date with %s.\n", p.Source)
	} else {
		fmt.Fprintf(&b, "From %s, these files would change:\n", p.Source)
	}
	for _, f := range p.Files {
		fmt.Fprintf(&b, "\n%s:\n", f.Label())
		for _, l := range f.Lines {
			b.WriteString("  " + l + "\n")
		}
		if f.PromptKept {
			b.WriteString("  The prompt text differs from the source's: yours is kept.\n")
		}
	}
	if len(p.NotTouched) > 0 {
		b.WriteString("\nLeft alone:\n")
		for _, l := range p.NotTouched {
			b.WriteString("  " + l + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// TryUpdate loads the definition as the update would leave it, in a copy,
// and writes nothing to the team.
func TryUpdate(p *UpdatePlan) (*Factory, error) {
	tmp, err := os.MkdirTemp("", "rigroll-def-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	root := filepath.Join(tmp, "factory")
	if err := os.CopyFS(root, os.DirFS(p.Live)); err != nil {
		return nil, fmt.Errorf("The team's definition could not be copied to check it: %v. %s", err, NothingChanged)
	}
	for _, f := range p.Files {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(f.Path)), f.New, 0o644); err != nil {
			return nil, err
		}
	}
	def, err := Load(root)
	if err != nil {
		return nil, fmt.Errorf("The updated definition would not load: %s\n%s", problemsText(err), NothingChanged)
	}
	return def, nil
}

// WriteUpdate keeps the files the update replaces in a new folder under
// backups, then writes the new ones. It returns the backup folder. When a
// file changed since the plan was made, it writes nothing.
func WriteUpdate(p *UpdatePlan, backups string) (string, error) {
	for _, f := range p.Files {
		now, err := os.ReadFile(filepath.Join(p.Live, filepath.FromSlash(f.Path)))
		if err != nil || !bytes.Equal(now, f.Old) {
			return "", fmt.Errorf("%s changed since the update was worked out; look again. %s", f.Path, NothingChanged)
		}
	}
	dir, err := newBackup(backups)
	if err != nil {
		return "", err
	}
	man := UpdateBackup{Time: time.Now().UTC(), Source: p.Source}
	for _, f := range p.Files {
		dst := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(dst, f.Old, 0o644); err != nil {
			return "", err
		}
		man.Files = append(man.Files, f.Path)
	}
	if err := writeManifest(dir, man); err != nil {
		return "", err
	}
	for i, f := range p.Files {
		if err := writeFile(filepath.Join(p.Live, filepath.FromSlash(f.Path)), f.New, 0o644); err != nil {
			old := map[string][]byte{}
			for _, g := range p.Files[:i+1] {
				old[g.Path] = g.Old
			}
			return "", fmt.Errorf("%s could not be written: %v. %s", f.Path, err, afterFailure(p.Live, old, dir))
		}
	}
	return dir, nil
}

func newBackup(backups string) (string, error) {
	if err := os.MkdirAll(backups, 0o755); err != nil {
		return "", err
	}
	base := time.Now().UTC().Format("20060102T150405Z")
	for n := 0; ; n++ {
		name := base
		if n > 0 {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		dir := filepath.Join(backups, name)
		if err := os.Mkdir(dir, 0o755); err == nil {
			return dir, nil
		} else if !os.IsExist(err) {
			return "", err
		}
	}
}

func writeManifest(dir string, m UpdateBackup) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0o644)
}

// RestoreBackup puts the files kept in one backup folder back into live.
func RestoreBackup(dir, live string) error {
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return err
	}
	var m UpdateBackup
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	old := map[string][]byte{}
	var lost []string
	var why error
	for _, rel := range m.Files {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			lost, why = append(lost, rel), err
			continue
		}
		old[rel] = b
	}
	left, werr := putBack(live, old)
	if why == nil {
		why = werr
	}
	if lost = append(lost, left...); len(lost) > 0 {
		return fmt.Errorf("could not write %s (%w)", strings.Join(lost, ", "), why)
	}
	return nil
}

// LastBackup is the newest backup folder not undone yet, "" when there is
// none.
func LastBackup(backups string) (string, UpdateBackup, error) {
	ents, err := os.ReadDir(backups)
	if err != nil && !os.IsNotExist(err) {
		return "", UpdateBackup{}, err
	}
	var names []string
	for _, e := range ents {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	// Names are times, so the newest sorts last; a "-n" suffix comes after
	// its own second.
	sort.Slice(names, func(i, j int) bool { return backupKey(names[i]) < backupKey(names[j]) })
	for k := len(names) - 1; k >= 0; k-- {
		dir := filepath.Join(backups, names[k])
		b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			continue
		}
		var m UpdateBackup
		if json.Unmarshal(b, &m) != nil || m.Undone {
			continue
		}
		return dir, m, nil
	}
	return "", UpdateBackup{}, nil
}

func backupKey(name string) string {
	base, n, _ := strings.Cut(name, "-")
	return fmt.Sprintf("%s-%06s", base, n)
}

// UndoUpdate puts back the files of the last update not undone yet and
// marks it undone. The definition must load afterwards, or nothing is
// changed. It returns the backup folder and its manifest.
func UndoUpdate(live, backups string) (string, UpdateBackup, error) {
	dir, m, err := LastBackup(backups)
	if err != nil {
		return "", m, err
	}
	if dir == "" {
		return "", m, errors.New("There is no update to undo: no earlier update of the team's definition was kept.")
	}
	now := map[string][]byte{}
	for _, rel := range m.Files {
		b, err := os.ReadFile(filepath.Join(live, filepath.FromSlash(rel)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", m, fmt.Errorf("%s cannot be read: %v. %s", rel, err, NothingChanged)
		}
		now[rel] = b // nil when it is not there
	}
	if err := RestoreBackup(dir, live); err != nil {
		return "", m, fmt.Errorf("The old files could not be put back: %v. %s", err, afterFailure(live, now, dir))
	}
	if _, err := Load(live); err != nil {
		return "", m, fmt.Errorf("With the old files back the definition would not load: %s\n%s", problemsText(err), afterFailure(live, now, dir))
	}
	m.Undone = true
	if err := writeManifest(dir, m); err != nil {
		return "", m, err
	}
	return dir, m, nil
}

package ofs

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// A role runs as one or more copies named <role>-<n>, so a worker's own
// name may not look like a copy's.
var copyLike = regexp.MustCompile(`-[0-9]+$`)

// scale reads a worker's x-rig-roll.scale: how few and how many copies of it
// may run. Missing means 1 and 1. The foreman is always exactly one.
func (l *loader) scale(file, name, role string, raw map[string]any) (int, int) {
	title := DisplayName(name)
	if copyLike.MatchString(name) {
		l.problem(file, "%s: a worker's name may not end in a dash and a number, because copies of a worker are named that way (%s-1, %s-2). Rename the folder.", title, name, name)
	}
	ext := object(raw[ownKey])
	v, set := ext["scale"]
	if !set {
		return 1, 1
	}
	sc := object(v)
	if sc == nil {
		l.problem(file, "%s: write x-rig-roll.scale as lowest and highest, for example lowest: 1 and highest: 2.", title)
		return 1, 1
	}
	if role == "foreman" {
		l.f.Warnings = append(l.f.Warnings, fmt.Sprintf("%s leads the team and always runs as exactly one, so its scale setting is ignored.", title))
		return 1, 1
	}
	num := func(key string, def int) (int, bool) {
		v, ok := sc[key]
		if !ok {
			return def, true
		}
		if n, ok := score(v); ok && n == float64(int(n)) {
			return int(n), true
		}
		l.problem(file, "%s: %s must be a whole number.", title, key)
		return def, false
	}
	lo, ok1 := num("lowest", 1)
	hi, ok2 := num("highest", max(lo, 1))
	if !ok1 || !ok2 {
		return 1, 1
	}
	switch {
	case lo < 0:
		l.problem(file, "%s: lowest must be 0 or more.", title)
	case hi < 1:
		l.problem(file, "%s: highest must be at least 1.", title)
	case hi < lo:
		l.problem(file, "%s: highest must be at least lowest.", title)
	default:
		return lo, hi
	}
	return 1, 1
}

// DisplayName is a worker name as the owner reads it: "code-review" is
// "Code review".
func DisplayName(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "-", " "), "_", " ")
	if s == "" {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// SetScale writes a worker's lowest and highest number of copies into its
// worker.md (x-rig-roll.scale), keeping the rest of the file. The factory
// is loaded again to check it; on any problem the old file is put back and
// the problem returned.
func SetScale(root, worker string, lowest, highest int) error {
	path := filepath.Join(root, "workers", worker, "worker.md")
	old, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("There is no worker %q.", worker)
	}
	front, body, err := splitFront(string(old))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(front), &doc); err != nil {
		return fmt.Errorf("%s: the front matter cannot be read: %w", path, err)
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	top := doc.Content[0]
	ext := mapChild(top, ownKey)
	sc := mapChild(ext, "scale")
	setInt(sc, "lowest", lowest)
	setInt(sc, "highest", highest)
	encoded, err := marshal(&doc)
	if err != nil {
		return err
	}
	out := "---\n" + string(encoded) + "---\n" + body
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
		return err
	}
	if _, err := Load(root); err != nil {
		os.WriteFile(path, old, 0o644)
		return err
	}
	return nil
}

// splitFront cuts a worker.md, which must have front matter, into it and the
// body.
func splitFront(src string) (string, string, error) {
	front, body, fenced, closed := cutFrontMatter(strings.ReplaceAll(src, "\r\n", "\n"))
	switch {
	case !fenced:
		return "", "", fmt.Errorf("it does not start with a --- front matter fence")
	case !closed:
		return "", "", fmt.Errorf("it has no closing --- fence")
	}
	return front, body, nil
}

// keyAt is where key's value stands in a mapping node's content, -1 when the
// mapping has no such key.
func keyAt(n *yaml.Node, key string) int {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return i + 1
		}
	}
	return -1
}

// setKey sets key in a mapping node, adding it at the end when it is new.
func setKey(n *yaml.Node, key string, v *yaml.Node) {
	if i := keyAt(n, key); i >= 0 {
		n.Content[i] = v
		return
	}
	put(n, key, v)
}

func mapChild(n *yaml.Node, key string) *yaml.Node {
	if i := keyAt(n, key); i >= 0 && n.Content[i].Kind == yaml.MappingNode {
		return n.Content[i]
	}
	v := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	setKey(n, key, v)
	return v
}

func setInt(n *yaml.Node, key string, v int) {
	setKey(n, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprint(v)})
}

package ofs

import (
	"bytes"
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
	title := displayName(name)
	if copyLike.MatchString(name) {
		l.problem(file, "%s: a worker's name may not end in a dash and a number, because copies of a worker are named that way (%s-1, %s-2). Rename the folder.", title, name, name)
	}
	ext := object(raw["x-rig-roll"])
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
		switch n := v.(type) {
		case int:
			return n, true
		case int64:
			return int(n), true
		case uint64:
			return int(n), true
		case float64:
			if n == float64(int(n)) {
				return int(n), true
			}
		}
		l.problem(file, "%s: %s must be a whole number.", title, key)
		return def, false
	}
	lo, ok1 := num("lowest", 1)
	hi, ok2 := num("highest", lo)
	if !ok1 || !ok2 {
		return 1, 1
	}
	if _, set := sc["highest"]; !set && hi < 1 {
		hi = 1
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

// displayName is a worker name as the owner reads it: "code-review" is
// "Code review".
func displayName(s string) string {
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
	ext := mapChild(top, "x-rig-roll")
	sc := mapChild(ext, "scale")
	setInt(sc, "lowest", lowest)
	setInt(sc, "highest", highest)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	enc.Close()
	out := "---\n" + buf.String() + "---\n" + body
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
		return err
	}
	if _, err := Load(root); err != nil {
		os.WriteFile(path, old, 0o644)
		return err
	}
	return nil
}

// splitFront cuts a worker.md into its front matter and its body.
func splitFront(src string) (string, string, error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	if !strings.HasPrefix(src, "---\n") {
		return "", "", fmt.Errorf("it does not start with a --- front matter fence")
	}
	rest := src[4:]
	if strings.HasPrefix(rest, "---\n") {
		return "", rest[4:], nil
	}
	i := strings.Index(rest, "\n---\n")
	if i < 0 {
		if strings.HasSuffix(rest, "\n---") {
			return rest[:len(rest)-4], "", nil
		}
		return "", "", fmt.Errorf("it has no closing --- fence")
	}
	return rest[:i+1], rest[i+5:], nil
}

func mapChild(n *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			if v := n.Content[i+1]; v.Kind == yaml.MappingNode {
				return v
			}
			n.Content[i+1] = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			return n.Content[i+1]
		}
	}
	v := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
	return v
}

func setInt(n *yaml.Node, key string, v int) {
	val := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprint(v)}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			n.Content[i+1] = val
			return
		}
	}
	n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, val)
}

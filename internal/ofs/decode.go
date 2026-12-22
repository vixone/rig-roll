package ofs

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

//go:embed schemas/*.schema.json schemas/LICENSE schemas/0.2.0/*.schema.json schemas/0.2.0/LICENSE
var schemaFiles embed.FS

type schemaSet map[string]*jsonschema.Schema

type offlineLoader struct{}

func (offlineLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("schema %q is not embedded", url)
}

// schemaSets holds the schemas of every version Load reads. A folder is
// checked only against those of the version it declares.
var schemaSets = map[string]func() (schemaSet, error){
	Dialect01:  sync.OnceValues(func() (schemaSet, error) { return compileSchemas("schemas") }),
	Dialect020: sync.OnceValues(func() (schemaSet, error) { return compileSchemas("schemas/0.2.0") }),
}

func compileSchemas(dir string) (schemaSet, error) {
	c := jsonschema.NewCompiler()
	c.UseLoader(offlineLoader{})
	files, err := schemaFiles.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	const base = "https://open-factory-spec.invalid/schemas/"
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".schema.json") {
			continue
		}
		data, err := schemaFiles.ReadFile(dir + "/" + file.Name())
		if err != nil {
			return nil, err
		}
		var doc any
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
		// The pinned files have no $id. Give them a shared retrieval base for relative refs.
		if err := c.AddResource(base+file.Name(), doc); err != nil {
			return nil, err
		}
	}
	out := make(schemaSet)
	for _, file := range files {
		if kind, ok := strings.CutSuffix(file.Name(), ".schema.json"); ok {
			out[kind], err = c.Compile(base + file.Name())
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

type document struct {
	raw  map[string]any
	node *yaml.Node
	body string
}

var lineEndings = strings.NewReplacer("\r\n", "\n", "\r", "\n")

func (l *loader) decode(file string, data []byte, schema *jsonschema.Schema) document {
	if !utf8.Valid(data) {
		l.problem(file, "Save this file as UTF-8.")
		return document{}
	}
	source := lineEndings.Replace(string(data))
	markdown := strings.HasSuffix(file, ".md")
	var doc document
	if markdown {
		first, rest, ok := strings.Cut(source, "\n")
		if !ok || first != "---" {
			l.problem(file, "Start this file with a --- frontmatter fence.")
			return doc
		}
		offset := 0
		for {
			line, tail, more := strings.Cut(rest, "\n")
			if line == "---" {
				doc.body = tail
				source = source[len(first)+1 : len(first)+1+offset]
				break
			}
			if !more {
				l.problem(file, "Close the YAML frontmatter with a --- fence on its own line.")
				return doc
			}
			offset += len(line) + 1
			rest = tail
		}
		if resourceKind(file) == "scorer" && strings.TrimSpace(doc.body) == "" {
			l.problem(file, "Add a non-empty scorer rubric after the frontmatter.")
		}
	}
	d := yaml.NewDecoder(strings.NewReader(source))
	var node, extra yaml.Node
	switch err := d.Decode(&node); {
	case err == io.EOF && markdown:
		doc.raw = make(map[string]any)
	case err == io.EOF:
		l.problem(file, "Write a single YAML mapping; this file is empty.")
	case err != nil:
		l.problem(file, "Fix the YAML: %v.", err)
	default:
		if err := d.Decode(&extra); err != io.EOF {
			l.problem(file, "Write a single YAML mapping with no trailing document or invalid content.")
		}
		root := node.Content[0]
		if root.Kind != yaml.MappingNode {
			l.problem(file, "Use a YAML mapping, not a scalar or list.")
			break
		}
		doc.node = root
		conv := yamlConversion{l: l, file: file, visiting: make(map[*yaml.Node]bool), remaining: 10000 + len(source)*4}
		doc.raw = object(conv.value(root, 0))
	}
	if doc.raw != nil {
		if err := schema.Validate(doc.raw); err != nil {
			if failure, ok := err.(*jsonschema.ValidationError); ok {
				l.schemaProblems(file, failure.DetailedOutput())
			} else {
				l.problem(file, "Cannot validate this document: %v.", err)
			}
		}
	}
	return doc
}

func (l *loader) schemaProblems(file string, unit *jsonschema.OutputUnit) {
	if len(unit.Errors) != 0 {
		for i := range unit.Errors {
			l.schemaProblems(file, &unit.Errors[i])
		}
		return
	}
	location := unit.InstanceLocation
	if location == "" {
		location = "document"
	}
	if unit.Error != nil {
		l.problem(file, "%s: %s.", location, unit.Error)
	}
}

type yamlConversion struct {
	l         *loader
	file      string
	visiting  map[*yaml.Node]bool
	remaining int
}

func (c *yamlConversion) value(n *yaml.Node, depth int) any {
	if c.remaining <= 0 {
		return nil
	}
	c.remaining--
	if c.remaining == 0 || depth > 1000 {
		c.l.problem(c.file, "Reduce YAML nesting or alias expansion near line %d.", n.Line)
		return nil
	}
	if c.visiting[n] {
		c.l.problem(c.file, "Remove the cyclic YAML alias near line %d.", n.Line)
		return nil
	}
	c.visiting[n] = true
	defer delete(c.visiting, n)
	switch n.Kind {
	case yaml.AliasNode:
		return c.value(n.Alias, depth+1)
	case yaml.MappingNode:
		if n.ShortTag() != "!!map" {
			c.l.problem(c.file, "Use a standard YAML mapping on line %d; tag %q is not supported.", n.Line, n.Tag)
		}
		m := make(map[string]any)
		for i := 0; i < len(n.Content); i += 2 {
			key, value := n.Content[i], n.Content[i+1]
			name, ok := c.value(key, depth+1).(string)
			if !ok {
				c.l.problem(c.file, "Use a string mapping key on YAML line %d.", key.Line)
			}
			v := c.value(value, depth+1)
			if !ok {
				continue
			}
			if _, exists := m[name]; exists {
				c.l.problem(c.file, "Duplicate YAML key %q on line %d.", name, key.Line)
				continue
			}
			m[name] = v
		}
		return m
	case yaml.SequenceNode:
		if n.ShortTag() != "!!seq" {
			c.l.problem(c.file, "Use a standard YAML sequence on line %d; tag %q is not supported.", n.Line, n.Tag)
		}
		a := make([]any, 0, len(n.Content))
		for _, child := range n.Content {
			a = append(a, c.value(child, depth+1))
		}
		return a
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!str":
			return n.Value
		case "!!timestamp":
			var value any
			if err := n.Decode(&value); err == nil {
				return n.Value
			}
		case "!!null", "!!bool", "!!int", "!!float":
			var v any
			if err := n.Decode(&v); err == nil {
				if f, ok := v.(float64); !ok || (!math.IsInf(f, 0) && !math.IsNaN(f)) {
					return v
				}
			}
		}
		c.l.problem(c.file, "Use a JSON-compatible YAML value on line %d.", n.Line)
	}
	return nil
}

func entries(n *yaml.Node) []*yaml.Node {
	if n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n != nil && n.Kind == yaml.MappingNode {
		return n.Content
	}
	return nil
}

func keyName(n *yaml.Node) string {
	if n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n.Value
}

func child(n *yaml.Node, key string) *yaml.Node {
	items := entries(n)
	for i := 0; i < len(items); i += 2 {
		if keyName(items[i]) == key {
			return items[i+1]
		}
	}
	return nil
}

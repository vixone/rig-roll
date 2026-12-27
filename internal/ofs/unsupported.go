package ofs

import (
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Parts of a folder that rig-roll cannot honour: hooks, which it
// does not run, and shared parts, which it does not fetch. SPEC.md §4 and
// §4.1 want such a folder refused, not run without them, so Load (for
// "0.2.0") and Import (for every dialect) ask unsupported first and stop when
// it finds anything. Only ImportWithoutHooks goes on, and only past hooks.
//
// The reads are lenient on purpose: a file with another fault, a duplicate
// key or a YAML merge must not hide a hook from Import's converter, which
// would leave it out.

// unsupportedNodesMost bounds the values looked at in one folder, so YAML
// aliases cannot make the walk endless.
const unsupportedNodesMost = 100000

type unsupportedFinder struct {
	problems []Problem
	left     int
}

// unsupported lists every such part of the folder, each with its file.
func unsupported(root *os.Root) []Problem {
	u := &unsupportedFinder{left: unsupportedNodesMost}
	docs := map[string]*yaml.Node{}
	kinds := map[string][]string{}
	fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		parts := strings.Split(name, "/")
		if parts[0] == "imports" && !d.IsDir() {
			u.add(name, "This file in imports/ brings in shared parts from another place, and rig-roll cannot fetch them.")
			return nil
		}
		if d.IsDir() {
			if len(parts) == 2 && parts[0] == "workers" && strings.HasPrefix(parts[1], "@") {
				u.add(name, "This folder changes shared workers of %s, and rig-roll cannot fetch them.", strings.TrimPrefix(parts[1], "@"))
				return fs.SkipDir
			}
			return nil
		}
		kind := resourceKind(name)
		if kind == "" {
			return nil
		}
		data, err := importRead(root, name)
		if err != nil {
			return nil
		}
		var node *yaml.Node
		if strings.HasSuffix(name, ".md") {
			node, _, err = splitFrontMatter(data)
		} else {
			node, err = parseMapping(data)
		}
		if err == nil {
			docs[name] = node
			kinds[kind] = append(kinds[kind], name)
		}
		return nil
	})

	top := docs[manifest]
	for _, n := range u.values(top, "hooks") {
		u.hooks(manifest, "hooks", n, "is for every worker")
	}
	// A worker that has hooks of its own, even an empty list, does not take
	// the defaults' hooks.
	var takers []string
	for _, file := range kinds["worker"] {
		own := false
		for _, n := range u.values(docs[file], "hooks") {
			own = own || !isNull(n)
			u.hooks(file, "hooks", n, "is for this worker")
		}
		if !own {
			takers = append(takers, path.Base(path.Dir(file)))
		}
	}
	for _, key := range []string{"workerDefaults", "agentDefaults"} {
		for _, defaults := range u.values(top, key) {
			if len(takers) > 0 || len(kinds["worker"]) == 0 {
				for _, n := range u.values(defaults, "hooks") {
					u.hooks(manifest, key+".hooks", n, "in "+key+" is for the workers without hooks of their own ("+strings.Join(takers, ", ")+")")
				}
			}
			u.runs(manifest, key, defaults)
		}
	}
	for _, n := range u.values(top, "scorerDefaults") {
		u.runs(manifest, "scorerDefaults", n)
	}
	u.extends(manifest, "The factory", top)
	for _, bp := range u.values(top, "blueprint") {
		u.scope("The blueprint", bp)
	}

	for _, file := range kinds["worker"] {
		u.extends(file, "This worker", docs[file])
		u.runs(file, "", docs[file])
		u.workers(file, "spawnableBy", "spawnableBy", docs[file])
	}
	for _, file := range kinds["automation"] {
		u.extends(file, "This automation", docs[file])
		u.runs(file, "", docs[file])
		u.workers(file, "This automation", "worker", docs[file])
	}
	for _, file := range kinds["runner"] {
		u.extends(file, "This runner", docs[file])
	}
	for _, file := range kinds["scorer"] {
		u.extends(file, "This scorer", docs[file])
		u.runs(file, "", docs[file])
		u.workers(file, "This scorer", "workers", docs[file])
	}
	for _, file := range kinds["benchmark-suite"] {
		u.workers(file, "This benchmark", "worker", docs[file])
		for _, n := range u.values(docs[file], "correctnessScorer") {
			u.runs(file, "correctnessScorer", n)
		}
		for _, list := range u.values(docs[file], "configurations") {
			for _, c := range items(list) {
				u.runs(file, "configurations", c)
				for _, ws := range u.values(c, "workers") {
					for _, w := range items(ws) {
						u.workers(file, "This benchmark", "worker", w)
						u.runs(file, "configurations", w)
					}
				}
			}
		}
	}
	if u.left <= 0 {
		u.add("", "Reduce YAML nesting or aliases; this folder is too large to check for hooks and shared parts.")
	}
	sort.SliceStable(u.problems, func(i, j int) bool { return u.problems[i].File < u.problems[j].File })
	return u.problems
}

func (u *unsupportedFinder) add(file, format string, args ...any) {
	u.put(Problem{File: file, Message: fmt.Sprintf(format, args...)})
}

func (u *unsupportedFinder) put(p Problem) {
	if slices.Contains(u.problems, p) {
		return
	}
	u.problems = append(u.problems, p)
}

// values gives every value a mapping has for key: duplicates and the ones
// a YAML merge (<<) brings in too.
func (u *unsupportedFinder) values(n *yaml.Node, key string) []*yaml.Node {
	var out []*yaml.Node
	u.each(n, 0, func(k string, v *yaml.Node) {
		if k == key {
			out = append(out, v)
		}
	})
	return out
}

func (u *unsupportedFinder) each(n *yaml.Node, depth int, do func(string, *yaml.Node)) {
	n = resolve(n)
	if n == nil || n.Kind != yaml.MappingNode || depth > 100 {
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if u.left--; u.left < 0 {
			return
		}
		k, v := resolve(n.Content[i]), resolve(n.Content[i+1])
		if k == nil || v == nil || k.Kind != yaml.ScalarNode {
			continue
		}
		if k.Value == "<<" {
			u.each(v, depth+1, do)
			for _, m := range items(v) {
				u.each(m, depth+1, do)
			}
			continue
		}
		do(k.Value, v)
	}
}

func (u *unsupportedFinder) hooks(file, setting string, n *yaml.Node, whose string) {
	if isNull(n) {
		return
	}
	list := items(n)
	if n.Kind != yaml.SequenceNode {
		list = []*yaml.Node{n} // Not a list: still a hook someone meant.
	}
	for _, h := range list {
		name, _ := scalar(h)
		for _, key := range []string{"name", "path"} {
			if v, ok := scalar(get(h, key)); ok {
				name = v
			}
		}
		name = cmp.Or(name, "unnamed")
		about := ""
		if v, ok := scalar(get(h, "format")); ok {
			about = " (format " + v + ")"
		}
		kind := "hook"
		for _, s := range u.values(h, "strict") {
			if v, _ := scalar(s); strings.EqualFold(v, "true") {
				kind = "strict hook"
			}
		}
		u.put(Problem{File: file, Hook: setting,
			Message: fmt.Sprintf("The %s %q%s %s, and rig-roll does not run hooks.", kind, name, about, whose)})
	}
}

func (u *unsupportedFinder) extends(file, what string, n *yaml.Node) {
	for _, v := range u.values(n, "extends") {
		if isNull(v) {
			continue
		}
		list := []*yaml.Node{v}
		if v.Kind == yaml.SequenceNode {
			list = items(v)
		}
		for _, ref := range list {
			u.add(file, "%s extends the shared part %q, and rig-roll cannot fetch it.", what, sharedName(ref))
		}
	}
}

// sharedName writes a shared reference out: a string as it is, and a
// { source, path?, name } mapping in one line.
func sharedName(n *yaml.Node) string {
	if s, ok := scalar(n); ok {
		return s
	}
	var parts []string
	for _, key := range []string{"source", "path", "name"} {
		if s, ok := scalar(get(n, key)); ok {
			parts = append(parts, s)
		}
	}
	return cmp.Or(strings.Join(parts, " "), "unnamed")
}

func (u *unsupportedFinder) scope(what string, n *yaml.Node) {
	if u.left <= 0 {
		return
	}
	u.extends(manifest, what, n)
	u.workers(manifest, what, "worker", n)
	for _, stages := range u.values(n, "stages") {
		u.each(stages, 0, func(name string, stage *yaml.Node) {
			u.scope(fmt.Sprintf("Stage %q", name), stage)
		})
	}
}

// workers refuses shared worker references; a local worker's name has no
// slash.
func (u *unsupportedFinder) workers(file, what, key string, n *yaml.Node) {
	for _, v := range u.values(n, key) {
		list := []*yaml.Node{v}
		if v.Kind == yaml.SequenceNode {
			list = items(v)
		}
		for _, w := range list {
			if s, _ := scalar(w); strings.Contains(s, "/") {
				u.add(file, "%s names the shared worker %q, and rig-roll cannot fetch it.", what, s)
			}
		}
	}
}

// runs refuses a shared runner and a shared model router in one set of run
// settings; where names the settings when they are not the whole file.
func (u *unsupportedFinder) runs(file, where string, n *yaml.Node) {
	if where != "" {
		where += "."
	}
	for _, v := range u.values(n, "runner") {
		if s, _ := scalar(v); strings.Contains(s, "/") {
			u.add(file, "%srunner names the shared runner %q, and rig-roll cannot fetch it.", where, s)
		}
	}
	models := u.values(n, "model")
	for _, h := range u.values(n, "harness") {
		models = append(models, u.values(h, "model")...)
	}
	for _, v := range models {
		if s, _ := scalar(v); strings.HasPrefix(s, "router:") {
			u.add(file, "%smodel names the shared model router %q, and rig-roll cannot fetch it.", where, strings.TrimPrefix(s, "router:"))
		}
	}
}

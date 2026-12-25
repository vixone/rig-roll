package ofs

import (
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// The switches of a team that live in factory.yaml, under x-rig-roll:
// smallRoute (the Lead may send small work straight to the builder; on when
// it is not set) and auto (auto mode; off when it is not set). The folder is
// their only stored copy, so an exported team keeps them. scaling (off when
// it is not set) is only what a new team starts with: from then on the
// team's own settings hold it.

const (
	smallRouteKey = "smallRoute"
	autoKey       = "auto"
	scalingKey    = "scaling"
)

// loadSwitches reads x-rig-roll.smallRoute, x-rig-roll.auto and the rest.
func (l *loader) loadSwitches(f *Factory) {
	ext := object(f.Raw[ownKey])
	read := func(key, what string, def bool) bool {
		v, ok := ext[key]
		if !ok {
			return def
		}
		b, ok := v.(bool)
		if !ok {
			l.problem("factory.yaml", "Set x-rig-roll.%s to true or false: %s.", key, what)
			return def
		}
		return b
	}
	f.SmallRoute = read(smallRouteKey, "whether the Lead may send small work straight to the builder", true)
	f.Auto = read(autoKey, "whether the team goes on without asking", false)
	f.Scaling = read(scalingKey, "whether a new team starts with Scaling on", false)
	f.Goals = read("goals", "whether a task is a goal that is split into pieces", false)
	if v, ok := ext["ends"]; ok {
		if f.Report = v == "report"; !f.Report {
			l.problem("factory.yaml", "Set x-rig-roll.ends to report, or leave it out: with report a task ends in a result and not in a merge.")
		}
	}
	if f.Goals && f.Report {
		l.problem("factory.yaml", "Leave out x-rig-roll.goals or x-rig-roll.ends: a research team has no pieces to build.")
	}
}

// SetSwitches writes x-rig-roll.smallRoute and x-rig-roll.auto into
// factory.yaml, each only when it is given, and keeps the rest of the file,
// comments included. A file that already says so is not written. The factory
// is loaded again to check it; on any problem the old file is put back and
// the problem returned.
func SetSwitches(root string, smallRoute, auto *bool) error {
	return setSwitches(root, map[string]*bool{smallRouteKey: smallRoute, autoKey: auto})
}

// SetScaling writes x-rig-roll.scaling the same way.
func SetScaling(root string, on bool) error {
	return setSwitches(root, map[string]*bool{scalingKey: &on})
}

func setSwitches(root string, set map[string]*bool) error {
	path := filepath.Join(root, "factory.yaml")
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(old, &doc); err != nil {
		return fmt.Errorf("%s cannot be read: %w", path, err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("%s is not a YAML mapping.", path)
	}
	top := doc.Content[0]
	// Settings written as an alias are written out here, so the switches do
	// not change what the alias stands for elsewhere.
	for i := 0; i+1 < len(top.Content); i += 2 {
		if v := top.Content[i+1]; top.Content[i].Value == ownKey && v.Kind == yaml.AliasNode {
			left := ownNodesMost
			own := plainCopy(v, &left)
			if own == nil {
				return fmt.Errorf("%s: x-rig-roll is an alias too large to write out. Write its settings under x-rig-roll itself.", path)
			}
			top.Content[i+1] = own
		}
	}
	changed := false
	ext := mapChild(top, ownKey)
	for _, key := range []string{smallRouteKey, autoKey, scalingKey} {
		if v := set[key]; v != nil {
			changed = setBool(ext, key, *v) || changed
		}
	}
	if !changed {
		return nil
	}
	out, err := marshal(&doc)
	if err != nil {
		return err
	}
	if err := swapFile(path, out); err != nil {
		return err
	}
	if _, err := Load(root); err != nil {
		if perr := swapFile(path, old); perr != nil {
			return fmt.Errorf("%w\nThe old factory.yaml could not be put back: %v", err, perr)
		}
		return err
	}
	return nil
}

// setBool sets key and says whether that changed anything.
func setBool(n *yaml.Node, key string, v bool) bool {
	want := fmt.Sprint(v)
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != key {
			continue
		}
		o := n.Content[i+1]
		var have bool
		if o.Kind == yaml.ScalarNode && o.ShortTag() == "!!bool" && o.Decode(&have) == nil && have == v {
			return false
		}
		n.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: want,
			HeadComment: o.HeadComment, LineComment: o.LineComment, FootComment: o.FootComment}
		return true
	}
	n.Content = append(n.Content, str(key), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: want})
	return true
}

// swapFile replaces a file of a factory folder in one step, with its mode
// kept. The temporary file is made beside the folder, not in it, because
// every file in the folder is part of the factory.
func swapFile(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(filepath.Dir(path)), ".factory-yaml-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(info.Mode().Perm())
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	return err
}

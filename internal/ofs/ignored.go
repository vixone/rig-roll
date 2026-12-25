package ofs

import (
	"path"
	"sort"
	"strings"
)

// ignoredParts are the settings Advisories names, in the order they are
// listed, each with its sentence around the names.
var ignoredParts = []struct{ key, label, tail string }{
	{"mcpServers", "MCP servers", "are not started."},
	{"secrets", "Secrets", "are not passed on to the members."},
	{"networkPolicy", "The network policy", "is not applied."},
	{"cloudProviders", "Cloud providers", "are not used."},
	{"integrations", "Integrations", "are not connected."},
	{"requiredRepos", "Required repositories", "are not fetched."},
}

// ignored lists what the folder asks for and rig-roll does not do, one plain
// sentence per kind, with the names. What stands inside a part that is not
// used itself, such as a scorer's rubric, is not listed again.
func (f *Factory) ignored() []string {
	var out []string
	say := func(label string, names []string, tail string) {
		if len(names) != 0 {
			out = append(out, label+" ("+strings.Join(names, ", ")+") "+tail)
		}
	}
	say("Runners", f.Runners, "are not used. Every member runs where rig-roll runs.")
	timed := map[string]bool{}
	for _, c := range f.Crons {
		timed[c.Automation] = true
	}
	var crons, other []string
	for _, a := range f.Automations {
		if timed[a] {
			crons = append(crons, a)
		} else {
			other = append(other, a)
		}
	}
	say("Automations", other, "are not run.")
	say("Automations", crons, "are not run as they are. Their cron times can be schedules: see Settings, Schedules.")
	say("Webhooks", f.Webhooks, "are not received.")
	say("Scorers", f.Scorers, "do not score any work.")
	say("Benchmarks", f.Benchmarks, "are not run.")
	say("Skills", f.Skills, "are not given to the members.")
	say("Routers", f.Routers, "do not choose any model.")

	for _, p := range ignoredParts {
		var names []string
		for _, a := range f.Advisories {
			if key, _, _ := strings.Cut(a.Feature, " "); key == p.key {
				names = append(names, f.askedBy(a.Where, key)...)
			}
		}
		say(p.label, names, p.tail)
	}
	say("Code forges", namesIn(f.Raw["codeForges"]), "are not used.")
	var repos []string
	for _, r := range namesIn(f.Raw["repositories"]) {
		if r != "any/any" { // the placeholder of rig-roll's own 0.1 folders
			repos = append(repos, r)
		}
	}
	say("Repositories", repos, "are not fetched. The team works in its project folder.")
	say("Scorer defaults", namesIn(f.Raw["scorerDefaults"]), "are not used.")

	for _, s := range []struct{ key, tail string }{
		{"model", "counts only when the team is made, and only if it names a model Pi offers, as provider/id. Settings > Members shows each member's model."},
		{"harness", "has no effect. Every member runs with Pi."},
		{"runner", "has no effect. Every member runs where rig-roll runs."},
	} {
		var where []string
		for _, defaults := range []string{"workerDefaults", "agentDefaults"} {
			// "included" is the placeholder of rig-roll's own 0.1 folders.
			if v := object(f.Raw[defaults])[s.key]; !empty(v) && !(s.key == "model" && v == "included") {
				where = append(where, "worker defaults")
			}
		}
		var workers []string
		for name, w := range f.Workers {
			if !empty(w.Front[s.key]) {
				workers = append(workers, "worker "+name)
			}
		}
		sort.Strings(workers)
		say("The "+s.key+" setting", append(where, workers...), s.tail)
	}
	return out
}

// askedBy says who asks for a setting: its names when it is the whole
// team's, else the worker, automation or scorer it stands in.
func (f *Factory) askedBy(where, key string) []string {
	switch where {
	case manifest:
		if names := namesIn(f.Raw[key]); len(names) != 0 && key != "networkPolicy" {
			return names
		}
		return []string{"whole team"}
	case manifest + " workerDefaults", manifest + " agentDefaults":
		return []string{"worker defaults"}
	case manifest + " scorerDefaults":
		return []string{"scorer defaults"}
	}
	dir := path.Dir(where)
	return []string{strings.TrimSuffix(path.Dir(dir), "s") + " " + path.Base(dir)}
}

// namesIn is what a list or mapping names: its texts, keys, types or
// repositories, never a value.
func namesIn(v any) []string {
	var out []string
	for key := range object(v) {
		out = append(out, key)
	}
	sort.Strings(out)
	for _, item := range array(v) {
		m := object(item)
		switch {
		case text(item) != "":
			out = append(out, text(item))
		case text(m["type"]) != "":
			out = append(out, text(m["type"]))
		case text(m["name"]) != "":
			out = append(out, text(m["owner"])+"/"+text(m["name"]))
		}
	}
	return out
}

// empty: the setting is there but asks for nothing.
func empty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	}
	return false
}

// findSkills fills Skills and Routers, which have no schema of their own,
// from the names of the scanned files.
func (l *loader) findSkills(names []string) {
	seen := map[string]bool{}
	add := func(list *[]string, kind, name string) {
		if !seen[kind+name] {
			seen[kind+name] = true
			*list = append(*list, name)
		}
	}
	for _, name := range names {
		p := strings.Split(name, "/")
		switch {
		case p[0] == "skills" && len(p) > 2:
			add(&l.f.Skills, "skill ", p[1])
		case p[0] == "workers" && len(p) > 4 && p[2] == "skills":
			add(&l.f.Skills, "skill ", p[1]+"/"+p[3])
		case p[0] == "routers" && len(p) > 1:
			add(&l.f.Routers, "router ", strings.TrimSuffix(strings.TrimSuffix(p[1], ".yaml"), ".yml"))
		}
	}
}

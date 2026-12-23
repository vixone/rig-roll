package ofs

import "sort"

// Advisory is a part of the folder that rig-roll reads and checks but does
// not act on, such as mcpServers or a skills directory.
type Advisory struct {
	Where   string
	Feature string
}

func advisory(where, feature string) Advisory {
	return Advisory{where, feature + " is read and validated but not enforced or executed by this build."}
}

func (l *loader) advise(where, feature string) {
	l.f.Advisories = append(l.f.Advisories, advisory(where, feature))
}

func (l *loader) collectAdvisories() {
	collect := func(where string, values map[string]any, keys ...string) {
		for _, key := range keys {
			// An empty network policy still asks for something: no network.
			if v := values[key]; !empty(v) || (key == "networkPolicy" && v != nil) {
				l.advise(where, key)
			}
		}
	}
	collect(manifest, l.f.Raw, "mcpServers", "secrets", "networkPolicy", "cloudProviders", "integrations")
	for _, name := range []string{"workerDefaults", "agentDefaults", "scorerDefaults"} {
		collect(manifest+" "+name, object(l.f.Raw[name]), "mcpServers", "secrets")
	}
	for _, kind := range []string{"worker", "automation", "scorer"} {
		for _, file := range l.paths(kind) {
			collect(file, l.docs[file].raw, "mcpServers", "secrets", "networkPolicy", "requiredRepos")
		}
	}
	sort.Slice(l.f.Advisories, func(i, j int) bool {
		a, b := l.f.Advisories[i], l.f.Advisories[j]
		if a.Where != b.Where {
			return a.Where < b.Where
		}
		return a.Feature < b.Feature
	})
}

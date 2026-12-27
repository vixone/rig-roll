package ofs

import "sort"

// advisory is a part of the folder that rig-roll reads and checks but does
// not act on, such as mcpServers or a skills directory.
type advisory struct{ where, key string }

func (l *loader) advise(where, key string) {
	l.f.advisories = append(l.f.advisories, advisory{where, key})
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
	sort.Slice(l.f.advisories, func(i, j int) bool {
		a, b := l.f.advisories[i], l.f.advisories[j]
		if a.where != b.where {
			return a.where < b.where
		}
		return a.key < b.key
	})
}

package ofs

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const manifest = "factory.yaml"

func workerFile(name string) string { return "workers/" + name + "/worker.md" }

func (l *loader) loadCore() {
	doc := l.docs[manifest]
	f := l.f
	f.Raw = doc.raw
	f.Name = text(f.Raw["name"])
	f.SchemaVersion = text(f.Raw["schemaVersion"])
	if doc.raw != nil && f.SchemaVersion != "0.1" {
		l.problem(manifest, "Set schemaVersion to the string \"0.1\".")
	}

	var foremen []string
	for _, file := range l.paths("worker") {
		name := path.Base(path.Dir(file))
		doc := l.docs[file]
		role := text(doc.raw["workerRole"])
		if role == "" {
			role = "custom"
		}
		if role == "foreman" {
			foremen = append(foremen, name)
		}
		w := &Worker{Name: name, Role: role, Prompt: doc.body, Front: doc.raw, Ext: l.extension(file, doc.raw)}
		w.Lowest, w.Highest = l.scale(file, name, role, doc.raw)
		f.Workers[name] = w
	}
	if len(f.Workers) == 0 {
		l.problem("", "Add at least one workers/<name>/worker.md file.")
	}
	switch len(foremen) {
	case 0:
		l.problem("", "No foreman found; set workerRole: foreman on exactly one worker.")
	case 1:
		f.Foreman = foremen[0]
	default:
		l.problem("", "Found more than one foreman (%s); keep workerRole: foreman on exactly one worker.", strings.Join(foremen, ", "))
	}

	_, hasBlueprint := f.Raw["blueprint"]
	for _, file := range l.paths("worker") {
		front := l.docs[file].raw
		if spawn, ok := front["spawnableBy"]; ok {
			if hasBlueprint {
				l.problem(file, "Remove spawnableBy when the factory has a blueprint.")
			}
			for _, name := range stringsIn(spawn) {
				l.checkWorker(file, "spawnableBy", name)
			}
		}
		l.checkRunner(file, "runner", front["runner"])
	}
	l.checkRunner(manifest, "workerDefaults.runner", object(f.Raw["workerDefaults"])["runner"])
	l.checkRunner(manifest, "scorerDefaults.runner", object(f.Raw["scorerDefaults"])["runner"])
	l.checkRepositories()
	if raw := object(f.Raw["blueprint"]); raw != nil {
		l.loadBlueprint(raw, child(doc.node, "blueprint"))
	}
	if v, ok := object(f.Raw["x-rig-roll"])["leadRoutes"]; ok {
		switch text(v) {
		case "ask":
			f.AskLead = true
		case "rig-roll":
		default:
			l.problem(manifest, "Set x-rig-roll.leadRoutes to ask (the Lead routes every task and writes every report) or rig-roll (rig-roll routes by the Reviewer's verdict).")
		}
	}
	l.loadFallbacks(f)
}

func (l *loader) paths(kind string) []string {
	var names []string
	for file := range l.files {
		if resourceKind(file) == kind {
			names = append(names, file)
		}
	}
	sort.Strings(names)
	return names
}

func (l *loader) extension(file string, raw map[string]any) Ext {
	var ext Ext
	v, ok := raw["x-workmill"]
	if !ok {
		return ext
	}
	m := object(v)
	if m == nil {
		l.problem(file, "Use a mapping for x-workmill.")
		return ext
	}
	readList := func(key string) []string {
		v, declared := m[key]
		if !declared {
			return nil
		}
		items := array(v)
		out := stringsIn(v)
		if items == nil || len(items) != len(out) {
			l.problem(file, "Use a list of strings for x-workmill.%s.", key)
			return nil
		}
		return out
	}
	ext.Command = readList("command")
	ext.RPCCommand = readList("rpcCommand")
	if len(ext.RPCCommand) > 0 && (ext.RPCCommand[0] == "" || len(ext.Command) > 0) {
		l.problem(file, "Choose one executable command or rpcCommand.")
	}
	if len(ext.Command) > 0 && strings.TrimSpace(ext.Command[0]) == "" {
		l.problem(file, "Set x-workmill.command's first argument to an executable name.")
	}
	for _, arg := range ext.Command {
		if strings.ContainsRune(arg, 0) {
			l.problem(file, "Remove NUL characters from x-workmill.command arguments.")
			break
		}
	}
	ext.Actions = readList("actions")
	if v, ok := m["priceItem"]; ok {
		if s, ok := v.(string); ok {
			ext.PriceItem = s
		} else {
			l.problem(file, "Use a string for x-workmill.priceItem.")
		}
	}
	if v, ok := m["capCents"]; ok {
		ext.CapSet = true
		switch n := v.(type) {
		case int:
			ext.CapCents = int64(n)
		case int64:
			ext.CapCents = n
		default:
			ext.CapCents = -1
		}
		if ext.CapCents < 0 || ext.CapCents > 1_000_000_000_000_00 {
			l.problem(file, "Use a whole number of cents from 0 to 100000000000000 for x-workmill.capCents.")
		}
	}
	return ext
}

func (l *loader) checkWorker(file, field, name string) {
	if name != "" && l.f.Workers[name] == nil {
		l.problem(file, "%s names worker %q, but that worker does not exist.", field, name)
	}
}

func (l *loader) checkStage(file, field, name string) {
	if name != "" && !l.stages[name] {
		l.problem(file, "%s names blueprint stage %q, but that stage does not exist.", field, name)
	}
}

func (l *loader) checkRunner(file, field string, value any) {
	if name := text(value); name != "" {
		if _, ok := l.files["runners/"+name+".yaml"]; !ok || strings.Contains(name, "/") {
			l.problem(file, "%s names runner %q, but runners/%s.yaml is missing.", field, name, name)
		}
	}
}

func (l *loader) checkRepositories() {
	type repoName struct{ owner, name string }
	forges := stringsIn(l.f.Raw["codeForges"])
	repos := make(map[repoName]map[string]bool)
	for i, v := range array(l.f.Raw["repositories"]) {
		m := object(v)
		r := repoName{text(m["owner"]), text(m["name"])}
		if r.owner == "" || r.name == "" {
			continue
		}
		forge := text(m["codeForge"])
		if forge == "" {
			switch {
			case len(forges) == 1:
				forge = forges[0]
			case len(forges) > 1:
				l.problem(manifest, "Set repositories[%d].codeForge for %s/%s because the factory lists multiple codeForges.", i, r.owner, r.name)
			}
		}
		if repos[r] == nil {
			repos[r] = make(map[string]bool)
		}
		repos[r][forge] = true
	}
	for _, kind := range []string{"worker", "automation"} {
		for _, file := range l.paths(kind) {
			for i, v := range array(l.docs[file].raw["requiredRepos"]) {
				m := object(v)
				r := repoName{text(m["owner"]), text(m["name"])}
				if r.owner == "" || r.name == "" {
					continue
				}
				forge := text(m["codeForge"])
				matches := repos[r]
				switch {
				case forge == "" && len(matches) > 1:
					l.problem(file, "Set requiredRepos[%d].codeForge because %s/%s is declared on multiple forges.", i, r.owner, r.name)
				case len(matches) == 0 || (forge != "" && !matches[forge]):
					l.problem(file, "requiredRepos[%d] refers to %s/%s (codeForge %q), which is not declared in factory.yaml.", i, r.owner, r.name, forge)
				}
			}
		}
	}
}

func (l *loader) loadBlueprint(raw map[string]any, node *yaml.Node) {
	worker := text(raw["worker"])
	l.checkWorker(manifest, "blueprint.worker", worker)
	if w := l.f.Workers[worker]; worker != "" && (w == nil || w.Role != "foreman") {
		l.problem(manifest, "Set blueprint.worker to the foreman; %q is not the foreman.", worker)
	}
	contains := make(map[string][]string)
	l.f.Blueprint = &Blueprint{Worker: worker, Root: l.loadScope(raw, node, worker, "blueprint", false, contains)}
	visiting := make(map[string]bool)
	done := make(map[string]bool)
	var visit func(string)
	visit = func(worker string) {
		if done[worker] {
			return
		}
		visiting[worker] = true
		for _, child := range contains[worker] {
			if visiting[child] {
				l.problem(manifest, "Worker containment cycle: %q contains nested scope worker %q, which already contains it.", worker, child)
				continue
			}
			visit(child)
		}
		delete(visiting, worker)
		done[worker] = true
	}
	for _, file := range l.paths("worker") {
		visit(path.Base(path.Dir(file)))
	}
}

func (l *loader) loadScope(raw map[string]any, node *yaml.Node, worker, where string, nested bool, contains map[string][]string) *Scope {
	scope := &Scope{Start: edges(object(raw["start"])["to"])}
	stages := object(raw["stages"])
	items := entries(child(node, "stages"))
	siblings := make(map[string]*Stage)
	for i := 0; i < len(items); i += 2 {
		name := keyName(items[i])
		m := object(stages[name])
		if m == nil || siblings[name] != nil {
			continue
		}
		if name == "end" || name == "start" || name == "foreman" {
			l.problem(manifest, "Rename stage %q in %s; that stage name is reserved.", name, where)
		}
		if l.stages[name] {
			l.problem(manifest, "Duplicate stage name %q in %s; stage names must be unique across the blueprint.", name, where)
		}
		l.stages[name] = true
		stage := &Stage{Name: name, Worker: text(m["worker"]), To: edges(m["to"])}
		scope.Stages = append(scope.Stages, stage)
		siblings[name] = stage
		stageWhere := fmt.Sprintf("stage %q", name)
		l.checkWorker(manifest, stageWhere+" worker", stage.Worker)
		stage.Prompt = text(m["prompt"])
		if p := text(object(m["prompt"])["file"]); p != "" {
			stage.Prompt = l.stagePrompt(name, p)
		}
		stage.DisplayName = text(m["displayName"])
		stage.Description = text(m["description"])
		stage.Inputs = text(m["inputs"])
		stage.Outputs = text(m["outputs"])
		gateNode := entries(child(items[i+1], "gates"))
		gates := object(m["gates"])
		seen := make(map[string]bool)
		for j := 0; j < len(gateNode); j += 2 {
			key := keyName(gateNode[j])
			if g := object(gates[key]); g != nil && !seen[key] {
				seen[key] = true
				stage.Gates = append(stage.Gates, Gate{key, text(g["when"]), text(g["prompt"]), text(g["outputs"])})
			}
		}
		isScope := object(m["stages"]) != nil
		if w := l.f.Workers[stage.Worker]; w != nil && w.Role == "foreman" && (nested || isScope) {
			l.problem(manifest, "Do not staff %s with the foreman inside a nested scope.", stageWhere)
		}
		if isScope {
			if worker != "" && stage.Worker != "" {
				contains[worker] = append(contains[worker], stage.Worker)
			}
			stage.Nested = l.loadScope(m, items[i+1], stage.Worker, stageWhere, true, contains)
		}
	}
	checkEdges := func(from string, list []Edge, start bool) {
		for _, edge := range list {
			switch {
			case start && edge.Stage == "end":
				l.problem(manifest, "%s start.to cannot target end; choose a sibling stage.", where)
			case edge.Stage != "end" && edge.Stage != "" && siblings[edge.Stage] == nil:
				l.problem(manifest, "%s in %s targets %q, which is not a sibling stage.", from, where, edge.Stage)
			}
		}
	}
	checkEdges("start.to", scope.Start, true)
	for _, s := range scope.Stages {
		checkEdges(fmt.Sprintf("stage %q to", s.Name), s.To, false)
	}
	visited := make(map[string]bool)
	var reachesEnd func(string) bool
	reachesEnd = func(name string) bool {
		if name == "end" {
			return true
		}
		if visited[name] || siblings[name] == nil {
			return false
		}
		visited[name] = true
		for _, edge := range siblings[name].To {
			if reachesEnd(edge.Stage) {
				return true
			}
		}
		return false
	}
	for _, edge := range scope.Start {
		if edge.Stage != "end" && reachesEnd(edge.Stage) {
			return scope
		}
	}
	l.problem(manifest, "In %s, end is unreachable from start; add a path to end.", where)
	return scope
}

func edges(v any) []Edge {
	if dst, ok := v.(string); ok {
		return []Edge{{Stage: dst}}
	}
	var out []Edge
	for _, item := range array(v) {
		m := object(item)
		out = append(out, Edge{Stage: text(m["stage"]), When: text(m["when"])})
	}
	return out
}

func (l *loader) stagePrompt(stage, file string) string {
	name := path.Clean(file)
	if !fs.ValidPath(name) || name == "." || strings.Contains(file, "\\") {
		l.problem(manifest, "Stage %q prompt file %q must be a relative path inside the factory root.", stage, file)
		return ""
	}
	if l.files[name] == nil {
		l.problem(manifest, "Stage %q prompt file %q is missing or is not a regular file inside the factory root.", stage, file)
		return ""
	}
	f, err := l.open(name)
	if err != nil {
		l.problem(manifest, "Cannot open stage %q prompt file %q: %v.", stage, file, err)
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, l.files[name].Size()+1))
	if err != nil {
		l.problem(manifest, "Cannot read stage %q prompt file %q: %v.", stage, file, err)
		return ""
	}
	if digest, ok := l.digests[name]; !ok || sha256.Sum256(data) != digest {
		l.problem(manifest, "Stage %q prompt file %q changed during loading; load the factory again.", stage, file)
		return ""
	}
	if !utf8.Valid(data) {
		l.problem(file, "Save the stage %q prompt file as UTF-8.", stage)
		return ""
	}
	return lineEndings.Replace(string(data))
}

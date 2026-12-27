package ofs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// ImportReport says which dialect a folder was written in and what the import left out.
type ImportReport struct {
	Dialect string   `json:"dialect"` // "0.1", "0.2.0" or "v1alpha1"
	Dropped []string `json:"dropped"` // one plain English sentence per thing left out, e.g. "Integrations (slack) are not used by rig-roll and were left out."
}

// The dialects Import understands.
const (
	Dialect01       = "0.1"
	Dialect020      = "0.2.0"
	DialectV1Alpha1 = "v1alpha1"
)

// importFileLimit bounds every file Import reads, so a huge file cannot
// exhaust memory.
const importFileLimit = 4 << 20

// Import reads a factory folder written in any of the three dialects and writes a
// clean folder to dst (dst must not exist yet; its parent must). A "0.1" or "0.2.0"
// folder that loads is copied as it is. A folder with hooks or shared parts, in any
// dialect, is refused with an InvalidError that names each one. Any other folder is converted to
// "0.2.0". The conversion keeps what rig-roll uses: the factory name and description, the workers with their prompts
// (front matter reduced to the description, the workerRole lower-cased and mapped
// onto the spec's roles, and the model when it is a plain string), the foreman, and the
// blueprint with its stages, stage prompts (prompt files are inlined), gates and
// edges, and rig-roll's own x-rig-roll settings on the factory and on every
// worker, unchanged. Everything else is left out and listed in Dropped. The
// result passes Load: an x-rig-roll value Load refuses stops the import with
// Load's own sentence.
// On any error nothing is left at dst.
func Import(src, dst string) (*ImportReport, error) { return importInto(src, dst, false) }

// ImportWithoutHooks is Import for a folder whose owner has agreed to run it
// without its hooks: it converts the folder and names each hook in Dropped.
// Shared parts still stop it.
func ImportWithoutHooks(src, dst string) (*ImportReport, error) { return importInto(src, dst, true) }

func importInto(src, dst string, withoutHooks bool) (*ImportReport, error) {
	if src == "" || dst == "" {
		return nil, errors.New("Give both the folder to import and the folder to write.")
	}
	info, err := os.Lstat(src)
	if err != nil {
		return nil, fmt.Errorf("Cannot read the folder to import, %s: %v.", src, plainErr(err))
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("The folder to import, %s, must be a folder, not a file or a symlink.", src)
	}
	dstAbs, err := filepath.Abs(dst)
	if err != nil {
		return nil, fmt.Errorf("Cannot work out where to write the import: %v.", err)
	}
	parentDir, err := filepath.EvalSymlinks(filepath.Dir(dstAbs))
	if err != nil {
		return nil, fmt.Errorf("The folder that should hold the import, %s, does not exist.", filepath.Dir(dstAbs))
	}
	if _, err := os.Lstat(dstAbs); err == nil {
		return nil, fmt.Errorf("%s already exists; choose a new folder for the import.", dstAbs)
	}
	for dir := parentDir; ; dir = filepath.Dir(dir) {
		if di, err := os.Stat(dir); err == nil && os.SameFile(info, di) {
			return nil, errors.New("Write the import outside the folder being imported.")
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}

	root, err := os.OpenRoot(src)
	if err != nil {
		return nil, fmt.Errorf("Cannot open the folder to import: %v.", plainErr(err))
	}
	defer root.Close()

	data, err := importRead(root, manifest)
	if err != nil {
		return nil, fmt.Errorf("The folder to import has no readable factory.yaml: %v.", plainErr(err))
	}
	doc, err := parseMapping(data)
	if err != nil {
		return nil, fmt.Errorf("factory.yaml cannot be read: %v.", err)
	}
	version, _ := scalar(get(doc, "schemaVersion"))
	switch version {
	case Dialect01, Dialect020, DialectV1Alpha1:
	case "":
		return nil, errors.New("factory.yaml does not say which schemaVersion it uses; rig-roll can import \"0.1\", \"0.2.0\" and \"v1alpha1\".")
	default:
		return nil, fmt.Errorf("factory.yaml uses schemaVersion %q; rig-roll can import \"0.1\", \"0.2.0\" and \"v1alpha1\".", version)
	}

	parent, err := os.OpenRoot(parentDir)
	if err != nil {
		return nil, fmt.Errorf("Cannot open the folder that should hold the import: %v.", plainErr(err))
	}
	defer parent.Close()
	name := filepath.Base(dstAbs)

	// Hooks and shared parts are never left out unasked: a team must not run
	// without a guard its folder asks for.
	hooks := unsupported(root)
	if len(hooks) != 0 {
		refused := &InvalidError{Problems: hooks, Unsupported: true}
		if !withoutHooks || !refused.HooksOnly() {
			return nil, refused
		}
	}

	// A folder that already loads is copied as it is.
	if version != DialectV1Alpha1 && len(hooks) == 0 {
		if f, err := Load(src); err == nil {
			if _, err := writeAt(src, parent, name, f.Revision); err != nil {
				return nil, fmt.Errorf("Cannot copy the factory to %s: %v.", dstAbs, plainErr(err))
			}
			return &ImportReport{Dialect: version}, nil
		}
	}

	im := &importer{root: root, report: &ImportReport{Dialect: version}, hooks: hooks, workers: map[string]*importWorker{}, used: map[string]bool{manifest: true}}
	for _, h := range hooks {
		im.drop("%s: %s It was left out.", h.File, h.Message)
	}
	files, err := im.build(doc, filepath.Base(filepath.Clean(src)))
	if err != nil {
		return nil, err
	}
	if err := writeImport(parent, name, files); err != nil {
		return nil, err
	}
	if _, err := Load(dstAbs); err != nil {
		removeImport(parent, name)
		return nil, fmt.Errorf("The imported factory does not pass the 0.2.0 checks, so nothing was written: %v", err)
	}
	return im.report, nil
}

type importWorker struct {
	name, role, model, description, body string
	own                                  *yaml.Node // x-rig-roll, kept as it is
	standIn                              bool
}

// ownKey holds rig-roll's own settings in factory.yaml and in a worker's
// front matter (copies per role, leadRoutes, extras and the rest). It is not
// foreign: the import keeps it unchanged and Load checks it.
const ownKey = "x-rig-roll"

// ownNodesMost bounds the nodes copied from one x-rig-roll value, so aliases
// cannot blow a small file up into a huge one.
const ownNodesMost = 10000

// own copies an x-rig-roll value for the new folder, with aliases written
// out. Null or empty values are dropped without a word; one too large to
// copy is left out and reported.
func (im *importer) own(where string, n *yaml.Node) *yaml.Node {
	if isNull(n) {
		return nil
	}
	left := ownNodesMost
	out := plainCopy(n, &left)
	if out == nil {
		im.drop("rig-roll's own settings (%s) in %s are too large to copy and were left out.", ownKey, where)
	}
	return out
}

// plainCopy copies a YAML value with its aliases resolved and anchors and
// merge keys left out. It returns nil when more than *left nodes are needed.
func plainCopy(n *yaml.Node, left *int) *yaml.Node {
	n = resolve(n)
	if n == nil {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	}
	if *left--; *left < 0 {
		return nil
	}
	switch n.Kind {
	case yaml.MappingNode:
		out := &yaml.Node{Kind: yaml.MappingNode, Style: n.Style &^ yaml.FlowStyle}
		for _, kv := range pairs(n) {
			v := plainCopy(kv.value, left)
			if v == nil {
				return nil
			}
			put(out, kv.key, v)
		}
		return out
	case yaml.SequenceNode:
		out := &yaml.Node{Kind: yaml.SequenceNode}
		for _, c := range n.Content {
			v := plainCopy(c, left)
			if v == nil {
				return nil
			}
			out.Content = append(out.Content, v)
		}
		return out
	default:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: n.Tag, Value: n.Value, Style: n.Style}
	}
}

type importer struct {
	root    *os.Root
	report  *ImportReport
	hooks   []Problem // the hooks left out, each already in the report
	workers map[string]*importWorker
	used    map[string]bool // source files carried into the result
	stages  map[string]bool // stage names written so far
}

func (im *importer) drop(format string, args ...any) {
	im.report.Dropped = append(im.report.Dropped, fmt.Sprintf(format, args...))
}

// named says whether the report already names the hooks of this setting.
func (im *importer) named(file, setting string) bool {
	for _, h := range im.hooks {
		if h.File == file && h.Hook == setting {
			return true
		}
	}
	return false
}

// build turns the source into the files of a 0.2.0 factory, keyed by slash path.
func (im *importer) build(doc *yaml.Node, folder string) (map[string][]byte, error) {
	im.readWorkers()

	out := &yaml.Node{Kind: yaml.MappingNode}
	put(out, "schemaVersion", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: Dialect020, Style: yaml.DoubleQuotedStyle})
	name, _ := scalar(get(doc, "name"))
	if strings.TrimSpace(name) == "" {
		name = folder
		im.drop("factory.yaml has no name, so the folder name %q is used.", name)
	}
	put(out, "name", str(name))
	if d, ok := scalar(get(doc, "description")); ok && d != "" {
		put(out, "description", str(d))
	}
	put(out, "repositories", im.repositories(get(doc, "repositories")))
	put(out, "workerDefaults", im.workerDefaults(doc))

	bp := get(doc, "blueprint")
	var blueprint *yaml.Node
	if bp != nil && bp.Kind == yaml.MappingNode {
		blueprint = im.blueprint(bp)
	} else if bp != nil && bp.Kind != yaml.ScalarNode {
		im.drop("The blueprint is not a mapping and was left out.")
	}
	im.chooseForeman(bp, blueprint)
	if blueprint != nil {
		put(out, "blueprint", blueprint)
	}
	if ext := im.own("factory.yaml", get(doc, ownKey)); ext != nil {
		put(out, ownKey, ext)
	}

	for _, kv := range pairs(doc) {
		switch kv.key {
		case "schemaVersion", "name", "description", "repositories", "workerDefaults", "agentDefaults", "blueprint", ownKey:
			continue
		}
		if im.named(manifest, kv.key) {
			continue
		}
		im.dropField(kv.key, kv.value)
	}

	files := map[string][]byte{}
	manifestData, err := marshal(out)
	if err != nil {
		return nil, fmt.Errorf("Cannot write the new factory.yaml: %v.", err)
	}
	files[manifest] = manifestData
	names := make([]string, 0, len(im.workers))
	for n := range im.workers {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		w := im.workers[n]
		front := &yaml.Node{Kind: yaml.MappingNode}
		if w.description != "" {
			put(front, "description", str(w.description))
		}
		put(front, "workerRole", str(w.role))
		if w.model != "" {
			put(front, "model", str(w.model))
		}
		if w.own != nil {
			put(front, ownKey, w.own)
		}
		fm, err := marshal(front)
		if err != nil {
			return nil, fmt.Errorf("Cannot write worker %q: %v.", n, err)
		}
		files[workerFile(n)] = []byte("---\n" + string(fm) + "---\n" + w.body)
	}
	im.automations(files)
	im.dropUnusedFiles()
	return files, nil
}

var importRoles = map[string]string{
	"foreman": "foreman", "triage": "triage", "spec": "spec", "implement": "implement",
	"review": "review", "verify": "verify", "custom": "custom",
}

// readWorkers reads workers/<name>/worker.md for every local worker.
func (im *importer) readWorkers() {
	entries, err := fs.ReadDir(im.root.FS(), "workers")
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, "@") || strings.HasPrefix(name, ".") {
			continue
		}
		file := workerFile(name)
		data, err := importRead(im.root, file)
		if err != nil {
			continue // Reported with the other files left out.
		}
		im.used[file] = true
		front, body, err := splitFrontMatter(data)
		if err != nil {
			im.drop("Worker %q could not be read (%v) and was left out.", name, err)
			delete(im.used, file)
			continue
		}
		w := &importWorker{name: name, role: "custom", body: body}
		var left []string
		for _, kv := range pairs(front) {
			switch kv.key {
			case "workerRole":
				role, ok := scalar(kv.value)
				if !ok || role == "" {
					continue
				}
				if mapped, ok := importRoles[strings.ToLower(role)]; ok {
					w.role = mapped
				} else {
					im.drop("Worker %q has role %q, which the spec does not know, so it is now a custom worker.", name, role)
				}
			case "model":
				if m, ok := scalar(kv.value); ok && strings.TrimSpace(m) != "" {
					w.model = m
				} else if kv.value != nil && !isNull(kv.value) {
					left = append(left, kv.key)
				}
			case "description":
				if d, ok := scalar(kv.value); ok {
					w.description = d
				}
			case ownKey:
				w.own = im.own(fmt.Sprintf("worker %q", name), kv.value)
			case "extends":
				ref, _ := scalar(kv.value)
				im.drop("Worker %q extends the shared worker %s, which rig-roll cannot fetch; only its local prompt and settings were kept.", name, orUnnamed(ref))
			default:
				if !im.named(file, kv.key) {
					left = append(left, kv.key)
				}
			}
		}
		if len(left) > 0 {
			im.drop("Worker %q settings %s were left out; rig-roll runs every worker with Pi.", name, quoteList(left))
		}
		im.workers[name] = w
	}
}

func (im *importer) repositories(n *yaml.Node) *yaml.Node {
	list := &yaml.Node{Kind: yaml.SequenceNode}
	seen := map[[2]string]bool{}
	details := false
	for _, item := range items(n) {
		owner, _ := scalar(get(item, "owner"))
		name, _ := scalar(get(item, "name"))
		if strings.TrimSpace(owner) == "" || strings.TrimSpace(name) == "" {
			details = true
			continue
		}
		if len(pairs(item)) > 2 {
			details = true
		}
		if seen[[2]string{owner, name}] {
			continue
		}
		seen[[2]string{owner, name}] = true
		repo := &yaml.Node{Kind: yaml.MappingNode}
		put(repo, "owner", str(owner))
		put(repo, "name", str(name))
		list.Content = append(list.Content, repo)
	}
	if details {
		im.drop("Repository details other than owner and name (such as codeForge) were left out.")
	}
	if len(list.Content) == 0 {
		// The spec requires the list; rig-roll works on the project folder it is given.
		list.Style = yaml.FlowStyle
	}
	return list
}

func (im *importer) workerDefaults(doc *yaml.Node) *yaml.Node {
	key := "workerDefaults"
	defaults := get(doc, key)
	if defaults == nil {
		key = "agentDefaults"
		defaults = get(doc, key)
	}
	model := ""
	var left []string
	for _, kv := range pairs(defaults) {
		if kv.key == "model" {
			if m, ok := scalar(kv.value); ok && strings.TrimSpace(m) != "" {
				model = m
				continue
			}
		}
		if !im.named(manifest, key+"."+kv.key) {
			left = append(left, kv.key)
		}
	}
	if len(left) > 0 {
		im.drop("Worker defaults %s were left out; only a plain model name is kept.", quoteList(left))
	}
	out := &yaml.Node{Kind: yaml.MappingNode}
	if model == "" {
		out.Style = yaml.FlowStyle
	} else {
		put(out, "model", str(model))
	}
	return out
}

// blueprint converts the root scope. It returns nil when the blueprint cannot
// be kept, after saying why in Dropped.
func (im *importer) blueprint(bp *yaml.Node) *yaml.Node {
	if get(bp, "extends") != nil {
		ref, _ := scalar(get(bp, "extends"))
		im.drop("The blueprint extends a shared blueprint (%s) that rig-roll cannot fetch, so the blueprint was left out.", orUnnamed(ref))
		return nil
	}
	if ref := findExtends(get(bp, "stages")); ref != "" {
		im.drop("Stage %q imports a shared blueprint scope that rig-roll cannot fetch, so the blueprint was left out.", ref)
		return nil
	}
	im.stages = map[string]bool{}
	out := &yaml.Node{Kind: yaml.MappingNode}
	worker, _ := scalar(get(bp, "worker"))
	put(out, "worker", str(worker)) // Fixed by chooseForeman.
	var left []string
	for _, kv := range pairs(bp) {
		switch kv.key {
		case "worker", "start", "stages":
		default:
			left = append(left, kv.key)
		}
	}
	if len(left) > 0 {
		im.drop("Blueprint settings %s were left out.", quoteList(left))
	}
	if !im.scope(out, bp, worker, "the blueprint") {
		return nil
	}
	return out
}

func findExtends(stages *yaml.Node) string {
	for _, kv := range pairs(stages) {
		if get(kv.value, "extends") != nil {
			return kv.key
		}
		if s := findExtends(get(kv.value, "stages")); s != "" {
			return s
		}
	}
	return ""
}

// scope writes start and stages of one scope into out.
func (im *importer) scope(out, src *yaml.Node, scopeWorker, where string) bool {
	start := im.edges(get(get(src, "start"), "to"))
	if start == nil {
		im.drop("The start of %s names no stage, so the blueprint was left out.", where)
		return false
	}
	startNode := &yaml.Node{Kind: yaml.MappingNode}
	put(startNode, "to", start)
	put(out, "start", startNode)
	stages := &yaml.Node{Kind: yaml.MappingNode}
	for _, kv := range pairs(get(src, "stages")) {
		if kv.value == nil || kv.value.Kind != yaml.MappingNode {
			im.drop("Stage %q in %s is not a mapping, so the blueprint was left out.", kv.key, where)
			return false
		}
		stage, ok := im.stage(kv.key, kv.value, scopeWorker)
		if !ok {
			return false
		}
		put(stages, kv.key, stage)
	}
	if len(stages.Content) == 0 {
		im.drop("%s has no stages, so the blueprint was left out.", capitalize(where))
		return false
	}
	put(out, "stages", stages)
	return true
}

func (im *importer) stage(name string, src *yaml.Node, scopeWorker string) (*yaml.Node, bool) {
	kept := map[string]*yaml.Node{}
	for _, key := range []string{"displayName", "description"} {
		if v, ok := scalar(get(src, key)); ok && strings.TrimSpace(v) != "" {
			kept[key] = str(v)
		}
	}
	worker, _ := scalar(get(src, "worker"))
	if worker == "" {
		worker = scopeWorker
	}
	worker = im.localWorker(worker, name)
	kept["worker"] = str(worker)
	for _, key := range []string{"inputs", "outputs"} {
		if v, ok := scalar(get(src, key)); ok {
			kept[key] = str(v)
		}
	}
	if get(src, "stages") != nil {
		scope := &yaml.Node{Kind: yaml.MappingNode}
		if !im.scope(scope, src, worker, fmt.Sprintf("stage %q", name)) {
			return nil, false
		}
		kept["start"], kept["stages"] = get(scope, "start"), get(scope, "stages")
	} else {
		prompt, ok := im.stagePrompt(name, get(src, "prompt"))
		if !ok {
			return nil, false
		}
		kept["prompt"] = str(prompt)
	}
	if gates := im.gates(name, get(src, "gates")); gates != nil {
		kept["gates"] = gates
	}
	to := im.edges(get(src, "to"))
	if to == nil {
		to = str("end")
		im.drop("Stage %q had no next stage, so it now goes to end.", name)
	}
	kept["to"] = to

	// Write the kept fields in the source's order, then any the source lacked.
	out := &yaml.Node{Kind: yaml.MappingNode}
	var left []string
	for _, kv := range pairs(src) {
		if v := kept[kv.key]; v != nil {
			put(out, kv.key, v)
			delete(kept, kv.key)
		} else if kv.key != "gates" && !isNull(kv.value) {
			left = append(left, kv.key)
		}
	}
	for _, key := range []string{"worker", "start", "stages", "prompt", "to"} {
		if v := kept[key]; v != nil {
			put(out, key, v)
		}
	}
	if len(left) > 0 {
		im.drop("Stage %q settings %s were left out.", name, quoteList(left))
	}
	return out, true
}

// localWorker returns a local worker for a stage, making a stand-in when the
// source names a worker that is not in the folder (a shared worker, say).
func (im *importer) localWorker(name, stage string) string {
	if w := im.workers[name]; w != nil {
		return name
	}
	local := sanitizeWorkerName(name)
	if w := im.workers[local]; w != nil && w.standIn {
		return local
	}
	for i := 2; im.workers[local] != nil; i++ {
		local = fmt.Sprintf("%s-%d", sanitizeWorkerName(name), i)
	}
	if name == "" {
		im.drop("Stage %q names no worker, so a stand-in worker %q was added with a one-line prompt.", stage, local)
	} else {
		im.drop("Stage %q is staffed by worker %q, which is not in the folder, so a stand-in worker %q was added with a one-line prompt.", stage, name, local)
	}
	im.workers[local] = &importWorker{name: local, role: "custom", standIn: true,
		body: fmt.Sprintf("You stand in for the worker %q. Do the stage you are given.\n", orUnnamed(name))}
	return local
}

func sanitizeWorkerName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == '/' || r == '\\' || r == '@' || r == ':' || r < 0x20 || r == 0x7f:
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	s := strings.Trim(b.String(), "-. ")
	if s == "" {
		s = "worker"
	}
	return s
}

func (im *importer) stagePrompt(stage string, n *yaml.Node) (string, bool) {
	if p, ok := scalar(n); ok && strings.TrimSpace(p) != "" {
		return p, true
	}
	file, _ := scalar(get(n, "file"))
	if file == "" {
		im.drop("Stage %q had no prompt, so a one-line prompt was written.", stage)
		return fmt.Sprintf("Do the %s stage.", stage), true
	}
	clean := path.Clean(file)
	if !fs.ValidPath(clean) || clean == "." || strings.Contains(file, "\\") {
		im.drop("Stage %q points to the prompt file %q, which is outside the folder, so the blueprint was left out.", stage, file)
		return "", false
	}
	data, err := importRead(im.root, clean)
	if err != nil {
		im.drop("Stage %q points to the prompt file %q, which cannot be read (%v), so the blueprint was left out.", stage, file, plainErr(err))
		return "", false
	}
	if !utf8.Valid(data) {
		im.drop("Stage %q prompt file %q is not UTF-8 text, so the blueprint was left out.", stage, file)
		return "", false
	}
	im.used[clean] = true
	text := lineEndings.Replace(string(data))
	if strings.TrimSpace(text) == "" {
		im.drop("Stage %q prompt file %q is empty, so a one-line prompt was written.", stage, file)
		return fmt.Sprintf("Do the %s stage.", stage), true
	}
	return text, true
}

func (im *importer) gates(stage string, n *yaml.Node) *yaml.Node {
	out := &yaml.Node{Kind: yaml.MappingNode}
	for _, kv := range pairs(n) {
		prompt, _ := scalar(get(kv.value, "prompt"))
		outputs, _ := scalar(get(kv.value, "outputs"))
		if strings.TrimSpace(prompt) == "" || strings.TrimSpace(outputs) == "" {
			im.drop("Gate %q on stage %q has no prompt or outputs and was left out.", kv.key, stage)
			continue
		}
		g := &yaml.Node{Kind: yaml.MappingNode}
		if when, ok := scalar(get(kv.value, "when")); ok && strings.TrimSpace(when) != "" {
			put(g, "when", str(when))
		}
		put(g, "prompt", str(prompt))
		put(g, "outputs", str(outputs))
		var left []string
		for _, f := range pairs(kv.value) {
			if f.key != "when" && f.key != "prompt" && f.key != "outputs" {
				left = append(left, f.key)
			}
		}
		if len(left) > 0 {
			im.drop("Gate %q on stage %q settings %s were left out.", kv.key, stage, quoteList(left))
		}
		put(out, kv.key, g)
	}
	if len(out.Content) == 0 {
		return nil
	}
	return out
}

// edges converts a to: value. A list entry without a when (allowed by
// v1alpha1) becomes the fallback "otherwise" edge; a lone unconditional
// entry becomes the plain string form.
func (im *importer) edges(n *yaml.Node) *yaml.Node {
	if s, ok := scalar(n); ok {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		return str(s)
	}
	list := items(n)
	if len(list) == 1 {
		if s, ok := scalar(list[0]); ok && strings.TrimSpace(s) != "" {
			return str(s)
		}
		target, _ := scalar(get(list[0], "stage"))
		when, _ := scalar(get(list[0], "when"))
		if target != "" && strings.TrimSpace(when) == "" {
			return str(target)
		}
	}
	out := &yaml.Node{Kind: yaml.SequenceNode}
	for _, item := range list {
		target, _ := scalar(get(item, "stage"))
		if target == "" {
			target, _ = scalar(item)
		}
		if strings.TrimSpace(target) == "" {
			continue
		}
		when, _ := scalar(get(item, "when"))
		if strings.TrimSpace(when) == "" {
			when = "None of the conditions above apply."
		}
		e := &yaml.Node{Kind: yaml.MappingNode}
		put(e, "stage", str(target))
		put(e, "when", str(when))
		out.Content = append(out.Content, e)
	}
	if len(out.Content) == 0 {
		return nil
	}
	return out
}

// chooseForeman makes sure there is exactly one foreman and that the
// blueprint is driven by it.
func (im *importer) chooseForeman(src, blueprint *yaml.Node) {
	wanted, _ := scalar(get(src, "worker"))
	var foremen []string
	for name, w := range im.workers {
		if w.role == "foreman" {
			foremen = append(foremen, name)
		}
	}
	sort.Strings(foremen)
	var foreman string
	switch {
	case len(foremen) == 1:
		foreman = foremen[0]
	case len(foremen) > 1:
		foreman = foremen[0]
		for _, f := range foremen {
			if f == wanted {
				foreman = f
			}
		}
		for _, f := range foremen {
			if f != foreman {
				im.workers[f].role = "custom"
				im.drop("Worker %q was also marked foreman; the spec allows one foreman, so it is now a custom worker.", f)
			}
		}
	default:
		name := "lead"
		for i := 2; im.workers[name] != nil; i++ {
			name = fmt.Sprintf("lead-%d", i)
		}
		im.workers[name] = &importWorker{name: name, role: "foreman", body: "Lead the team: hand each task to the right worker and follow the blueprint when there is one.\n"}
		foreman = name
		im.drop("The source has no foreman, so a foreman worker %q was added with a one-line prompt.", name)
	}
	if blueprint == nil {
		return
	}
	if wanted != foreman {
		if wanted != "" {
			im.drop("The blueprint was driven by %q, which is not the foreman; it is now driven by the foreman %q.", wanted, foreman)
		}
		blueprint.Content[1] = str(foreman)
	}
	// The spec forbids a blueprint together with spawnableBy, and the foreman
	// may not staff a nested scope; both are the loader's job to report.
}

var importFieldNames = map[string]string{
	"integrations":       "Integrations",
	"secrets":            "Secrets",
	"mcpServers":         "MCP servers",
	"networkPolicy":      "The network policy",
	"cloudProviders":     "Cloud provider settings",
	"codeForges":         "Code forges",
	"scorerDefaults":     "Scorer defaults",
	"hooks":              "Hooks",
	"extends":            "Shared settings (extends)",
	"alias":              "The factory alias",
	"credentialStrategy": "The credential strategy",
	"github":             "GitHub settings",
}

func (im *importer) dropField(key string, v *yaml.Node) {
	// An empty network policy asks for something: no network at all.
	if isNull(v) || (key != "networkPolicy" && (v.Kind == yaml.SequenceNode || v.Kind == yaml.MappingNode) && len(v.Content) == 0) {
		return
	}
	label := importFieldNames[key]
	if label == "" {
		label = fmt.Sprintf("The factory.yaml field %q", key)
	}
	if detail := summarize(v); detail != "" {
		label += " (" + detail + ")"
	}
	is, was := "are", "were"
	if strings.HasPrefix(label, "The ") {
		is, was = "is", "was"
	}
	im.drop("%s %s not used by rig-roll and %s left out.", label, is, was)
}

func summarize(v *yaml.Node) string {
	var names []string
	switch v.Kind {
	case yaml.ScalarNode:
		return v.Value
	case yaml.MappingNode:
		for _, kv := range pairs(v) {
			names = append(names, kv.key)
		}
	case yaml.SequenceNode:
		for _, item := range items(v) {
			if s, ok := scalar(item); ok {
				names = append(names, s)
				continue
			}
			for _, key := range []string{"type", "name", "id"} {
				if s, ok := scalar(get(item, key)); ok && s != "" {
					names = append(names, s)
					break
				}
			}
		}
	}
	return shortList(names)
}

var importFileKinds = []struct{ dir, label string }{
	{"automations", "Automations"},
	{"runners", "Runners"},
	{"webhooks", "Webhooks"},
	{"scorers", "Scorers"},
	{"benchmarks", "Benchmarks"},
	{"imports", "Imports"},
	{"skills", "Skills"},
	{"routers", "Routers"},
}

// dropUnusedFiles lists every source file that did not reach the result.
func (im *importer) dropUnusedFiles() {
	groups := map[string]map[string]bool{}
	var other, links []string
	add := func(label, name string) {
		if groups[label] == nil {
			groups[label] = map[string]bool{}
		}
		groups[label][name] = true
	}
	fs.WalkDir(im.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			links = append(links, p)
			return nil
		}
		if d.IsDir() || im.used[p] {
			return nil
		}
		parts := strings.Split(p, "/")
		if len(parts) >= 2 {
			for _, k := range importFileKinds {
				if parts[0] == k.dir {
					add(k.label, strings.TrimSuffix(strings.TrimSuffix(parts[1], ".yaml"), ".yml"))
					return nil
				}
			}
			if parts[0] == "workers" && len(parts) >= 4 && parts[2] == "skills" {
				add("Skills", parts[1]+"/"+parts[3])
				return nil
			}
			if parts[0] == "workers" && strings.HasPrefix(parts[1], "@") {
				add("Shared worker overrides", strings.Join(parts[1:len(parts)-1], "/"))
				return nil
			}
		}
		other = append(other, p)
		return nil
	})
	for _, k := range append(importFileKinds, struct{ dir, label string }{"", "Shared worker overrides"}) {
		g := groups[k.label]
		if len(g) == 0 {
			continue
		}
		delete(groups, k.label)
		var names []string
		for n := range g {
			names = append(names, n)
		}
		sort.Strings(names)
		im.drop("%s (%s) are not used by rig-roll and were left out.", k.label, shortList(names))
	}
	if len(other) > 0 {
		sort.Strings(other)
		im.drop("Other files (%s) were left out.", shortList(other))
	}
	if len(links) > 0 {
		sort.Strings(links)
		im.drop("Symlinks (%s) were not followed and were left out.", shortList(links))
	}
}

func writeImport(parent *os.Root, name string, files map[string][]byte) error {
	if err := parent.Mkdir(name, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s already exists; choose a new folder for the import.", name)
		}
		return fmt.Errorf("Cannot create the import folder %s: %v.", name, plainErr(err))
	}
	dest, err := parent.OpenRoot(name)
	if err != nil {
		removeImport(parent, name)
		return fmt.Errorf("Cannot open the import folder %s: %v.", name, plainErr(err))
	}
	defer dest.Close()
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		local, err := filepath.Localize(p)
		if err == nil {
			err = dest.MkdirAll(filepath.Dir(local), 0o700)
		}
		if err == nil {
			err = dest.WriteFile(local, files[p], 0o600)
		}
		if err != nil {
			removeImport(parent, name)
			return fmt.Errorf("Cannot write %s in the import folder: %v.", p, plainErr(err))
		}
	}
	return nil
}

func removeImport(parent *os.Root, name string) { parent.RemoveAll(name) }

// importRead reads one regular file under root without following symlinks.
func importRead(root *os.Root, name string) ([]byte, error) {
	for part := name; part != "." && part != "/"; part = path.Dir(part) {
		info, err := root.Lstat(part)
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("%s is a symlink", part)
		}
		if part == name && !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", part)
		}
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, importFileLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > importFileLimit {
		return nil, fmt.Errorf("%s is larger than %d MiB", name, importFileLimit>>20)
	}
	return data, nil
}

func plainErr(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return err.Error()
}

func parseMapping(data []byte) (*yaml.Node, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("it is not UTF-8 text")
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(lineEndings.Replace(string(data))), &doc); err != nil {
		return nil, fmt.Errorf("the YAML is not valid (%v)", err)
	}
	if len(doc.Content) == 0 {
		return &yaml.Node{Kind: yaml.MappingNode}, nil
	}
	root := resolve(doc.Content[0])
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("it must be a YAML mapping")
	}
	return root, nil
}

func splitFrontMatter(data []byte) (*yaml.Node, string, error) {
	if !utf8.Valid(data) {
		return nil, "", errors.New("it is not UTF-8 text")
	}
	source := lineEndings.Replace(string(data))
	front, body, fenced, closed := cutFrontMatter(source)
	if !fenced {
		return &yaml.Node{Kind: yaml.MappingNode}, source, nil
	}
	if !closed {
		return nil, "", errors.New("its front matter has no closing --- line")
	}
	node, err := parseMapping([]byte(front))
	return node, body, err
}

// cutFrontMatter cuts a Markdown text with LF line ends at its --- fences,
// which may have blanks after them. fenced says it starts with one, closed
// that it has the second too.
func cutFrontMatter(source string) (front, body string, fenced, closed bool) {
	first, rest, ok := strings.Cut(source, "\n")
	if !ok || strings.TrimRight(first, " \t") != "---" {
		return "", "", false, false
	}
	var b strings.Builder
	for {
		line, tail, more := strings.Cut(rest, "\n")
		if strings.TrimRight(line, " \t") == "---" {
			return b.String(), tail, true, true
		}
		if !more {
			return "", "", true, false
		}
		b.WriteString(line + "\n")
		rest = tail
	}
}

// YAML node helpers. Aliases are followed with a depth bound so a hostile
// file cannot loop.

func resolve(n *yaml.Node) *yaml.Node {
	for i := 0; n != nil && i < 100; i++ {
		switch n.Kind {
		case yaml.AliasNode:
			n = n.Alias
		case yaml.DocumentNode:
			if len(n.Content) == 0 {
				return nil
			}
			n = n.Content[0]
		default:
			return n
		}
	}
	return nil
}

type keyValue struct {
	key   string
	value *yaml.Node
}

func pairs(n *yaml.Node) []keyValue {
	n = resolve(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	var out []keyValue
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := resolve(n.Content[i])
		if k == nil || k.Kind != yaml.ScalarNode || seen[k.Value] {
			continue
		}
		if k.Value == "<<" { // Merge keys are not expanded.
			continue
		}
		seen[k.Value] = true
		out = append(out, keyValue{k.Value, resolve(n.Content[i+1])})
	}
	return out
}

func get(n *yaml.Node, key string) *yaml.Node {
	for _, kv := range pairs(n) {
		if kv.key == key {
			return kv.value
		}
	}
	return nil
}

func items(n *yaml.Node) []*yaml.Node {
	n = resolve(n)
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	out := make([]*yaml.Node, 0, len(n.Content))
	for _, c := range n.Content {
		if c = resolve(c); c != nil {
			out = append(out, c)
		}
	}
	return out
}

// scalar returns a non-null scalar's text.
func scalar(n *yaml.Node) (string, bool) {
	n = resolve(n)
	if n == nil || n.Kind != yaml.ScalarNode || n.ShortTag() == "!!null" {
		return "", false
	}
	return n.Value, true
}

func isNull(n *yaml.Node) bool {
	n = resolve(n)
	return n == nil || (n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null")
}

func marshal(n *yaml.Node) ([]byte, error) {
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(n); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

func str(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s} }

func put(m *yaml.Node, key string, v *yaml.Node) { m.Content = append(m.Content, str(key), v) }

func quoteList(keys []string) string { return "(" + strings.Join(keys, ", ") + ")" }

func shortList(names []string) string {
	const most = 8
	if len(names) > most {
		return strings.Join(names[:most], ", ") + fmt.Sprintf(" and %d more", len(names)-most)
	}
	return strings.Join(names, ", ")
}

func orUnnamed(s string) string {
	if s == "" {
		return "unnamed"
	}
	return s
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

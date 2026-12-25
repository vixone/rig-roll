package builder

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/ofs"
)

// Roles are the worker roles of the Open Factory Spec.
var Roles = []string{"foreman", "triage", "spec", "implement", "review", "verify", "custom"}

// MemberSpec is one member the builder proposes.
type MemberSpec struct {
	Name   string `json:"name"`
	Role   string `json:"role"`
	Job    string `json:"job"`    // one line, shown on the card
	Does   string `json:"does"`   // "What it does"
	Never  string `json:"never"`  // "What it must not do"
	Report string `json:"report"` // "How it reports"
	Done   string `json:"done"`   // "When the work counts as done"
	// Lowest and Highest are the member's numbers of copies, for the card;
	// they are read from the checked definition, never from the builder.
	Lowest  int `json:"lowest"`
	Highest int `json:"highest"`
}

// StageSpec is one stage of a proposed blueprint, run in the order given.
type StageSpec struct {
	Name   string `json:"name"`
	Worker string `json:"worker"`
	Prompt string `json:"prompt"`
	Ask    string `json:"ask,omitempty"` // a question for the owner after the stage
}

// Proposal is what the builder proposes, as the owner's card shows it.
type Proposal struct {
	Kind        string       `json:"kind"` // factory
	Name        string       `json:"name,omitempty"`
	Folder      string       `json:"folder,omitempty"`
	Template    string       `json:"template,omitempty"`
	Custom      bool         `json:"custom,omitempty"`
	Description string       `json:"description,omitempty"`
	Members     []MemberSpec `json:"members"`
	Stages      []StageSpec  `json:"stages,omitempty"`
	Why         string       `json:"why,omitempty"`
	Copies      []CopySpec   `json:"copies,omitempty"`
	Cap         int          `json:"cap,omitempty"` // the team cap, when above the default
	// Schedule is the task the new team opens by itself (schedule.go).
	Schedule *Schedule `json:"schedule,omitempty"`
	spec     string    // the checked spec folder
}

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// ProposeFactory checks a proposed factory and puts it on the dialog's card.
// The error lists every problem, for the builder to fix.
func (b *Builder) ProposeFactory(chat string, p Proposal) (string, error) {
	c := b.chatFor(chat, "factory")
	if c == nil {
		return "", errors.New("This dialog is not for a new factory.")
	}
	p.Kind = "factory"
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return "", errors.New("Give the factory a name.")
	}
	folder, _, err := b.opt.Hub.Folder(p.Folder)
	if err != nil {
		return "", err
	}
	p.Folder = folder
	if existing := b.factoryIn(folder); existing != "" {
		return "", fmt.Errorf("The factory %q already works in %s. One folder has one factory; propose another folder.", existing, folder)
	}
	if err := checkSchedule(p.Schedule); err != nil {
		return "", err
	}
	b.mu.Lock()
	c.proposed++
	dir := filepath.Join(b.dir, "proposals", fmt.Sprintf("%s-%d", chat, c.proposed))
	b.mu.Unlock()
	os.RemoveAll(dir)
	switch {
	case p.Template != "" && len(p.Members) > 0:
		return "", errors.New("Propose either a template or a custom team, not both.")
	case p.Template != "":
		src := b.opt.Hub.TemplateDir(p.Template)
		if src == "" {
			return "", fmt.Errorf("There is no template %q. list_templates gives the ids.", p.Template)
		}
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return "", err
		}
		if _, err := ofs.Import(src, dir); err != nil {
			return "", err
		}
		def, err := ofs.Load(dir)
		if err != nil {
			return "", err
		}
		p.Members, p.Stages = membersOf(def), nil
		p.Description, _ = def.Raw["description"].(string)
	default:
		p.Custom = true
		if err := writeCustom(dir, p); err != nil {
			return "", err
		}
	}
	def, err := ofs.Load(dir)
	if err == nil {
		err = factory.CheckRunnable(def)
	}
	if err != nil {
		return "", fmt.Errorf("The proposal does not hold together yet. Fix this and propose again:\n%v", err)
	}
	if def, err = setCopies(dir, def, p.Copies); err != nil {
		return "", err
	}
	p.Members = slices.Clone(p.Members)
	for i, m := range p.Members {
		p.Members[i].Lowest, p.Members[i].Highest = def.Workers[m.Name].Lowest, def.Workers[m.Name].Highest
		if m.Name == def.Foreman {
			p.Members[i].Lowest, p.Members[i].Highest = 1, 1
		}
	}
	p.Cap = 0
	if n := factory.CapFor(def); n > factory.DefaultTeamCap {
		p.Cap = n
	}
	p.spec = dir
	b.mu.Lock()
	c.Proposal = &p
	c.show(folder)
	b.mu.Unlock()
	said := "The owner now sees your proposal as a card with Launch. Say in one or two sentences why this team fits; do not repeat the card."
	if manyCopies(p.Copies) {
		said += " Also say in one sentence what copies are: rig-roll starts copies as work waits and stops them when they are idle, each copy on a task of its own."
	}
	if factory.ResearchNeedsWeb(def) && !b.opt.Hub.WebReady() {
		said += " Web search is not installed on this computer: tell the owner to press Install web search on the card; the team is made only after that."
	}
	return said, nil
}

// Confirm makes the factory the dialog's card proposes. The owner may have
// changed the name on the card, and the folder in the line counts; provider
// is the one chosen on the card, if any.
func (b *Builder) Confirm(chat, name, folder string, provider ...string) (*hub.Created, error) {
	return b.ConfirmFrom(chat, name, folder, hub.GitSource{}, provider...)
}

// ConfirmFrom is Confirm for a factory that may start from a git address,
// which then counts in place of any folder.
func (b *Builder) ConfirmFrom(chat, name, folder string, from hub.GitSource, provider ...string) (*hub.Created, error) {
	b.mu.Lock()
	c := b.chat[chat]
	var p *Proposal
	if c != nil {
		p = c.Proposal
	}
	b.mu.Unlock()
	if p == nil {
		return nil, errors.New("There is nothing proposed to confirm.")
	}
	switch p.Kind {
	case "factory":
		if strings.TrimSpace(name) == "" {
			name = p.Name
		}
		if strings.TrimSpace(folder) == "" && from.Git == "" {
			folder = p.Folder
		}
		out, err := b.opt.Hub.Create(hub.CreateRequest{Name: name, Project: folder, SpecDir: p.spec, FitCap: true, GitSource: from, Provider: strings.Join(provider, "")})
		if err != nil {
			return nil, err
		}
		if out.Reused && !sameCopies(b.opt.Hub.Factory(out.ID).Def(), p.Members) {
			out.Notes = append(out.Notes, "The project folder already had a team in .rig-roll/factory, and that one is used: its members or their numbers of copies differ from the card. See Settings, Members.")
		}
		b.addSchedule(c, out, p.Schedule)
		b.finish(c, out.ID, strings.Join(append([]string{"Launched " + name + "."}, out.Notes...), " "))
		return out, nil
	}
	return nil, errors.New("Unknown proposal.")
}

func (b *Builder) finish(c *Chat, result, note string) {
	b.mu.Lock()
	c.Result = result
	c.Messages = append(c.Messages, Message{Who: "note", Text: note})
	b.mu.Unlock()
}

func (b *Builder) chatFor(id, kind string) *Chat {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.chat[id]
	if c == nil || c.Kind != kind {
		return nil
	}
	return c
}

func (b *Builder) factoryIn(folder string) string {
	for _, f := range b.opt.Hub.Overview().Factories {
		if same(f.Project, folder) {
			return f.Name
		}
	}
	return ""
}

func same(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ra == rb
}

func checkMember(m MemberSpec) error {
	var bad []string
	if !nameRe.MatchString(m.Name) {
		bad = append(bad, "name: lower-case letters, digits and dashes, starting with a letter (for example tester)")
	}
	ok := false
	for _, r := range Roles {
		ok = ok || r == m.Role
	}
	if !ok {
		bad = append(bad, "role: one of "+strings.Join(Roles, ", "))
	}
	if strings.TrimSpace(m.Job) == "" {
		bad = append(bad, "job: one line saying what this member does")
	}
	if strings.TrimSpace(m.Does) == "" {
		bad = append(bad, "does: the member's instructions")
	}
	if len(bad) > 0 {
		return fmt.Errorf("Member %q: %s.", m.Name, strings.Join(bad, "; "))
	}
	return nil
}

// writeWorker writes workers/<name>/worker.md in the standard sections.
func writeWorker(def string, m MemberSpec) error {
	body := factory.FormatSections(map[string]string{"role": strings.TrimSpace(m.Job), "does": m.Does, "never": m.Never, "report": m.Report, "done": m.Done})
	dir := filepath.Join(def, "workers", m.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "worker.md"), []byte("---\nworkerRole: "+m.Role+"\n---\n"+body), 0o644)
}

// writeCustom writes a custom team as a spec folder: the members, and a
// blueprint that runs the stages in order under the foreman.
func writeCustom(dir string, p Proposal) error {
	var bad []string
	foreman := ""
	names := map[string]bool{}
	for _, m := range p.Members {
		if err := checkMember(m); err != nil {
			bad = append(bad, err.Error())
		}
		if names[m.Name] {
			bad = append(bad, fmt.Sprintf("Two members are called %q.", m.Name))
		}
		names[m.Name] = true
		if m.Role == "foreman" {
			if foreman != "" {
				bad = append(bad, "Only one member can be the foreman (the Lead).")
			}
			foreman = m.Name
		}
	}
	if foreman == "" {
		bad = append(bad, "One member must have the role foreman: the Lead who talks to the owner.")
	}
	if len(p.Stages) == 0 {
		bad = append(bad, "Give at least one stage: which member works, in what order.")
	}
	stages := map[string]bool{}
	for _, s := range p.Stages {
		if !nameRe.MatchString(s.Name) {
			bad = append(bad, fmt.Sprintf("Stage %q: name it with lower-case letters, digits and dashes.", s.Name))
		}
		if stages[s.Name] {
			bad = append(bad, fmt.Sprintf("Two stages are called %q.", s.Name))
		}
		stages[s.Name] = true
		if !names[s.Worker] {
			bad = append(bad, fmt.Sprintf("Stage %q is worked by %q, who is not one of the members.", s.Name, s.Worker))
		}
		if strings.TrimSpace(s.Prompt) == "" {
			bad = append(bad, fmt.Sprintf("Stage %q needs a prompt: what the member does in it.", s.Name))
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return errors.New("Fix these and propose again:\n- " + strings.Join(bad, "\n- "))
	}
	stageMap := yaml.Node{Kind: yaml.MappingNode}
	for i, s := range p.Stages {
		next := "end"
		if i+1 < len(p.Stages) {
			next = p.Stages[i+1].Name
		}
		st := map[string]any{"worker": s.Worker, "prompt": s.Prompt, "to": next}
		if q := strings.TrimSpace(s.Ask); q != "" {
			st["gates"] = map[string]any{s.Name + "-approval": map[string]any{"prompt": q, "outputs": "yes or no"}}
		}
		var k, v yaml.Node
		k.SetString(s.Name)
		v.Encode(st)
		stageMap.Content = append(stageMap.Content, &k, &v)
	}
	// A struct keeps the fields in the order people expect to read them.
	type start struct {
		To string `yaml:"to"`
	}
	type blueprint struct {
		Worker string     `yaml:"worker"`
		Start  start      `yaml:"start"`
		Stages *yaml.Node `yaml:"stages"`
	}
	doc := struct {
		SchemaVersion  string            `yaml:"schemaVersion"`
		Name           string            `yaml:"name"`
		Description    string            `yaml:"description,omitempty"`
		Repositories   []string          `yaml:"repositories"`
		WorkerDefaults map[string]string `yaml:"workerDefaults"`
		Blueprint      blueprint         `yaml:"blueprint"`
	}{ofs.Dialect020, p.Name, strings.TrimSpace(p.Description), []string{}, map[string]string{},
		blueprint{foreman, start{p.Stages[0].Name}, &stageMap}}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "factory.yaml"), data, 0o644); err != nil {
		return err
	}
	for _, m := range p.Members {
		if m.Name == foreman && manyCopies(p.Copies) {
			m.Does = strings.TrimSpace(m.Does) + "\n" + sideBySide
		}
		if err := writeWorker(dir, m); err != nil {
			return err
		}
	}
	return nil
}

func membersOf(def *ofs.Factory) []MemberSpec {
	var out []MemberSpec
	var names []string
	for n := range def.Workers {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		fi, fj := names[i] == def.Foreman, names[j] == def.Foreman
		if fi != fj {
			return fi
		}
		return names[i] < names[j]
	})
	for _, n := range names {
		out = append(out, MemberSpec{Name: n, Role: roleOf(def, n), Job: firstLine(factory.ParseSections(def.Workers[n].Prompt)["role"])})
	}
	return out
}

func roleOf(def *ofs.Factory, name string) string {
	if w := def.Workers[name]; w != nil && w.Role != "" {
		return w.Role
	}
	if name == def.Foreman {
		return "foreman"
	}
	return "custom"
}

// Proposed is the spec folder and the project folder of a chat's proposal,
// or empty when it has none.
func (b *Builder) Proposed(chat string) (spec, folder string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c := b.chat[chat]; c != nil && c.Proposal != nil {
		return c.Proposal.spec, c.Proposal.Folder
	}
	return "", ""
}

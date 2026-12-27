package factory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"rigroll/internal/members"
	"rigroll/internal/ofs"
	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// Add a member: a worker file and a stage of the blueprint in one step, from
// a ready-made member (internal/members) or from the owner's own words. What
// RemoveMember does the other way round.

// NewMember is what the owner gives to add a member.
type NewMember struct {
	Name     string `json:"name"`
	Template string `json:"template"` // a ready-made member; empty for one of the owner's own
	Job      string `json:"job"`      // what it should do
	After    string `json:"after"`    // the stage it comes after, "" before the first
	Changes  bool   `json:"changes"`  // an own member may change files
}

// MemberChoice is a ready-made member and where in this team it steps in.
type MemberChoice struct {
	members.Member
	After string `json:"after"`
}

// Spot is a place in the work where a member can step in.
type Spot struct {
	After  string `json:"after"` // the stage, "" for the start
	Worker string `json:"worker"`
}

// MemberChoices is what the window to add a member shows.
type MemberChoices struct {
	Members []MemberChoice `json:"members"`
	Spots   []Spot         `json:"spots"`
	After   string         `json:"after"`  // where one of the owner's own steps in
	Report  bool           `json:"report"` // a research team: nobody changes files
}

// MemberChoices lists the ready-made members that fit this team, and the
// places where one can step in.
func (f *Factory) MemberChoices() MemberChoices {
	f.mu.Lock()
	def := f.def
	f.mu.Unlock()
	out := MemberChoices{Members: []MemberChoice{}, Spots: spots(def), After: spotFor(def, members.Build), Report: def.Report}
	for _, m := range members.All() {
		if fits(def, m) {
			out.Members = append(out.Members, MemberChoice{m, spotFor(def, m.When)})
		}
	}
	return out
}

// fits says whether the team can use the member: a research team changes no
// files and runs no commands.
func fits(def *ofs.Factory, m members.Member) bool {
	return !def.Report || m.Role == "custom" && !m.Changes && !slices.Contains(m.Extras, "shell")
}

// spots are the places a stage can be put: the start, and after each stage
// that goes on to one other. The result of a research team is what its last
// stage hands over, so nothing comes after that one.
func spots(def *ofs.Factory) []Spot {
	out := []Spot{}
	root := def.Blueprint.Root
	if plain(root.Start) {
		out = append(out, Spot{})
	}
	for _, s := range root.Stages {
		if plain(s.To) && !(def.Report && s.To[0].Stage == "end") {
			out = append(out, Spot{s.Name, s.Worker})
		}
	}
	return out
}

func plain(to []ofs.Edge) bool { return len(to) == 1 && !conditional(to) }

// spotFor is where a member of this kind steps in: before the first stage,
// after the plan, or after the building and whoever checks it already, but
// before the review.
func spotFor(def *ofs.Factory, when string) string {
	root := def.Blueprint.Root
	kind := func(s *ofs.Stage) string {
		if w := def.Workers[s.Worker]; w != nil {
			return w.Role
		}
		return ""
	}
	free := spots(def)
	has := func(after string) bool {
		return slices.ContainsFunc(free, func(s Spot) bool { return s.After == after })
	}
	after, built := "", false
	if when != members.First {
		// Along the plain way from the start.
		for at := root.Start; plain(at); {
			i := slices.IndexFunc(root.Stages, func(s *ofs.Stage) bool { return s.Name == at[0].Stage })
			if i < 0 || !has(root.Stages[i].Name) {
				break
			}
			s, k := root.Stages[i], kind(root.Stages[i])
			if k == "review" || when == members.Plan && k == "implement" || built && k != "verify" && k != "implement" {
				break
			}
			if after == s.Name {
				break
			}
			built = built || k == "implement"
			after, at = s.Name, s.To
			if len(root.Stages) == i+1 && at[0].Stage != "end" {
				break // a way back: do not go round
			}
		}
	}
	if !has(after) && len(free) > 0 {
		return free[len(free)-1].After
	}
	return after
}

// AddMember puts a new member into the team with a stage of its own. On any
// problem the team stays as it was. It returns the member's name. The caller
// writes the line in the team's activity.
func (f *Factory) AddMember(in NewMember) (string, error) {
	in.Name, in.Job = strings.Join(strings.Fields(in.Name), " "), strings.TrimSpace(in.Job)
	seatMoves.Lock()
	defer seatMoves.Unlock()
	f.yamlMu.Lock()
	defer f.yamlMu.Unlock()
	def, err := ofs.Load(DefDir(f.Project))
	if err != nil {
		return "", err
	}
	m, err := member(def, in)
	if err != nil {
		return "", err
	}
	if in.Name == "" {
		in.Name = m.Name
	}
	id := seatSlug(in.Name)
	if !stageName.MatchString(id) {
		return "", errors.New("Give the member a name of at most 40 letters that starts with a letter, for example Tester.")
	}
	f.mu.Lock()
	taken := def.Workers[id] != nil || f.role(id) != nil
	for _, r := range f.roles {
		taken = taken || strings.EqualFold(f.memberName(r.Name), in.Name)
	}
	f.mu.Unlock()
	dir := filepath.Join(DefDir(f.Project), "workers", id)
	if taken || exists(dir) {
		return "", fmt.Errorf("The team already has a member called %s. Give this one another name.", in.Name)
	}
	if !slices.ContainsFunc(spots(def), func(s Spot) bool { return s.After == in.After }) {
		if in.After == "" {
			return "", errors.New("The team chooses its first stage by condition, so nobody can step in before it. Pick another place.")
		}
		return "", fmt.Errorf("A member cannot step in after the stage %q. Pick another place.", in.After)
	}
	stage := m.Stage
	for n := 2; slices.ContainsFunc(def.Blueprint.Root.Stages, func(s *ofs.Stage) bool { return s.Name == stage }) || stage == "end" || stage == "start" || stage == "foreman"; n++ {
		stage = fmt.Sprintf("%s-%d", m.Stage, n)
	}

	path := filepath.Join(DefDir(f.Project), "factory.yaml")
	old, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	data, err := withStage(old, in.After, stage, id, m.Prompt)
	if err != nil {
		return "", err
	}
	text, err := workerText(m)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	back := func(err error) (string, error) {
		store.WriteFile(path, old)
		os.RemoveAll(dir)
		f.Reload()
		return "", fmt.Errorf("%s was not added: %w", in.Name, err)
	}
	if err := store.WriteFile(filepath.Join(dir, "worker.md"), text); err != nil {
		return back(err)
	}
	if err := store.WriteFile(path, data); err != nil {
		return back(err)
	}
	if err := f.Reload(); err != nil {
		return back(err)
	}
	if title(id) != in.Name {
		f.mu.Lock()
		if ms := f.st.Members[id]; ms != nil {
			ms.DisplayName = in.Name
			f.saveState()
		}
		f.mu.Unlock()
		f.changed()
	}
	return id, nil
}

// seatSlug is a member's folder name. A number at the end is joined to the
// word, since tester-2 is the second copy of tester.
func seatSlug(name string) string {
	id := worktree.Slug(name)
	if base, n, ok := splitCopy(id); ok {
		id = fmt.Sprintf("%s%d", base, n)
	}
	return id
}

// member is the ready-made member asked for, with what the owner changed in
// its job, or one of the owner's own.
func member(def *ofs.Factory, in NewMember) (members.Member, error) {
	if in.Template == "" {
		return ownMember(def, in)
	}
	m, ok := members.Get(in.Template)
	if !ok {
		return m, fmt.Errorf("There is no ready-made member %q.", in.Template)
	}
	if !fits(def, m) {
		return m, fmt.Errorf("%s cannot join this team: a research team changes no files and runs no commands.", m.Name)
	}
	if in.Job != "" && in.Job != m.Job {
		sec := ParseSections(m.Body)
		sec["role"] += "\n\nIn this team the owner asks of you: " + in.Job
		m.Body = FormatSections(sec)
		m.Prompt += " The owner asks of this member: " + in.Job
	}
	return m, nil
}

func ownMember(def *ofs.Factory, in NewMember) (members.Member, error) {
	if in.Job == "" {
		return members.Member{}, errors.New("Say what the member should do.")
	}
	if in.Name == "" {
		return members.Member{}, errors.New("Give the member a name.")
	}
	m := members.Member{Name: in.Name, Role: "custom", Stage: seatSlug(in.Name), Tools: ReadOnlyTools, Extras: []string{"git", "shell", "web"},
		Prompt: "Do your part of this task: " + in.Job}
	never := "Change no files. Say what is wrong or missing and where; the member whose work it is changes it."
	switch {
	case def.Report:
		m.Extras = []string{"web"}
	case in.Changes:
		m.Role, m.Tools, m.Extras, m.Changes = "implement", nil, []string{"web"}, true
		never = "Change nothing your part does not need."
	}
	m.Body = FormatSections(map[string]string{
		"role":   "You are " + in.Name + ", a specialist in this team. The owner added you for this: " + in.Job,
		"does":   "- Read the request and what the members before you handed over, and look at the work itself before you judge it.\n- Do the part you were added for, thoroughly, and leave the rest to the others.\n- When this task has nothing for you, say so in one line and hand it on.\n- When the request leaves something open, take the smaller reading and say which.",
		"never":  "- " + never,
		"report": "What you found or did, most important first, with where to see it, and what is unsure.",
		"done":   "Your part of the request is done, and you saw it yourself.",
	})
	return m, nil
}

// workerText is the member as a worker file.
func workerText(m members.Member) ([]byte, error) {
	type ext struct {
		Tools  []string `yaml:"tools,omitempty,flow"`
		Extras []string `yaml:"extras,omitempty,flow"`
	}
	front := struct {
		Role string `yaml:"workerRole"`
		Ext  *ext   `yaml:"x-rig-roll,omitempty"`
	}{Role: m.Role}
	if len(m.Tools)+len(m.Extras) > 0 {
		front.Ext = &ext{m.Tools, m.Extras}
	}
	b, err := yaml.Marshal(front)
	return []byte("---\n" + string(b) + "---\n" + m.Body), err
}

// RemoveMember takes a member out of the team with the stages it works at:
// what led to them goes on to what came after. It is refused, with nothing
// changed, for the Lead, for a member at work, while a task stands at one of
// its stages, and where the order without it cannot be worked out.
func (f *Factory) RemoveMember(name string) (string, error) {
	f.mu.Lock()
	name = f.roleOf(name)
	r := f.role(name)
	if r == nil {
		f.mu.Unlock()
		return "", fmt.Errorf("There is no member %q.", name)
	}
	label := f.memberName(name)
	err := f.idleSeat(r)
	f.mu.Unlock()
	if err != nil {
		return "", err
	}
	path := filepath.Join(DefDir(f.Project), "factory.yaml")
	f.yamlMu.Lock()
	old, err := os.ReadFile(path)
	f.yamlMu.Unlock()
	if err != nil {
		return "", err
	}
	took := false
	back := func(err error) (string, error) {
		if took {
			f.yamlMu.Lock()
			store.WriteFile(path, old)
			f.Reload()
			f.yamlMu.Unlock()
		}
		return "", err
	}
	for {
		f.mu.Lock()
		stage := f.stageNaming(name)
		f.mu.Unlock()
		if stage == "" {
			break
		}
		if err := f.RemoveStage(stage); err != nil {
			return back(fmt.Errorf("%s stays: %w", label, err))
		}
		took = true
	}
	out, err := f.RemoveSeat("owner", name, "")
	if err != nil {
		return back(err)
	}
	return out, nil
}

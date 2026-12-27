package hub

// A crew is a second team for a team (design 4.2): rig-roll clones the
// first team's folder into the projects folder, makes a team there and links
// the two so that only what is handed over goes across (handed.go).

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"rigroll/internal/factory"
	"rigroll/internal/worktree"
)

// CrewPlan is what making a crew for a team would do, or why it cannot: what
// the window says before the owner decides.
type CrewPlan struct {
	Team    string  `json:"team"`
	Refused string  `json:"refused,omitempty"`
	Folder  string  `json:"folder,omitempty"` // the clone, for the name given
	Branch  string  `json:"branch,omitempty"`
	Check   string  `json:"check,omitempty"`
	Limit   float64 `json:"limit"`  // the crew's daily limit, USD
	Prompt  string  `json:"prompt"` // the link's text, unless he changes it
}

// CrewRequest is what the owner gives to make a crew.
type CrewRequest struct {
	Name     string `json:"name"`
	Template string `json:"template"`
	Prompt   string `json:"prompt"`
}

// Crew is the crew of the team parentID that team names, by id or else by
// name. Only the team a crew was made for reaches it: a link gives nothing.
func (h *Hub) Crew(parentID, team string) (*factory.Factory, error) {
	team = strings.TrimSpace(team)
	var mine []Entry
	var names []string
	for _, e := range h.Entries() {
		if e.CrewOf == parentID {
			mine, names = append(mine, e), append(names, e.Name)
		}
	}
	i := slices.IndexFunc(mine, func(e Entry) bool { return e.ID == team })
	if i < 0 {
		i = slices.IndexFunc(mine, func(e Entry) bool { return strings.EqualFold(e.Name, team) })
	}
	if i < 0 {
		yours := "Your team has no crew."
		if len(names) > 0 {
			yours = "Your crews: " + strings.Join(names, ", ") + "."
		}
		return nil, fmt.Errorf("%q is not a crew made for this team, so you cannot read or change it; a link does not count. %s Leave team out to act on your own team.", team, yours)
	}
	f, why := h.running(mine[i].ID)
	if f == nil {
		return nil, fmt.Errorf("The crew %s did not start, so nothing can be read or changed there. %s", mine[i].Name, why)
	}
	return f, nil
}

// orphanLocked ends the crews of a team that had this id before: ids are used
// again, and a new team must not get them. crewOf stays set, so that a crew
// is still known as a clone. The caller holds h.mu.
func (h *Hub) orphanLocked(id string) {
	for i := range h.reg {
		if h.reg[i].CrewOf == id {
			h.reg[i].CrewOf = "removed:" + id
		}
	}
}

// CrewPreview says what a crew of this name for the team would be. It writes
// nothing.
func (h *Hub) CrewPreview(id, name string) (*CrewPlan, error) {
	p := &CrewPlan{Team: h.nameOf(id, id), Limit: factory.DefaultSpendLimit}
	p.Prompt = p.Team + " hands you tasks. Build each as it says, check it, and report what you did."
	from, branch, err := h.crewSource(id)
	var none *NoFactoryError
	switch {
	case errors.As(err, &none):
		return nil, err
	case err != nil:
		p.Refused = err.Error()
		return p, nil
	}
	p.Branch, p.Check = branch, from.Config().Check
	if name = strings.TrimSpace(name); name != "" {
		if p.Folder, err = h.crewFolder(name); err != nil {
			p.Refused = err.Error()
		}
	}
	return p, nil
}

// crewSource is the first team of a crew and the branch its clone starts
// from, or why it cannot have one.
func (h *Hub) crewSource(id string) (*factory.Factory, string, error) {
	if isFar(id) {
		return nil, "", errors.New("A crew can be made only for a team on this computer.")
	}
	entries := h.Entries()
	i := slices.IndexFunc(entries, func(e Entry) bool { return e.ID == id })
	if i < 0 {
		return nil, "", &NoFactoryError{id}
	}
	e := entries[i]
	no := func(why string, a ...any) (*factory.Factory, string, error) {
		return nil, "", fmt.Errorf("%s cannot have a crew: %s", e.Name, fmt.Sprintf(why, a...))
	}
	switch {
	case h.opt.Projects == "":
		return no("this rig-roll has no folder to clone into.")
	case !worktree.IsRepo(e.Project):
		return no("its folder %s is not a git repository.", e.Project)
	}
	if root := worktree.Root(e.Project); !worktree.SamePath(root, e.Project) {
		return no("%s is a folder inside the repository at %s. A crew needs a team on the repository's top folder.", e.Project, root)
	}
	if _, err := worktree.Head(e.Project, "HEAD"); err != nil {
		return no("the repository in %s has no commit yet. Commit once, then make the crew.", e.Project)
	}
	branch := worktree.OnBranch(e.Project)
	if branch == "" {
		return no("its folder %s is on no branch (a detached HEAD). Switch to a branch there first.", e.Project)
	}
	// A clone would take it along, and it would be used in place of the
	// template picked.
	if worktree.Tracks(e.Project, ".rig-roll") {
		return no("git has a team folder, %s, committed, which the clone would use in place of the template you pick. Take it out of git first.", factory.StateDir(e.Project))
	}
	if projects, err := filepath.Abs(h.opt.Projects); err != nil || worktree.Inside(e.Project, projects) {
		return no("the projects folder %s is inside its folder %s.", h.opt.Projects, e.Project)
	}
	f, why := h.running(id)
	switch {
	case f == nil:
		return no("it is missing or could not start. %s", why)
	case f.Held():
		return no("it is held, so it works here no more.")
	}
	if err := f.HandsWork(); err != nil {
		return no("%v", err)
	}
	return f, branch, nil
}

// NewFolder is a folder under the projects folder, not there yet, for a team
// made without a folder of its own.
func (h *Hub) NewFolder(name string) (string, error) {
	if h.opt.Projects == "" {
		return "", errors.New("This rig-roll has no projects folder, so name the folder the team works in.")
	}
	return h.crewFolder(name)
}

// crewFolder is the first free folder for a crew of this name.
func (h *Hub) crewFolder(name string) (string, error) {
	root, err := filepath.Abs(h.opt.Projects)
	if err != nil {
		return "", err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	base := filepath.Join(root, Slug(name))
	dir := base
	for n := 2; ; n++ {
		err := h.targetFreeLocked(dir)
		if err == nil {
			return dir, nil
		}
		if n > 100 {
			return "", err
		}
		dir = fmt.Sprintf("%s-%d", base, n)
	}
}

// crewMaker is the provider the first team's Lead runs on, when Pi still
// offers it; "" takes the preselected one.
func (h *Hub) crewMaker(project string) string {
	on := factory.MakerOf(factory.LeadProvider(project))
	if slices.ContainsFunc(factory.Makers(h.modelList(false)), func(m factory.Maker) bool { return m.Key == on }) {
		return on
	}
	return ""
}

// MakeCrew clones the team's folder, makes a team from the template on the
// clone with the same check command and auto mode on, and links the two. After a failure no
// clone, team or link is left, and the first team's folder is never changed.
func (h *Hub) MakeCrew(id string, req CrewRequest) (_ *Created, failed error) {
	// What can be refused without the clone is refused before it.
	from, branch, err := h.crewSource(id)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, errors.New("Give the crew a name.")
	}
	// Work is handed over by the team's name (Hand), so no two may share one.
	if slices.ContainsFunc(h.Entries(), func(e Entry) bool { return strings.EqualFold(e.Name, name) }) {
		return nil, fmt.Errorf("There is already a team called %s. Give the crew another name.", name)
	}
	prompt, err := cleanPrompt(req.Prompt)
	if err != nil {
		return nil, err
	}
	if _, err := h.source(CreateRequest{Template: req.Template}); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(h.templates, func(t Template) bool { return t.ID == req.Template && t.Report }) {
		return nil, errors.New("A research team takes no handed work, so it cannot be a crew. Pick another template.")
	}
	dir, err := h.crewFolder(name)
	if err != nil {
		return nil, err
	}
	done, err := h.reserve(dir)
	if err != nil {
		return nil, err
	}
	keep := false // a team that could not be taken away again keeps its folder
	defer func() { done(failed != nil && !keep) }()
	if err := worktree.CloneLocal(h.ctx, from.Project, branch, dir); err != nil {
		return nil, fmt.Errorf("rig-roll could not clone %s, so no crew was made. %w", from.Project, err)
	}

	h.cmu.Lock()
	out, err := h.create(CreateRequest{Name: name, Project: dir, Template: req.Template, Provider: h.crewMaker(from.Project), crewOf: id}, true)
	h.cmu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("The crew was not made. %w", err)
	}
	if err := h.joinCrew(from, out.ID, prompt); err != nil {
		var left *LeftError
		if rerr := h.Remove(out.ID); rerr != nil && !errors.As(rerr, &left) {
			keep = true
			return nil, fmt.Errorf("The link to the crew could not be made: %v. The team %s could not be taken away again: %v Remove it in the menu of its line in the bar.", err, name, rerr)
		}
		return nil, fmt.Errorf("The crew was not made, because the link to it could not be made. %w", err)
	}
	out.Notes = append(out.Notes, crewAutoWords)
	return out, nil
}

// joinCrew gives the new team the first team's check command and auto mode,
// and links them.
func (h *Hub) joinCrew(from *factory.Factory, crew, prompt string) error {
	to := h.Factory(crew)
	if to == nil {
		return errors.New("The new team is not there any more.")
	}
	if err := pauseAsParent(from, to); err != nil { // pause.go
		return err
	}
	auto := true
	patch := factory.ConfigPatch{Auto: &auto}
	if check := from.Config().Check; check != "" {
		patch.Check = &check
	}
	if err := to.PatchConfig(patch); err != nil {
		return err
	}
	if _, err := h.AddLinkWhen(from.ID, crew, prompt, false, "", "hand"); err != nil {
		return err
	}
	return h.markCrewAuto(crew)
}

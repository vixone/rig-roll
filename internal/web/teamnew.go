package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/worktree"
)

// team_new: the Lead of the team on rig-roll's own checkout makes a new team,
// or a crew for its own, as the New factory window and "Make a crew" do. Its
// rows in the table of actions have makesTeams: nobody else's Lead can use
// them, and in a turn the owner's own message started they are done at once.

var errMakesTeams = errors.New("Only the team that works on rig-roll itself can make teams. The owner makes one on the page, with New factory or Make a crew.")

// refused says why this team's Lead cannot use a at all.
func (a *action) refused(f *factory.Factory) error {
	if a.makesTeams && !f.MakesTeams() {
		return errMakesTeams
	}
	return nil
}

// atOnce says whether a needs no card just now.
func (a *action) atOnce(f *factory.Factory) bool {
	return a.makesTeams && f.OwnerTurn()
}

func teamRows() []*action {
	const say, ask = "make new teams", "A new team reaches past this one. No card comes when your own message asks for one."
	name := func(c *actCtx) string {
		if c.a.Name == nil {
			return ""
		}
		return strings.TrimSpace(*c.a.Name)
	}
	row := func(verb, route string, a action) *action {
		a.Name, a.Key, a.Tool, a.Verb, a.Route = "hub.teams."+verb, "hub.teams", "team_new", verb, route
		a.Say, a.Ask, a.makesTeams, a.Undo = say, ask, true, "remove it on the All factories page"
		return &a
	}
	return []*action{
		row("team", "POST /api/factories", action{
			run:    func(c *actCtx) (string, error) { return c.s.newTeam(c, name(c)) },
			did:    func(c *actCtx) string { return "made the team " + name(c) },
			want:   func(c *actCtx) string { return "make the new team " + name(c) },
			before: newTeamCard,
		}),
		row("crew", "POST /api/f/{id}/crew", action{
			run:    func(c *actCtx) (string, error) { return c.s.newCrew(c, name(c)) },
			did:    func(c *actCtx) string { return "made the crew " + name(c) },
			want:   func(c *actCtx) string { return "make the crew " + name(c) + " for this team" },
			before: newTeamCard,
		}),
	}
}

// newTeamCard is what the approve card shows and keeps: the fields team_new
// has and no other, so that no key or password is stored.
func newTeamCard(c *actCtx) ([]string, string, error) {
	a := c.a
	if a.Name == nil || strings.TrimSpace(*a.Name) == "" {
		return nil, "", errors.New("Give the new team a name.")
	}
	git := strings.TrimSpace(a.Git)
	if git != "" {
		if _, err := worktree.ParseAddress(git); err != nil {
			return nil, "", keyWords(err)
		}
	}
	keep := map[string]string{"action": a.Action, "reason": c.reason()}
	facts := []string{}
	for _, f := range []struct{ key, label, value string }{
		{"name", "Name", *a.Name}, {"template", "Template", firstOf(a.Template, "starter")}, {"folder", "Folder", a.Folder},
		{"git", "Git address", git}, {"branch", "Branch", a.Branch}, {"prompt", "What this team hands it", a.Prompt},
	} {
		if v := strings.TrimSpace(f.value); v != "" {
			keep[f.key] = v
			facts = append(facts, f.label+": "+v)
		}
	}
	switch {
	case a.Action == "crew":
		facts = append(facts, "It gets its own clone of this team's project and a link from this team.")
	case git == "" && strings.TrimSpace(a.Folder) == "":
		facts = append(facts, "It gets a new folder under rig-roll's projects folder.")
	}
	if a.Action == "crew" || strings.TrimSpace(a.Template) == "swarm" {
		facts = append(facts, "It starts on auto mode: it goes on without asking, except when really blocked.")
	}
	b, err := json.Marshal(keep)
	return facts, string(b), err
}

// keyWords says where the owner gives a key, when err asks for one.
func keyWords(err error) error {
	if !worktree.NeedsKey(err) {
		return err
	}
	return fmt.Errorf("%w The owner gives it in the New factory window on the page; never ask for it or take it in the chat.", err)
}

func (s *Server) newTeam(c *actCtx, name string) (string, error) {
	req := hub.CreateRequest{Name: name, Project: strings.TrimSpace(c.a.Folder), Template: strings.TrimSpace(c.a.Template),
		GitSource: hub.GitSource{Git: strings.TrimSpace(c.a.Git), Branch: strings.TrimSpace(c.a.Branch)}}
	if req.Project == "" && req.Git == "" && name != "" {
		dir, err := s.Hub.NewFolder(name)
		if err != nil {
			return "", err
		}
		req.Project = dir
	}
	out, err := s.Hub.Create(req)
	if err != nil {
		return "", keyWords(err)
	}
	return s.madeWords("Made the team", name, out), nil
}

func (s *Server) newCrew(c *actCtx, name string) (string, error) {
	req := hub.CrewRequest{Name: name, Template: strings.TrimSpace(c.a.Template), Prompt: strings.TrimSpace(c.a.Prompt)}
	if req.Prompt == "" { // the words the window offers
		p, err := s.Hub.CrewPreview(c.f.ID, "")
		if err != nil {
			return "", err
		}
		req.Prompt = p.Prompt
	}
	out, err := s.Hub.MakeCrew(c.f.ID, req)
	if err != nil {
		return "", err
	}
	return s.madeWords("Made the crew, linked to this team,", name, out), nil
}

// madeWords is the answer to team_new: what the Lead tells the owner.
func (s *Server) madeWords(made, name string, out *hub.Created) string {
	lines := []string{fmt.Sprintf("%s %s in the folder %s. Its page: http://%s/f/%s", made, name, out.Project, s.browserHost(), out.ID)}
	if out.Reused {
		lines = append(lines, "The folder had a team's definition from before, which is used as it is, not the template.")
	}
	return strings.Join(append(lines, out.Notes...), "\n")
}

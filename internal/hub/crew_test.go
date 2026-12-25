package hub

// A crew made for a team: a clone, a team on it and a "hand" link (T-267,
// design 4.2 and 8.3).

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// crewOwner is a hub with the team A, made with a check command on project,
// and a projects folder that is not there yet.
func crewOwner(t *testing.T, project string, rules ...pitest.Rule) (*Hub, string) {
	t.Helper()
	pitest.Use(t, rules...)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	opt := crewOptions(t.TempDir())
	opt.Order = []string{"workers", "research"}
	opt.Templates["research"] = fs.FS(os.DirFS("../../templates/research"))
	opt.Projects = filepath.Join(t.TempDir(), "projects")
	h, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	h.Start()
	if _, err := h.Create(CreateRequest{Name: "A", Project: project}); err != nil {
		t.Fatal(err)
	}
	check := "test -d ."
	if err := h.Factory("a").PatchConfig(factory.ConfigPatch{Check: &check}); err != nil {
		t.Fatal(err)
	}
	return h, opt.Projects
}

var crewAsked = CrewRequest{Name: "A crew", Template: "workers", Prompt: "Build what you are given."}

// firstFolder is all of the first team's repository that making a crew could
// change.
func firstFolder(t *testing.T, project string) string {
	t.Helper()
	config, err := os.ReadFile(filepath.Join(project, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	return string(config) + gitIn(t, project, "for-each-ref") + gitIn(t, project, "status", "--porcelain") + gitIn(t, project, "symbolic-ref", "HEAD")
}

func TestACrewIsMadeAndTakesATask(t *testing.T) {
	h, projects := crewOwner(t, defined(t, true), crewRules(0)...)
	a := h.Factory("a")
	commitFile(t, a.Project, "newer.txt", "newer\n")
	before := firstFolder(t, a.Project)

	plan, err := h.CrewPreview("a", "A crew")
	if err != nil || plan.Refused != "" || plan.Folder != filepath.Join(projects, "a-crew") ||
		plan.Branch == "" || plan.Check != "test -d ." || plan.Limit != factory.DefaultSpendLimit || plan.Prompt == "" {
		t.Fatalf("plan %+v %v", plan, err)
	}
	if _, err := os.Stat(projects); !os.IsNotExist(err) {
		t.Fatal("the preview made the projects folder")
	}

	out, err := h.MakeCrew("a", crewAsked)
	if err != nil {
		t.Fatal(err)
	}
	crew := h.Factory(out.ID)
	if out.ID != "a-crew" || crew.Project != plan.Folder || crew.Config().Check != "test -d ." {
		t.Fatalf("crew %s on %s, check %q", out.ID, crew.Project, crew.Config().Check)
	}
	var workers bool
	for _, m := range crew.Summary().Members {
		workers = workers || m.Name == "worker"
	}
	if !workers {
		t.Fatal("the crew was not made from the picked template")
	}
	if ls := h.Links(); len(ls) != 1 || ls[0].From != "a" || ls[0].To != "a-crew" || ls[0].When != "hand" || !ls[0].Ask || ls[0].Prompt != crewAsked.Prompt {
		t.Fatalf("links %+v", ls)
	}
	if remotes := gitIn(t, crew.Project, "remote"); remotes != "" {
		t.Fatalf("the clone has the remote %q", remotes)
	}
	if after := firstFolder(t, a.Project); after != before {
		t.Fatalf("the first folder changed:\n%s\n---\n%s", before, after)
	}

	id := keptTask(t, a, "Build the parser")
	if _, err := h.Hand("a", "A crew", []string{id}, "", ""); err != nil {
		t.Fatal(err)
	}
	var card string
	for _, d := range item(t, a, id).Decisions {
		if d.Kind == "link" {
			card = d.ID
		}
	}
	if err := a.Answer(card, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "A's merge card", func() bool { return mergeCardOf(item(t, a, id)) != "" })
	if show := gitIn(t, a.Project, "show", item(t, a, id).Branch+":parser.txt"); show != "parser" {
		t.Fatalf("parser.txt = %q", show)
	}

	// Work is handed over by the team's name, so a taken one is refused
	// before anything is cloned.
	taken := crewAsked
	taken.Name = "a CREW"
	if _, err := h.MakeCrew("a", taken); err == nil || !strings.Contains(err.Error(), "already a team called") {
		t.Fatalf("a taken name: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projects, "a-crew-2")); !os.IsNotExist(err) {
		t.Fatal("a refused crew left a folder")
	}

	second := crewAsked
	second.Name = "A crew 2"
	two, err := h.MakeCrew("a", second)
	if err != nil {
		t.Fatal(err)
	}
	if two.Project != filepath.Join(projects, "a-crew-2") || len(h.Links()) != 2 {
		t.Fatalf("second crew %+v, links %+v", two, h.Links())
	}

	// Removing a crew leaves its clone, and the window can say so.
	if r, err := h.RemovalPreview(two.ID); err != nil || !r.Clone {
		t.Fatalf("removal %+v %v", r, err)
	}
	if r, err := h.RemovalPreview("a"); err != nil || r.Clone {
		t.Fatalf("removal of A %+v %v", r, err)
	}
	if err := h.RemoveWithFiles(two.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(two.Project, "newer.txt")); err != nil || len(h.Links()) != 1 {
		t.Fatalf("after removal: %v, links %+v", err, h.Links())
	}
}

// Whatever step fails, no clone, team or link is left.
func TestAFailedCrewLeavesNothing(t *testing.T) {
	asFolder := func(t *testing.T, path string) {
		os.Remove(path)
		if err := os.MkdirAll(filepath.Join(path, "x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		step, says string
		spoil      func(t *testing.T, h *Hub)
	}{
		{"clone", "could not clone", func(t *testing.T, h *Hub) {
			p := h.Factory("a").Project
			commitFile(t, p, "lost.txt", "lost\n")
			id := gitIn(t, p, "rev-parse", "HEAD:lost.txt")
			if err := os.Remove(filepath.Join(p, ".git", "objects", id[:2], id[2:])); err != nil {
				t.Fatal(err)
			}
		}},
		{"team", "The crew was not made", func(t *testing.T, h *Hub) { asFolder(t, filepath.Join(h.opt.Home, "registry.json")) }},
		{"link", "the link to it could not be made", func(t *testing.T, h *Hub) { asFolder(t, h.linksPath()) }},
	} {
		t.Run(c.step, func(t *testing.T) {
			h, projects := crewOwner(t, defined(t, true))
			c.spoil(t, h)
			_, err := h.MakeCrew("a", crewAsked)
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("said %v", err)
			}
			if _, err := os.Stat(projects); !os.IsNotExist(err) {
				t.Fatalf("the clone or the projects folder is left: %v", err)
			}
			if es := h.Entries(); len(es) != 1 || h.Factory("a-crew") != nil || len(h.Links()) != 0 {
				t.Fatalf("left: %+v %+v", es, h.Links())
			}
		})
	}
}

func TestWhoCannotHaveACrew(t *testing.T) {
	nothing := func(t *testing.T, h *Hub, p string) {}
	for _, c := range []struct {
		name, says string
		project    func(t *testing.T) string
		then       func(t *testing.T, h *Hub, p string)
	}{
		{"no git", "is not a git repository", func(t *testing.T) string { return defined(t, false) }, nothing},
		{"no commit", "has no commit yet", func(t *testing.T) string { return defined(t, false) },
			func(t *testing.T, h *Hub, p string) { gitIn(t, p, "init", "-q") }},
		{"detached", "on no branch", nil,
			func(t *testing.T, h *Hub, p string) { gitIn(t, p, "checkout", "-q", "--detach") }},
		{"a folder inside a repository", "is a folder inside the repository", func(t *testing.T) string {
			root := defined(t, true)
			sub := filepath.Join(root, "sub")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(root, ".rig-roll"), filepath.Join(sub, ".rig-roll")); err != nil {
				t.Fatal(err)
			}
			return sub
		}, nothing},
		{"a committed team folder", "committed", nil, func(t *testing.T, h *Hub, p string) {
			gitIn(t, p, "add", "-f", ".rig-roll/factory")
			gitIn(t, p, "commit", "-q", "-m", "team")
		}},
		{"the projects folder inside", "projects folder", nil,
			func(t *testing.T, h *Hub, p string) { h.opt.Projects = filepath.Join(p, "in") }},
		{"a research team", "research team", func(t *testing.T) string {
			p := defined(t, true)
			f := filepath.Join(factory.DefDir(p), "factory.yaml")
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f, append(b, "x-rig-roll:\n  ends: report\n"...), 0o644); err != nil {
				t.Fatal(err)
			}
			return p
		}, nothing},
		{"held", "is held", nil, func(t *testing.T, h *Hub, p string) {
			h.Factory("a").Close()
			if _, err := factory.SetHeld(p, true); err != nil {
				t.Fatal(err)
			}
			unopen(h, "a")
		}},
		{"not started", "could not start", nil, func(t *testing.T, h *Hub, p string) {
			h.Factory("a").Close()
			os.RemoveAll(factory.DefDir(p))
			unopen(h, "a")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			project := ""
			if c.project != nil {
				project = c.project(t)
			} else {
				project = defined(t, true)
			}
			h, projects := crewOwner(t, project)
			c.then(t, h, project)
			plan, err := h.CrewPreview("a", "A crew")
			if err != nil || !strings.Contains(plan.Refused, c.says) {
				t.Fatalf("preview %+v %v", plan, err)
			}
			if _, err := h.MakeCrew("a", crewAsked); err == nil || err.Error() != plan.Refused {
				t.Fatalf("make said %v", err)
			}
			if _, err := os.Stat(projects); !os.IsNotExist(err) || len(h.Entries()) != 1 || len(h.Links()) != 0 {
				t.Fatalf("something was made: %v %+v", err, h.Entries())
			}
		})
	}
}

func TestWhatACrewNeeds(t *testing.T) {
	h, projects := crewOwner(t, defined(t, true))
	for says, req := range map[string]CrewRequest{
		"name":                     {Template: "workers", Prompt: "Build."},
		"should happen":            {Name: "C", Template: "workers"},
		"research":                 {Name: "C", Template: "research", Prompt: "Build."},
		`There is no template "x"`: {Name: "C", Template: "x", Prompt: "Build."},
	} {
		if _, err := h.MakeCrew("a", req); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%+v said %v", req, err)
		}
	}
	if _, err := os.Stat(projects); !os.IsNotExist(err) {
		t.Fatal("something was cloned")
	}
	if p, err := h.CrewPreview("srv~a", "C"); err != nil || !strings.Contains(p.Refused, "on this computer") {
		t.Fatalf("a server's team: %+v %v", p, err)
	}
	if _, err := h.CrewPreview("nobody", "C"); err == nil {
		t.Fatal("no such team")
	}
}

// unopen drops the open team, so that the hub opens it again.
func unopen(h *Hub, id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.factories, id)
}

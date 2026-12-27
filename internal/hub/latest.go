package hub

// A new team runs on the latest models of one provider the owner is signed
// in to (internal/factory/latest.go). The server keeps Pi's list of models
// new, says which provider a team about to be made runs on, and shows each
// member's model before it is made.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/ofs"
	"rigroll/internal/pirun"
)

// modelsEvery is how often the server has Pi fetch its list of models.
const modelsEvery = 24 * time.Hour

// ModelList is the models Pi offers, from the list Models keeps; nil when
// Pi cannot say.
func (h *Hub) ModelList() []factory.ModelRef { return h.modelList(false) }

func (h *Hub) modelList(refresh bool) []factory.ModelRef {
	raw, err := h.Models(refresh)
	if err != nil && refresh {
		raw, err = h.Models(false)
	}
	if err != nil {
		return nil
	}
	var all []struct{ Provider, ID string }
	json.Unmarshal(raw, &all)
	list := make([]factory.ModelRef, len(all))
	for i, m := range all {
		list[i] = factory.ModelRef{Provider: m.Provider, ID: m.ID}
	}
	return list
}

// RefreshModels has Pi fetch its list of models and reads it again, so a
// newer model is seen without a restart. With no network the saved list
// stays.
func (h *Hub) RefreshModels(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	argv := pirun.Command()
	cmd := exec.CommandContext(ctx, argv[0], append(argv[1:len(argv):len(argv)], "--agent-dir", h.AgentDir(), "update", "--models")...)
	cmd.Dir, cmd.WaitDelay = h.opt.Home, 5*time.Second
	cmd.Run()
	if ctx.Err() == nil {
		h.Models(true)
	}
}

// KeepModelsNew fetches the list of models now and then once a day, until
// Close. Only the server calls it.
func (h *Hub) KeepModelsNew() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	h.stopModels = func() { cancel(); <-done }
	go func() {
		defer close(done)
		for {
			h.RefreshModels(ctx)
			select {
			case <-ctx.Done():
				return
			case <-time.After(modelsEvery):
			}
		}
	}()
}

// preselect is the provider a new team runs on when none is chosen: the one
// the Lead of the newest team runs on, else the first of makers; "" when
// there is none.
func (h *Hub) preselect(makers []factory.Maker) string {
	if len(makers) == 0 {
		return ""
	}
	h.mu.Lock()
	reg := slices.Clone(h.reg)
	h.mu.Unlock()
	if len(reg) > 0 {
		on := factory.MakerOf(factory.LeadProvider(reg[len(reg)-1].Project))
		if slices.ContainsFunc(makers, func(m factory.Maker) bool { return m.Key == on }) {
			return on
		}
	}
	return makers[0].Key
}

// ChatModel is the model the New factory chat runs on: the newest strong
// model of the provider a new team would run on. With no such model in Pi's
// list both are empty; with every one refused, only model is.
func (h *Hub) ChatModel(refused func(factory.ModelRef) bool) (model, maker string) {
	list := h.ModelList()
	makers := factory.Makers(list)
	on := h.preselect(makers)
	if _, ok := factory.StrongModel(list, on, nil); !ok {
		return "", ""
	}
	if m, ok := factory.StrongModel(list, on, refused); ok {
		model = m.String()
	}
	i := slices.IndexFunc(makers, func(m factory.Maker) bool { return m.Key == on })
	return model, makers[i].Name
}

// hadTeam says whether project has a team's state, which keeps its models.
func hadTeam(project string) bool {
	_, err := os.Stat(filepath.Join(factory.StateDir(project), "state.json"))
	return err == nil
}

// newMaker is the provider the team about to be made on project runs on:
// the one asked for, else the preselected one; "" keeps it as before.
func (h *Hub) newMaker(asked, project string) (string, error) {
	if hadTeam(project) {
		return "", nil
	}
	makers := factory.Makers(h.modelList(true))
	if asked == "" {
		return h.preselect(makers), nil
	}
	if !slices.ContainsFunc(makers, func(m factory.Maker) bool { return m.Key == asked }) {
		return "", fmt.Errorf("Pi offers no models of %q with your sign-ins, so no team was made. Choose another provider.", asked)
	}
	return asked, nil
}

// Preview is what a team about to be made would run on.
type Preview struct {
	// Makers are the providers to choose from; none for a folder whose team
	// keeps its models.
	Makers   []factory.Maker       `json:"makers"`
	Provider string                `json:"provider"`
	Seats    []factory.SeatPreview `json:"seats"`
	// Web is web search's row for a research team, which cannot be made
	// until it is installed.
	Web *factory.OfferedRow `json:"web,omitempty"`
	// Limit is the daily limit the template gives the team, when that is not
	// the usual one, and LimitWhy the reason.
	Limit    float64 `json:"limit,omitempty"`
	LimitWhy string  `json:"limitWhy,omitempty"`
	// Auto says the team starts on auto mode.
	Auto bool `json:"auto,omitempty"`
}

// Preview says which model each member would get if Create were called with
// req now. It writes nothing into the project.
func (h *Hub) Preview(req CreateRequest) (*Preview, error) {
	project := ""
	if req.Project != "" {
		if dir, _, err := h.Folder(req.Project); err == nil {
			project = dir
		}
	}
	def, err := h.previewDef(req, project)
	if err != nil {
		return nil, err
	}
	list := h.ModelList()
	out := &Preview{Makers: []factory.Maker{}, Auto: def.Auto}
	if project == "" || !hadTeam(project) {
		out.Makers = append(out.Makers, factory.Makers(list)...)
		out.Provider = h.preselect(out.Makers)
		if req.Provider != "" && slices.ContainsFunc(out.Makers, func(m factory.Maker) bool { return m.Key == req.Provider }) {
			out.Provider = req.Provider
		}
	}
	opt := factory.Options{DefaultModel: h.opt.DefaultModel, TierModels: h.opt.TierModels, FlagTiers: h.opt.FlagTiers}
	out.Seats = opt.PreviewSeats(def, roles(def), project, out.Provider, list)
	limit := dailyLimits[h.ownTemplate(req, project)]
	out.Limit, out.LimitWhy = limit.USD, limit.Why
	if factory.ResearchNeedsWeb(def) {
		row := factory.OfferedExtra(h.offered, "web")
		out.Web = &row
	}
	return out, nil
}

// WebReady says whether web search is installed on this computer.
func (h *Hub) WebReady() bool { return factory.OfferedExtra(h.offered, "web").Ready }

// needsWeb refuses a research team while web search is not installed: it
// could not search.
func (h *Hub) needsWeb(req CreateRequest, project string) error {
	def, err := h.previewDef(req, project)
	if err != nil {
		return nil // create says what is wrong with the definition
	}
	if factory.ResearchNeedsWeb(def) && !h.WebReady() {
		return errors.New("This team searches the web, and web search is not installed on this computer, so no team was made. Install it with Install web search on New factory, then make the team.")
	}
	return nil
}

// previewDef is the definition Create would open for req.
func (h *Hub) previewDef(req CreateRequest, project string) (*ofs.Factory, error) {
	if project != "" {
		if _, err := os.Stat(filepath.Join(factory.DefDir(project), "factory.yaml")); err == nil {
			return ofs.Load(factory.DefDir(project))
		}
	}
	if req.SpecDir == "" {
		id := req.Template
		if id == "" {
			id = DefaultTemplate
		}
		if dir := h.TemplateDir(id); dir != "" {
			return ofs.Load(dir)
		}
		return nil, errors.New("There is no such template.")
	}
	src, err := CheckDir(req.SpecDir)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "rigroll-preview-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	dst := filepath.Join(tmp, "factory")
	if _, err := importTo(src, dst, true); err != nil {
		return nil, err
	}
	return ofs.Load(dst)
}

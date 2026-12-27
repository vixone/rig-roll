// Package hub is every factory on this machine: the registry, the templates
// factories are made from, and starting and stopping them.
package hub

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/offered"
	"rigroll/internal/ofs"
	"rigroll/internal/pirun"
	"rigroll/internal/plan"
	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// Entry is one factory in the registry.
type Entry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Project string `json:"project"`
	Created string `json:"created"`
	// Git and Branch are what the project folder was cloned from, when the
	// factory was made from a git address (clone.go).
	Git    string `json:"git,omitempty"`
	Branch string `json:"branch,omitempty"`
	// CrewOf is the team this one was made as a crew for (crew.go): its
	// project folder is a clone rig-roll made.
	CrewOf string `json:"crewOf,omitempty"`
	// CrewAuto says the crew has had its start on auto mode (crewauto.go).
	CrewAuto bool `json:"crewAuto,omitempty"`
}

// Template is a spec folder a factory can be made from.
type Template struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Blurb string   `json:"blurb"`
	Roles []string `json:"roles"`
	// Report marks a research team, which takes no handed work.
	Report bool `json:"report,omitempty"`
	// Limit is the daily limit its team starts with when that is not the
	// usual one, and LimitWhy the reason (templatelimit.go).
	Limit    float64 `json:"limit,omitempty"`
	LimitWhy string  `json:"limitWhy,omitempty"`
	dir      string
}

// Options are what the hub is started with.
type Options struct {
	Home         string           // ~/.rig-roll
	Templates    map[string]fs.FS // id to spec folder; the order is Order
	Order        []string
	DefaultModel string
	// TierModels are the models for template workers marked strong or
	// review (x-rig-roll tier), for members that have no model yet.
	TierModels map[string]string

	// FlagTiers are those of them given on this start, which also count for
	// a team being made (latest.go).
	FlagTiers map[string]string

	Env       func(factoryID, member string) []string
	ExtraArgs func(factoryID, member string) []string
	// URL is the running server's address (http://127.0.0.1:4600). When it
	// is set, members get rig-roll's team tools, which call back to it with a
	// token made from AgentKey.
	URL      string
	AgentKey []byte
	// SelfSource is rig-roll's own checkout, when the server can build
	// itself. The Lead of the factory on that folder may rebuild rig-roll.
	SelfSource string
	// Keeps are the folders a new factory's folder must be in, as in Docker,
	// where the rest of the container is lost with it; none means anywhere.
	Keeps []string
	// Projects is the folder a git address is cloned into.
	Projects string
}

// AgentToken is the token a member's tools present to the server. Each
// member has its own, so a member cannot act as another.
func (h *Hub) AgentToken(factoryID, member string) string {
	if len(h.opt.AgentKey) == 0 {
		return ""
	}
	mac := hmac.New(sha256.New, h.opt.AgentKey)
	mac.Write([]byte(factoryID + "\x00" + member))
	return hex.EncodeToString(mac.Sum(nil))
}

// Hub holds every factory.
type Hub struct {
	opt   Options
	mu    sync.Mutex
	reg   []Entry
	links []Link
	far   far // links with servers' teams (farlinks.go)
	// handed tasks (handed.go): handMu keeps one of them from being worked
	// on twice at a time; it is taken before dmu and mu.
	handMu    sync.Mutex
	handKick  chan struct{}
	handing   sync.WaitGroup
	factories map[string]*factory.Factory
	broken    map[string]string
	templates []Template

	smu  sync.Mutex
	seq  int64
	subs map[chan struct{}]struct{}

	mmu    sync.Mutex
	models json.RawMessage
	// stopModels ends KeepModelsNew; nil when it was not called.
	stopModels func()

	imu        sync.Mutex
	installing bool
	installLog string

	// dmu keeps two handovers from starting the same stopped factory twice,
	// and a factory that is being removed from being opened meanwhile. It
	// is taken before mu.
	dmu sync.Mutex
	// cmu makes one factory at a time, so that the clean-up after a failed
	// one never takes a folder another is being made in.
	cmu sync.Mutex
	// removing are the project folders whose factory is being removed: no
	// new one is made there until it has stopped. removals counts them, and
	// closing says the hub stops, so no new one begins (remove.go). Guarded
	// by mu.
	removing map[string]bool
	// started says Start has run, so a restored team is opened too.
	started  bool
	removals sync.WaitGroup
	closing  bool
	// cloning are the folders being cloned into, clones counts them, and
	// cancel stops them by ending ctx (clone.go). cloning is guarded by mu.
	cloning map[string]bool
	clones  sync.WaitGroup
	ctx     context.Context
	cancel  context.CancelFunc

	// rebuilt is the line about the last rebuild a Lead asked for.
	rebuilt string
	// drain is set while a rebuild waits: every team, and each one opened
	// meanwhile, starts no new stage (rebuild.go). Guarded by mu.
	drain bool
	// hold is set while a built restart waits for the members. Guarded by
	// mu.
	hold bool
	// holdMembers: the members wait too.
	holdMembers bool

	// offered are the packages installed on the owner's click (offered.go).
	offered *offered.Store

	// plan is how much of the owner's subscription limits is used, for all
	// teams.
	plan *plan.Store

	// approve runs an action the Lead asked for once the owner said Yes on
	// its approve card; the server sets it (SetApprover).
	amu     sync.Mutex
	approve func(f *factory.Factory, action, args string) (string, error)
}

// SetApprover sets what runs a Lead's action after the owner's Yes on its
// approve card.
func (h *Hub) SetApprover(fn func(f *factory.Factory, action, args string) (string, error)) {
	h.amu.Lock()
	h.approve = fn
	h.amu.Unlock()
}

func (h *Hub) onApprove(f *factory.Factory, action, args string) (string, error) {
	h.amu.Lock()
	fn := h.approve
	h.amu.Unlock()
	if fn == nil {
		return "", errors.New("rig-roll cannot run this action here.")
	}
	return fn(f, action, args)
}

// Home is where rig-roll keeps its own files: RIGROLL_HOME or ~/.rig-roll.
func Home() string {
	if h := os.Getenv("RIGROLL_HOME"); h != "" {
		return h
	}
	d, err := os.UserHomeDir()
	if err != nil {
		return ".rig-roll"
	}
	return filepath.Join(d, ".rig-roll")
}

// New reads the registry and the templates. Factories are opened by Start.
func New(opt Options) (*Hub, error) {
	h := &Hub{opt: opt, factories: map[string]*factory.Factory{}, broken: map[string]string{}, removing: map[string]bool{}, cloning: map[string]bool{}, subs: map[chan struct{}]struct{}{}, handKick: make(chan struct{}, 1)}
	h.ctx, h.cancel = context.WithCancel(context.Background())
	if err := os.MkdirAll(opt.Home, 0o755); err != nil {
		return nil, err
	}
	if _, err := store.ReadJSON(filepath.Join(opt.Home, "registry.json"), &h.reg); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", filepath.Join(opt.Home, "registry.json"), err)
	}
	if err := h.loadLinks(); err != nil {
		return nil, err
	}
	if err := h.loadFar(); err != nil {
		return nil, err
	}
	if err := h.loadTemplates(); err != nil {
		return nil, err
	}
	if err := h.ensureAgentDir(); err != nil {
		return nil, err
	}
	h.offered = offered.NewStore(opt.Home, h.offeredChanged)
	h.plan = plan.Open(filepath.Join(opt.Home, "plan.json"), h.AgentDir(), h.notify)
	return h, nil
}

// loadTemplates writes each template out under ~/.rig-roll/templates, where
// the spec reader can check it and new factories are copied from.
func (h *Hub) loadTemplates() error {
	base := filepath.Join(h.opt.Home, "templates")
	os.RemoveAll(base)
	for _, id := range h.opt.Order {
		src := h.opt.Templates[id]
		dir := filepath.Join(base, id)
		if err := copyFS(src, dir); err != nil {
			return err
		}
		def, err := ofs.Load(dir)
		if err != nil {
			return fmt.Errorf("the built-in template %s is broken: %w", id, err)
		}
		t := Template{ID: id, Name: def.Name, Blurb: strings.TrimSpace(fmt.Sprint(def.Raw["description"])), dir: dir}
		if t.Blurb == "<nil>" {
			t.Blurb = ""
		}
		t.Roles, t.Report = roles(def), def.Report
		t.Limit, t.LimitWhy = dailyLimits[id].USD, dailyLimits[id].Why
		h.templates = append(h.templates, t)
	}
	return nil
}

func roles(def *ofs.Factory) []string {
	var out []string
	seen := map[string]bool{}
	add := func(n string) {
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	add(def.Foreman)
	if def.Blueprint != nil {
		for _, s := range def.Blueprint.Root.Stages {
			add(s.Worker)
		}
	}
	var rest []string
	for n := range def.Workers {
		if !seen[n] {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	for _, n := range rest {
		add(n)
	}
	return out
}

func copyFS(src fs.FS, dst string) error {
	return fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(dst, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		b, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
}

// Plan is the hub's record of the subscription limits.
func (h *Hub) Plan() *plan.Store { return h.plan }

// Templates lists the templates.
func (h *Hub) Templates() []Template { return h.templates }

// Start opens every registered factory. One that cannot be opened is listed
// with the reason.
func (h *Hub) Start() {
	h.sweepKeys()
	h.mu.Lock()
	reg := append([]Entry(nil), h.reg...)
	h.started = true
	h.mu.Unlock()
	for _, e := range reg {
		h.open(e)
	}
	h.startOldCrews()
	h.handing.Add(1)
	go func() { defer h.handing.Done(); h.handLoop() }()
	h.handing.Add(1)
	go func() { defer h.handing.Done(); h.limitLoop() }() // limitpause.go
}

// open opens one factory; provider, when given, is the maker a team being
// made runs on.
func (h *Hub) open(e Entry, provider ...string) (*factory.Factory, error) {
	f, err := factory.Open(factory.Options{FlagTiers: h.opt.FlagTiers, Provider: strings.Join(provider, ""), Models: h.ModelList,
		ID: e.ID, Name: e.Name, Project: e.Project, URL: h.opt.URL, DefaultModel: h.opt.DefaultModel, TierModels: h.opt.TierModels, AgentDir: h.AgentDir(), HubHome: h.opt.Home, SignIn: h.signIn(),
		OnChange:     func(*factory.Factory) { h.notify(); h.kickHanded() },
		OnDone:       h.onDone,
		OnLinkAnswer: h.onLinkAnswer,
		OnApprove:    h.onApprove,
		OnCrewAnswer: h.onCrewAnswer,
		Offered:      h.offered,
		Plan:         h.plan,
		TeamTools:    h.opt.URL != "" && len(h.opt.AgentKey) > 0,
		CanRebuild:   h.opt.SelfSource != "" && same(e.Project, h.opt.SelfSource),
		Container:    len(h.opt.Keeps) > 0, // only Docker keeps to some folders
		Env: func(m string) []string {
			var env []string
			if h.opt.URL != "" && len(h.opt.AgentKey) > 0 {
				env = append(env, "RIGROLL_URL="+h.opt.URL, "RIGROLL_TOKEN="+h.AgentToken(e.ID, m), "RIGROLL_FACTORY="+e.ID, "RIGROLL_MEMBER="+m)
			}
			if h.opt.Env != nil {
				env = append(env, h.opt.Env(e.ID, m)...)
			}
			return env
		},
		ExtraArgs: func(m string) []string {
			if h.opt.ExtraArgs == nil {
				return nil
			}
			return h.opt.ExtraArgs(e.ID, m)
		}})
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		h.broken[e.ID] = err.Error()
		return nil, err
	}
	delete(h.broken, e.ID)
	h.factories[e.ID] = f
	if h.hold {
		go func(members bool) {
			f.SetHold(true)
			if members {
				f.HoldMembers()
			}
		}(h.holdMembers)
	} else if h.drain {
		go f.SetDrain(true)
	}
	return f, nil
}

// Factory returns an open factory.
func (h *Hub) Factory(id string) *factory.Factory {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.factories[id]
}

// Entries lists the registry.
func (h *Hub) Entries() []Entry {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Entry(nil), h.reg...)
}

// Overview is everything the hub page shows.
type Overview struct {
	Factories []factory.Summary `json:"factories"`
	Templates []Template        `json:"templates"`
	Waiting   []WaitingCard     `json:"waiting"`
	Links     []Link            `json:"links"`
	Plan      plan.View         `json:"plan"`
}

// WaitingCard is one decision waiting for the owner, across factories.
type WaitingCard struct {
	Factory     string `json:"factory"`
	FactoryName string `json:"factoryName"`
	factory.Waiting
}

// Overview describes every factory.
func (h *Hub) Overview() Overview {
	h.mu.Lock()
	reg := append([]Entry(nil), h.reg...)
	fs := map[string]*factory.Factory{}
	for k, v := range h.factories {
		fs[k] = v
	}
	broken := map[string]string{}
	for k, v := range h.broken {
		broken[k] = v
	}
	h.mu.Unlock()
	o := Overview{Templates: h.templates, Factories: []factory.Summary{}, Waiting: []WaitingCard{}, Links: h.Links(), Plan: h.plan.View()}
	for _, e := range reg {
		f := fs[e.ID]
		if f == nil {
			o.Factories = append(o.Factories, factory.Summary{ID: e.ID, Name: e.Name, Project: e.Project, Status: "idle", Pill: "Cannot start",
				Activity: "This factory could not be opened: " + broken[e.ID], Error: broken[e.ID], Waiting: []factory.Waiting{}})
			continue
		}
		s := f.Summary()
		o.Factories = append(o.Factories, s)
		for _, w := range s.Waiting {
			o.Waiting = append(o.Waiting, WaitingCard{e.ID, s.Name, w})
		}
	}
	return o
}

var slugRE = regexp.MustCompile(`[^a-z0-9]+`)

// Slug turns a name into a factory id.
func Slug(name string) string {
	s := strings.Trim(slugRE.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		s = "factory"
	}
	return s
}

// CreateRequest says how to make a factory.
type CreateRequest struct {
	Name     string `json:"name"`
	Project  string `json:"project"`
	Template string `json:"template"`
	SpecDir  string `json:"specDir"`
	GitSource
	// WithoutHooks is the owner's word that SpecDir may be imported without
	// its hooks, which rig-roll does not run.
	WithoutHooks bool `json:"withoutHooks,omitempty"`
	// Provider is the maker the new team runs on (anthropic, chatgpt,
	// gemini, grok); empty takes the preselected one (latest.go).
	Provider string `json:"provider,omitempty"`
	// FitCap raises the new team's cap to what its members' highest numbers
	// need, as the builder's card says. The page's form cannot set it.
	FitCap bool `json:"-"`
	// Builtin is the built-in template SpecDir was written from, as the
	// builder's card says; no request from outside can set it.
	Builtin string `json:"-"`
	crewOf  string // the team a crew is made for (crew.go)
}

// HooksError stops an import of a folder with hooks. The same request with
// WithoutHooks goes on.
type HooksError struct {
	Dir   string
	Hooks []string // one plain sentence per hook, its file first
}

func (e *HooksError) Error() string {
	return "No team was made, because the folder " + e.Dir + " has hooks:\n" +
		strings.Join(e.Hooks, "\n") +
		"\nThe team can work without them, but then nothing does what they are there for. If that is fine, import without these hooks: with the button on the page, or with --without-hooks on the command line."
}

// Created is the answer to a create.
type Created struct {
	ID      string   `json:"id"`
	Project string   `json:"project,omitempty"`
	Dropped []string `json:"dropped,omitempty"`
	Reused  bool     `json:"reused,omitempty"`
	// Notes are what the owner should know about the new team at once.
	Notes []string `json:"notes,omitempty"`
}

// Create makes a factory on a project folder from a template or a spec
// folder in any of the dialects the importer reads, registers it and opens it.
// With a git address it clones the project folder first (clone.go).
func (h *Hub) Create(req CreateRequest) (*Created, error) {
	if strings.TrimSpace(req.Git) != "" {
		return h.createFromGit(req)
	}
	if req.GitSource != (GitSource{}) {
		return nil, errors.New("A branch, a token, a deploy key or sending merged work goes with a git address.")
	}
	h.cmu.Lock()
	defer h.cmu.Unlock()
	return h.create(req, false)
}

// create makes the factory on req.Project; cloned says rig-roll has just
// cloned that folder, so a team that cannot start is not registered. The
// caller holds h.cmu.
func (h *Hub) create(req CreateRequest, cloned bool) (_ *Created, failed error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, errors.New("Give the factory a name.")
	}
	project, isNew, err := h.Folder(req.Project)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	err = h.freeLocked(project)
	if err == nil && !cloned {
		err = h.cloningLocked(project)
	}
	h.mu.Unlock()
	if err != nil {
		return nil, err
	}
	maker, err := h.newMaker(req.Provider, project)
	if err != nil {
		return nil, err
	}
	if err := h.needsWeb(req, project); err != nil {
		return nil, err // before anything is written
	}
	// Read before the template is written into the project.
	limit, big := dailyLimits[h.ownTemplate(req, project)]
	out := &Created{Project: project}
	def := factory.DefDir(project)
	if _, err := os.Stat(filepath.Join(def, "factory.yaml")); err == nil {
		// A definition left by an earlier factory here is used as it is.
		out.Reused = true
	} else {
		src, err := h.source(req)
		if err != nil {
			return nil, err
		}
		// A definition rig-roll cannot run is refused before anything is
		// written into the project or a team is registered.
		if err := checkImport(src, req.WithoutHooks); err != nil {
			return nil, err
		}
		if isNew {
			note, undo, err := makeFolder(project)
			if err != nil {
				return nil, err
			}
			if note != "" {
				out.Notes = append(out.Notes, note)
			}
			defer func() {
				if failed != nil {
					undo()
				}
			}()
		}
		home := filepath.Dir(def)
		_, statErr := os.Stat(home)
		if err := os.MkdirAll(home, 0o755); err != nil {
			return nil, err
		}
		rep, err := importTo(src, def, req.WithoutHooks)
		if err != nil {
			if os.IsNotExist(statErr) {
				os.Remove(home) // Leave the project as it was; Remove keeps a folder that is not empty.
			}
			return nil, err
		}
		out.Dropped = rep.Dropped
		if err := factory.SaveImportReport(project, rep); err != nil {
			out.Notes = append(out.Notes, fmt.Sprintf("The import's report could not be kept, so Settings, Definition will not list what was left out: %v.", err))
		}
		if d, err := ofs.Load(def); err == nil {
			out.Notes = append(out.Notes, factory.ImportSchedules(project, d.Crons)...)
		}
	}
	h.dmu.Lock() // until it is open, so a removal meanwhile stops it too
	defer h.dmu.Unlock()
	h.mu.Lock()
	if err := h.freeLocked(project); err != nil { // again: it took a while
		h.mu.Unlock()
		return nil, err
	}
	id := Slug(name)
	for n := 2; h.taken(id); n++ {
		id = fmt.Sprintf("%s-%d", Slug(name), n)
	}
	e := Entry{ID: id, Name: name, Project: project, Created: time.Now().UTC().Format(time.RFC3339), CrewOf: req.crewOf}
	if cloned {
		e.Git, e.Branch = req.Git, req.Branch
	}
	before := slices.Clone(h.reg)
	h.orphanLocked(id)
	h.reg = append(h.reg, e)
	err = store.WriteJSON(filepath.Join(h.opt.Home, "registry.json"), h.reg)
	if err != nil {
		h.reg = before
	}
	h.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("The team was not made: registry.json could not be written: %w", err)
	}
	isNew = isNew || cloned // a team that cannot start on it is not kept
	if isNew {
		defer func() { // runs before the folder is taken away
			if failed != nil {
				if err := h.forget(id); err != nil {
					failed = fmt.Errorf("%w\nregistry.json could not be written (%v), so the team is back on rig-roll's list after a restart; remove it then on All factories.", failed, err)
				}
				h.notify()
			}
		}()
	}
	out.ID = id
	f, err := h.open(e, maker)
	if err != nil {
		if isNew {
			return nil, fmt.Errorf("The factory cannot start, so it was not made: %w", err)
		}
		h.notify()
		return out, fmt.Errorf("The factory was registered, but it cannot start: %w", err)
	}
	if big {
		if err := f.PatchConfig(factory.ConfigPatch{SpendLimit: &limit.USD}); err != nil {
			out.Notes = append(out.Notes, fmt.Sprintf("The daily limit could not be set to %s: %v. Set it in Settings, Spend.", limit.usd(), err))
		} else {
			out.Notes = append(out.Notes, fmt.Sprintf("The daily limit is %s. %s Change it in Settings, Spend.", limit.usd(), limit.Why))
		}
	}
	if req.FitCap || big {
		if note := fitCap(f); note != "" {
			out.Notes = append(out.Notes, note)
		}
	}
	if f.Config().Auto && req.crewOf == "" { // a crew's is said by MakeCrew
		out.Notes = append(out.Notes, "Auto mode is on, as the team's folder says: the team goes on without asking, except when really blocked. Switch it off with the Auto button on the team's page or in Settings, How work runs.")
	}
	h.notify()
	return out, nil
}

// source is the spec folder req's team is made from.
func (h *Hub) source(req CreateRequest) (string, error) {
	if req.SpecDir != "" {
		return CheckDir(req.SpecDir)
	}
	id := req.Template
	if id == "" {
		id = "starter"
	}
	for _, t := range h.templates {
		if t.ID == id {
			return t.dir, nil
		}
	}
	return "", fmt.Errorf("There is no template %q.", id)
}

// importTo imports src into dst and says in the owner's words why it cannot.
func importTo(src, dst string, withoutHooks bool) (*ofs.ImportReport, error) {
	do := ofs.Import
	if withoutHooks {
		do = ofs.ImportWithoutHooks
	}
	rep, err := do(src, dst)
	var inv *ofs.InvalidError
	if errors.As(err, &inv) && inv.HooksOnly() {
		stop := &HooksError{Dir: src}
		for _, p := range inv.Problems {
			stop.Hooks = append(stop.Hooks, p.File+": "+p.Message)
		}
		return nil, stop
	}
	if err != nil {
		return nil, fmt.Errorf("The factory's definition could not be made from %s: %w", src, err)
	}
	return rep, nil
}

// checkImport converts src into a scratch folder and runs the check that
// opening a team runs, so a team that could never start is not made.
func checkImport(src string, withoutHooks bool) error {
	tmp, err := os.MkdirTemp("", "rigroll-import-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dir := filepath.Join(tmp, "factory")
	if _, err := importTo(src, dir, withoutHooks); err != nil {
		return err
	}
	d, err := ofs.Load(dir)
	if err != nil {
		return fmt.Errorf("The factory's definition could not be made from %s: %w", src, err)
	}
	return factory.CheckRunnable(d)
}

// freeLocked says why no factory can be made on project now, or nil. The
// caller holds h.mu.
func (h *Hub) freeLocked(project string) error {
	for _, e := range h.reg {
		if same(e.Project, project) {
			return fmt.Errorf("The factory %q already works in %s. One folder has one factory.", e.Name, project)
		}
	}
	for p := range h.removing {
		if same(p, project) || worktree.Inside(factory.StateDir(p), project) {
			return fmt.Errorf("The factory in %s is still being removed. Try again in a moment.", p)
		}
	}
	return nil
}

func (h *Hub) taken(id string) bool {
	for _, e := range h.reg {
		if e.ID == id {
			return true
		}
	}
	return false
}

func same(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	if err1 == nil && err2 == nil {
		return ra == rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// CheckDir makes a folder path absolute (a leading ~ is the home folder)
// and checks that it is a folder.
func CheckDir(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("Name a folder.")
	}
	p, err := expandHome(p)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("There is no folder %s.", abs)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is a file, not a folder.", abs)
	}
	return abs, nil
}

// Rename changes a factory's name in the registry.
func (h *Hub) Rename(id, name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.reg {
		if h.reg[i].ID == id {
			old := h.reg[i].Name
			h.reg[i].Name = name
			err := store.WriteJSON(filepath.Join(h.opt.Home, "registry.json"), h.reg)
			if err != nil {
				h.reg[i].Name = old // as the file has it
			}
			return err
		}
	}
	return fmt.Errorf("There is no factory %q.", id)
}

// Export writes a factory's definition to dir as a spec folder. dir must
// not exist yet.
func Export(project, dir string) error {
	def, err := ofs.Load(factory.DefDir(project))
	if err != nil {
		return err
	}
	dst, err := filepath.Abs(strings.TrimSpace(dir))
	if err != nil {
		return err
	}
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("%s already exists. Name a new folder.", dst)
	}
	if _, err = ofs.Write(factory.DefDir(project), dst, def.Revision); err != nil {
		return err
	}
	if err := factory.ExportSchedules(project, dst); err != nil {
		os.RemoveAll(dst)
		return err
	}
	return nil
}

// Close stops every clone and factory, in order, and lets a removal under
// way finish.
func (h *Hub) Close() {
	if h.stopModels != nil {
		h.stopModels()
	}
	h.offered.Close()
	h.StopClones()
	h.far.done.Wait() // StopClones ended the context passing work runs in
	h.handing.Wait()
	h.clones.Wait()
	h.mu.Lock()
	fs := make([]*factory.Factory, 0, len(h.factories))
	for _, f := range h.factories {
		fs = append(fs, f)
	}
	h.mu.Unlock()
	var wg sync.WaitGroup
	for _, f := range fs {
		wg.Add(1)
		go func() { defer wg.Done(); f.Close() }()
	}
	wg.Wait()
	h.removals.Wait()
}

// --- hub events ---

func (h *Hub) notify() {
	h.smu.Lock()
	h.seq++
	for c := range h.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	h.smu.Unlock()
}

// Subscribe returns a channel signalled when anything on the hub changes.
func (h *Hub) Subscribe() (chan struct{}, func()) {
	c := make(chan struct{}, 1)
	h.smu.Lock()
	h.subs[c] = struct{}{}
	h.smu.Unlock()
	return c, func() { h.smu.Lock(); delete(h.subs, c); h.smu.Unlock() }
}

// Seq counts hub changes.
func (h *Hub) Seq() int64 {
	h.smu.Lock()
	defer h.smu.Unlock()
	return h.seq
}

// Models lists the models Pi can reach, asked once per server life unless
// refresh is set.
func (h *Hub) Models(refresh bool) (json.RawMessage, error) {
	h.mmu.Lock()
	defer h.mmu.Unlock()
	if h.models != nil && !refresh {
		return h.models, nil
	}
	p, err := pirun.Start(pirun.Config{Args: []string{"--agent-dir", h.AgentDir(), "--no-session", "--no-extensions", "--no-skills", "--no-prompt-templates", "--no-context-files", "--offline"}, Dir: h.opt.Home}, nil)
	if err != nil {
		return nil, err
	}
	defer p.Stop(5 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	resp, err := p.Call(ctx, map[string]any{"type": "get_available_models"})
	if err != nil {
		return nil, err
	}
	var d struct {
		Models json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(resp.Data, &d); err != nil {
		return nil, err
	}
	h.models = d.Models
	return d.Models, nil
}

// TemplateDir is the spec folder of a template, or "".
func (h *Hub) TemplateDir(id string) string {
	for _, t := range h.templates {
		if t.ID == id {
			return t.dir
		}
	}
	return ""
}

// DefaultModel is the model members get when nothing else is set.
func (h *Hub) DefaultModel() string { return h.opt.DefaultModel }

// Home is rig-roll's own folder, ~/.rig-roll.
func (h *Hub) Home() string { return h.opt.Home }

// Settings are the hub's own choices kept between starts.
type Settings struct {
	StrongModel string `json:"strongModel,omitempty"`
	ReviewModel string `json:"reviewModel,omitempty"`
}

// DamagedSettings is SaveTiers' error for a settings.json it cannot read. The
// file is left as it is and only the models given now are in force.
type DamagedSettings struct {
	Path string
	Err  error
}

func (e *DamagedSettings) Error() string {
	return fmt.Sprintf("%s is damaged or cannot be read (%v), so rig-roll runs without the models named in it and leaves it as it is. A --strong-model or --review-model given now counts for this run only. Mend or delete the file.", e.Path, e.Err)
}

// SaveTiers keeps the strong and review models given on the command line in
// settings.json, and returns the ones in force (given now or kept from
// before) as tier models.
func SaveTiers(strong, review string) (map[string]string, error) {
	p := filepath.Join(Home(), "settings.json")
	var s Settings
	if _, err := store.ReadJSON(p, &s); err != nil {
		return map[string]string{"strong": strong, "review": review}, &DamagedSettings{p, err}
	}
	if strong != "" || review != "" {
		if strong != "" {
			s.StrongModel = strong
		}
		if review != "" {
			s.ReviewModel = review
		}
		if err := os.MkdirAll(Home(), 0o755); err != nil {
			return nil, err
		}
		if err := store.WriteJSON(p, s); err != nil {
			return nil, err
		}
	}
	return map[string]string{"strong": s.StrongModel, "review": s.ReviewModel}, nil
}

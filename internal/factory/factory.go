// Package factory is one factory in memory: a standing team of Pi agents
// (members) on one project folder, the items they work on, everything they
// say and do, and the engine that walks a conversation through the
// factory's blueprint.
package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// Options are what a factory is opened with.
type Options struct {
	ID, Name, Project string
	DefaultModel      string            // "provider/id" for members with none stored; empty means Pi's own default
	AgentDir          string            // Pi's --agent-dir for members; empty means Pi's own
	TierModels        map[string]string // model per x-rig-roll tier, for new members
	TeamTools         bool              // load rig-roll's tools extension; Env must then give RIGROLL_URL and RIGROLL_TOKEN
	// CanRebuild gives the Lead hub_rebuild: the factory works on
	// rig-roll's own checkout, and the server can build it.
	CanRebuild bool
	OnChange   func(f *Factory)             // called when the factory's state, cards or items change
	Env        func(member string) []string // extra environment for a member's Pi
	ExtraArgs  func(member string) []string // extra flags for a member's Pi
	// OnDone is called, outside the factory's lock, when a task's run ends
	// as done with work to pass on (not when the owner said No to its merge).
	OnDone func(f *Factory, d Done)
	// OnLinkAnswer is called, outside the lock, when the owner answers a
	// card that asks whether to pass a task's result on (kind "link").
	OnLinkAnswer func(f *Factory, item string, d Decision)
}

// Done is a task that ended as done, as a link passes it on.
type Done struct {
	ID, Title   string
	Report      string // the Lead's last report, or the task's summary
	Branch      string
	MergeCommit string
	// Chain is the factories the work came through before this one.
	Chain []string
}

// Origin is where a task that came in through a link came from.
type Origin struct {
	Factory     string   `json:"factory"`
	FactoryName string   `json:"factoryName"`
	Task        string   `json:"task"`
	Chain       []string `json:"chain,omitempty"` // every factory the work passed through, the sender last
}

// Handover is what a link card keeps so the work can be sent once the owner
// says Yes, also after a restart.
type Handover struct {
	Link   string   `json:"link"`
	To     string   `json:"to"`
	ToName string   `json:"toName"`
	Title  string   `json:"title"`
	Text   string   `json:"text"`
	Chain  []string `json:"chain,omitempty"`
}

// State is state.json.
type State struct {
	Members  map[string]*MemberState `json:"members"`
	Config   Config                  `json:"config"`
	Counters map[string]int          `json:"counters"`
	Queue    []string                `json:"queue"`
	// Active are the tasks being driven now, side by side: at most one
	// per member with the implement role.
	Active []string `json:"active,omitempty"`
	// Running is the one task of an older state.json; it is read only.
	Running string             `json:"running,omitempty"`
	Spend   map[string]float64 `json:"spend"`
	// Order is the owner's own order of the members, set by drag and drop.
	Order []string `json:"order,omitempty"`
	// LeadQueue is the Lead's turns, waiting or running (leadq.go).
	LeadQueue []*LeadTurn `json:"leadQueue,omitempty"`
}

// MemberState is what is kept about one member across restarts.
type MemberState struct {
	Worker      string    `json:"worker"`
	DisplayName string    `json:"displayName"`
	Model       *ModelRef `json:"model,omitempty"`
	Thinking    string    `json:"thinking,omitempty"`
	ToolsOff    []string  `json:"toolsOff,omitempty"`
	SessionID   string    `json:"sessionId"`
	Cost        float64   `json:"cost"` // over all of the member's sessions
	// SessionCost is the cost Pi last reported for each session, so a
	// session that is used again is not counted twice.
	SessionCost map[string]float64 `json:"sessionCost,omitempty"`
	// Handover is the note the member wrote for its next fresh session; it
	// goes into the composed prompt until the next fresh start.
	Handover string `json:"handover,omitempty"`
	Fresh    int    `json:"fresh,omitempty"` // fresh starts within the current session line
	// Work is the task worktree the current session was made in, relative
	// to .rig-roll; empty for the shared worktree.
	Work string `json:"work,omitempty"`
	// Tools is every tool the member's Pi has, as rig-roll's extension
	// reported it from pi.getAllTools().
	Tools  []ToolInfo        `json:"tools,omitempty"`
	Skills map[string]string `json:"skills,omitempty"` // skill name to path, as Pi reported them
}

// ModelRef names one model.
type ModelRef struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
}

func (m *ModelRef) String() string {
	if m == nil {
		return ""
	}
	return m.Provider + "/" + m.ID
}

// Config is the factory's own settings.
type Config struct {
	// HandoverAt is how many tokens a member's context may hold before
	// rig-roll has it write a handover note and start a fresh session.
	// Nil means the default; 0 turns it off.
	HandoverAt *int `json:"handoverTokens,omitempty"`
	// Check is a command rig-roll runs itself on a conversation's branch
	// before review and before the merge card; empty means none.
	Check string `json:"check,omitempty"`
	// SpendLimit is the most the factory may spend in a day, in USD. Nil
	// means DefaultSpendLimit; 0 means no limit. Raised holds what the owner
	// added for a day at the limit's card.
	SpendLimit *float64           `json:"spendLimit,omitempty"`
	Raised     map[string]float64 `json:"raised,omitempty"`
	StoppedOn  string             `json:"stoppedOn,omitempty"` // the day the owner said No at the limit
	// NoRoute turns off the Lead's small route (8.6, team quality 2).
	NoRoute bool `json:"noRoute,omitempty"`
	// Auto is auto mode: the run does not stop for the owner at its own
	// cards, only at the ones that really need them.
	Auto bool `json:"auto,omitempty"`
}

// DefaultSpendLimit is a factory's daily spend limit unless set.
const DefaultSpendLimit = 10.0

func (c Config) spendLimit() float64 {
	if c.SpendLimit == nil {
		return DefaultSpendLimit
	}
	return *c.SpendLimit
}

// DefaultHandoverAt is the default for Config.HandoverAt: the same limit as
// the owner's auto-handover extension (mission-vuhq.38).
const DefaultHandoverAt = 175000

func (c Config) handoverAt() int {
	if c.HandoverAt == nil {
		return DefaultHandoverAt
	}
	return *c.HandoverAt
}

// Factory is one factory.
type Factory struct {
	ID, Name, Project string
	opt               Options
	dir, work         string
	git               bool

	mu      sync.Mutex
	notesMu sync.Mutex
	def     *ofs.Factory
	st      State
	members []*Member
	items   map[string]*Item
	log     eventLog
	wake    chan struct{}
	closed  chan struct{}
	// free is signalled, on mu, when a member is let go or a task stops
	// waiting: the tasks waiting for a member look again.
	free *sync.Cond
	// busy is the task each member works a stage for now; lines are the
	// tasks waiting for a member of a role, first come first served.
	busy  map[string]string
	lines map[string][]string
	// merges are the tasks in line for their merge card: one at a time.
	merges []string
	// shut is set, with mu held, once Close has written the state for the
	// last time: a member's goroutine that finishes late writes nothing.
	shut   bool
	engine sync.WaitGroup
	defErr string
	// leadWait is the answer channel of each Lead turn a run waits for;
	// leadImgs the pictures sent with a turn; leadWake starts the Lead's
	// queue (leadq.go). Guarded by mu.
	leadWait map[string]chan leadResult
	leadImgs map[string][]Image
	leadWake chan struct{}
}

// Dir is the factory's state folder, <project>/.rig-roll.
func (f *Factory) Dir() string { return f.dir }

// WorkDir is where the members work.
func (f *Factory) WorkDir() string { return f.work }

// Git reports whether the project is a git repository.
func (f *Factory) Git() bool { return f.git }

// DefDir is the factory's definition, an Open Factory Spec folder.
func DefDir(project string) string { return filepath.Join(project, ".rig-roll", "factory") }

// Open loads a factory from its project folder and starts its engine. No
// member's Pi is started until it is needed.
func Open(opt Options) (*Factory, error) {
	f := &Factory{ID: opt.ID, Name: opt.Name, Project: opt.Project, opt: opt,
		dir: filepath.Join(opt.Project, ".rig-roll"), items: map[string]*Item{},
		wake: make(chan struct{}, 1), closed: make(chan struct{}),
		busy: map[string]string{}, lines: map[string][]string{}}
	f.free = sync.NewCond(&f.mu)
	f.log.init()
	def, err := ofs.Load(DefDir(opt.Project))
	if err != nil {
		return nil, fmt.Errorf("The factory's definition in %s cannot be read:\n%w", DefDir(opt.Project), err)
	}
	if err := checkRunnable(def); err != nil {
		return nil, err
	}
	f.def = def
	f.git = worktree.IsRepo(opt.Project)
	f.work = opt.Project
	if f.git {
		f.work = filepath.Join(f.dir, "work")
		worktree.Exclude(opt.Project, "/.rig-roll/")
		if err := worktree.Ensure(opt.Project, f.work); err != nil {
			return nil, err
		}
	}
	if _, err := store.ReadJSON(filepath.Join(f.dir, "state.json"), &f.st); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", filepath.Join(f.dir, "state.json"), err)
	}
	if f.st.Members == nil {
		f.st.Members = map[string]*MemberState{}
	}
	if f.st.Counters == nil {
		f.st.Counters = map[string]int{}
	}
	if f.st.Spend == nil {
		f.st.Spend = map[string]float64{}
	}
	f.startLead()
	f.buildMembers()
	if err := f.loadItems(); err != nil {
		return nil, err
	}
	f.loadEvents()
	f.tidyWork()
	f.resumeRuns()
	f.dropOrphanTurns()
	f.saveState()
	f.engine.Add(2)
	go f.loop()
	go f.leadLoop()
	return f, nil
}

// checkRunnable refuses what the engine cannot run, in plain words.
func checkRunnable(def *ofs.Factory) error {
	if def.Blueprint == nil || def.Blueprint.Root == nil || len(def.Blueprint.Root.Start) == 0 {
		return errors.New("The factory has no blueprint with a start, so rig-roll does not know who goes first.")
	}
	for _, s := range def.Blueprint.Root.Stages {
		if s.Nested != nil {
			return fmt.Errorf("The stage %q has stages inside it. rig-roll cannot run nested stages; flatten them into one list.", s.Name)
		}
		if def.Workers[s.Worker] == nil {
			return fmt.Errorf("The stage %q names the worker %q, and the factory has no such worker.", s.Name, s.Worker)
		}
	}
	return nil
}

// buildMembers lines the members up: the foreman first, then in the order
// the owner put them (if they did), then in the order the blueprint uses
// them, then the rest by name.
func (f *Factory) buildMembers() {
	var order []string
	seen := map[string]bool{}
	add := func(n string) {
		if n != "" && !seen[n] && f.def.Workers[n] != nil {
			seen[n] = true
			order = append(order, n)
		}
	}
	add(f.def.Foreman)
	for _, n := range f.st.Order {
		add(n)
	}
	if f.def.Blueprint != nil {
		for _, s := range f.def.Blueprint.Root.Stages {
			add(s.Worker)
		}
	}
	var rest []string
	for n := range f.def.Workers {
		if !seen[n] {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	for _, n := range rest {
		add(n)
	}
	old := map[string]*Member{}
	for _, m := range f.members {
		old[m.Name] = m
	}
	f.members = nil
	for i, n := range order {
		ms := f.st.Members[n]
		if ms == nil {
			ms = &MemberState{Worker: n}
			f.st.Members[n] = ms
		}
		if ms.SessionID == "" {
			ms.SessionID = f.ID + "-" + n
		}
		if ms.Model == nil {
			model := f.opt.DefaultModel
			if t := f.opt.TierModels[extOf(f.def.Workers[n]).Tier]; t != "" {
				model = t
			}
			if p, id, ok := strings.Cut(model, "/"); ok {
				ms.Model = &ModelRef{p, id}
			}
		}
		m := old[n]
		if m == nil {
			m = &Member{f: f, Name: n, status: "idle", idle: closedChan()}
		}
		m.Index = i
		m.Role = f.def.Workers[n].Role
		f.members = append(f.members, m)
	}
}

func closedChan() chan struct{} { c := make(chan struct{}); close(c); return c }

// Member returns the member with this name.
func (f *Factory) Member(name string) *Member {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.member(name)
}

func (f *Factory) member(name string) *Member {
	for _, m := range f.members {
		if m.Name == name {
			return m
		}
	}
	return nil
}

// Lead is the member who leads: the factory's foreman.
func (f *Factory) Lead() string { return f.def.Foreman }

func (f *Factory) saveState() {
	if f.shut {
		return
	}
	if err := store.WriteJSON(filepath.Join(f.dir, "state.json"), f.st); err != nil {
		f.log.add(Event{Kind: "error", Text: "State could not be saved: " + err.Error()})
	}
}

// SaveState writes state.json now.
func (f *Factory) SaveState() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveState()
}

func (f *Factory) changed() {
	if f.opt.OnChange != nil {
		go f.opt.OnChange(f)
	}
}

func (f *Factory) nextID(prefix string) string {
	f.st.Counters[prefix]++
	return fmt.Sprintf("%s-%d", prefix, f.st.Counters[prefix])
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func today() string { return time.Now().Format("2006-01-02") }

// Close stops the engine and every member, in order.
func (f *Factory) Close() {
	select {
	case <-f.closed:
		return
	default:
	}
	close(f.closed)
	f.mu.Lock()
	f.free.Broadcast()
	ms := append([]*Member(nil), f.members...)
	f.mu.Unlock()
	var wg sync.WaitGroup
	for _, m := range ms {
		wg.Add(1)
		go func() { defer wg.Done(); m.shutdown() }()
	}
	wg.Wait()
	f.engine.Wait()
	f.mu.Lock()
	f.saveState()
	f.shut = true
	f.mu.Unlock()
}

// Reload reads the factory's definition again after a settings edit.
func (f *Factory) Reload() error {
	def, err := ofs.Load(DefDir(f.Project))
	if err != nil {
		return err
	}
	if err := checkRunnable(def); err != nil {
		return err
	}
	f.mu.Lock()
	f.def = def
	f.buildMembers()
	for _, m := range f.members {
		m.mu.Lock()
		m.needRestart = true
		m.mu.Unlock()
	}
	f.saveState()
	f.mu.Unlock()
	f.changed()
	return nil
}

// Def is the factory's definition.
func (f *Factory) Def() *ofs.Factory {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.def
}

// --- events ---

// Event is one thing the page shows, in order.
type Event struct {
	Seq    int64        `json:"seq"`
	Kind   string       `json:"kind"`           // delta text tool tool_end you error note item member msg file
	From   string       `json:"from,omitempty"` // msg: the member who sent it
	Member string       `json:"member,omitempty"`
	Text   string       `json:"text,omitempty"`
	Tool   string       `json:"tool,omitempty"`
	ID     string       `json:"id,omitempty"`
	Raw    string       `json:"raw,omitempty"`
	Bad    bool         `json:"bad,omitempty"`
	About  string       `json:"about,omitempty"`
	Item   *ItemSummary `json:"item,omitempty"`
	At     string       `json:"at"`
}

// kept reports whether an event is written to the member's events file.
func (e Event) kept() bool {
	switch e.Kind {
	case "text", "tool", "tool_end", "you", "error", "note", "msg", "file":
		return e.Member != ""
	}
	return false
}

type eventLog struct {
	mu     sync.Mutex
	seq    int64
	events []Event
	subs   map[chan struct{}]struct{}
	dir    string
}

const keepEvents = 6000

func (l *eventLog) init() { l.subs = map[chan struct{}]struct{}{} }

func (l *eventLog) add(e Event) Event {
	l.mu.Lock()
	l.seq++
	e.Seq = l.seq
	if e.At == "" {
		e.At = now()
	}
	if e.Kind == "text" && e.Member != "" {
		// The finished text replaces the pieces streamed before it.
		kept := l.events[:0]
		for _, o := range l.events {
			if !(o.Kind == "delta" && o.Member == e.Member) {
				kept = append(kept, o)
			}
		}
		l.events = kept
	}
	l.events = append(l.events, e)
	if len(l.events) > keepEvents {
		l.events = append([]Event(nil), l.events[len(l.events)-keepEvents/2:]...)
	}
	for c := range l.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	dir := l.dir
	l.mu.Unlock()
	if e.kept() && dir != "" {
		store.Append(filepath.Join(dir, e.Member+".events.jsonl"), e)
	}
	return e
}

func (l *eventLog) since(seq int64) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := sort.Search(len(l.events), func(i int) bool { return l.events[i].Seq > seq })
	return append([]Event(nil), l.events[i:]...)
}

func (l *eventLog) subscribe() (chan struct{}, func()) {
	c := make(chan struct{}, 1)
	l.mu.Lock()
	l.subs[c] = struct{}{}
	l.mu.Unlock()
	return c, func() { l.mu.Lock(); delete(l.subs, c); l.mu.Unlock() }
}

// Since returns the events after seq.
func (f *Factory) Since(seq int64) []Event { return f.log.since(seq) }

// Subscribe returns a channel that is signalled when events are added.
func (f *Factory) Subscribe() (chan struct{}, func()) { return f.log.subscribe() }

func (f *Factory) emit(e Event) Event { return f.log.add(e) }

// loadEvents reads the last 2,000 events of every member so the live
// session pane has its history after a restart.
func (f *Factory) loadEvents() {
	dir := filepath.Join(f.dir, "agents")
	var all []Event
	for _, m := range f.members {
		lines, _ := store.Tail(filepath.Join(dir, m.Name+".events.jsonl"), 2000)
		for _, line := range lines {
			var e Event
			if json.Unmarshal(line, &e) == nil {
				all = append(all, e)
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].At < all[j].At })
	for _, e := range all {
		e.Seq = 0
		f.log.add(e)
	}
	f.log.mu.Lock()
	f.log.dir = dir
	f.log.mu.Unlock()
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// ConversationSession is the session id a working member uses for one
// conversation.
func (f *Factory) ConversationSession(member, conv string) string {
	return f.ID + "-" + member + "-" + conv
}

// CheckRunnable reports why rig-roll could not run a definition, or nil.
func CheckRunnable(def *ofs.Factory) error { return checkRunnable(def) }

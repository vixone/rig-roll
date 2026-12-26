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
	"reflect"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"rigroll/internal/offered"
	"rigroll/internal/ofs"
	"rigroll/internal/plan"
	"rigroll/internal/store"
	"rigroll/internal/testhub"
	"rigroll/internal/usage"
	"rigroll/internal/worktree"
)

// Options are what a factory is opened with.
type Options struct {
	ID, Name, Project string
	// URL is the running server's address, kept in the team's hub.lock.
	URL          string
	DefaultModel string            // "provider/id" for members with none stored; empty means Pi's own default
	AgentDir     string            // Pi's --agent-dir for members; empty means Pi's own
	HubHome      string            // the hub's own data folder; a test hub may never use it
	TierModels   map[string]string // model per x-rig-roll tier, for new members

	// FlagTiers are the tier models given on this start, which also count
	// for a team being made; Provider is the maker it is made on, and
	// Models the list Pi offers, kept by the server (latest.go).
	FlagTiers map[string]string
	Provider  string
	Models    func() []ModelRef

	TeamTools bool   // load rig-roll's tools extension; Env must then give RIGROLL_URL and RIGROLL_TOKEN
	SignIn    string // the command that signs Pi in, for a member with no sign-in (signin.go)
	// CanRebuild gives the Lead hub_rebuild: the factory works on
	// rig-roll's own checkout, and the server can build it.
	CanRebuild bool
	Container  bool                         // rig-roll runs in Docker; members are told what that means
	OnChange   func(f *Factory)             // called when the factory's state, cards or items change
	Env        func(member string) []string // extra environment for a member's Pi
	ExtraArgs  func(member string) []string // extra flags for a member's Pi
	// OnDone is called, outside the factory's lock, when a task's run ends
	// as done with work to pass on (not when the owner said No to its merge).
	OnDone func(f *Factory, d Done)
	// OnLinkAnswer is called, outside the lock, when the owner answers a
	// card that asks whether to pass a task's result on (kind "link").
	OnLinkAnswer func(f *Factory, item string, d Decision)
	// OnCrewAnswer takes the answer on a copy of another team's card to
	// that team, outside the lock; lead is this team's Lead by name, or ""
	// for the owner (parentcards.go).
	OnCrewAnswer func(c CrewCard, answer, text string, confirm bool, lead string, plan ...PlanAnswer) error
	// OnApprove runs an action the Lead asked for once the owner says Yes
	// on its approve card (kind "approve"), outside the lock. It returns
	// what came of it for the card.
	OnApprove func(f *Factory, action, args string) (string, error)
	// Offered holds the packages rig-roll installed; nil means there are
	// none, and only the owner's own Pi is looked in.
	Offered *offered.Store
	// Plan keeps the owner's subscription limits, one for the hub; nil
	// means they are not kept (planlimits.go).
	Plan *plan.Store
}

// Done is a task that ended as done, as a link passes it on.
type Done struct {
	ID, Title   string
	Report      string // the Lead's last report, or the task's summary
	Branch      string
	MergeCommit string
	// Chain is the factories the work came through before this one.
	Chain []string
	// Nothing is why the Lead found nothing to do, and Origin where the task
	// came from: such work is only told to its sender (design 8.3).
	Nothing string
	Origin  *Origin
}

// Origin is where a task that came in through a link came from.
type Origin struct {
	Factory     string   `json:"factory"`
	FactoryName string   `json:"factoryName"`
	Task        string   `json:"task"`
	Chain       []string `json:"chain,omitempty"` // every factory the work passed through, the sender last
	// Project is the sender's project folder, read only for this team.
	Project string `json:"project,omitempty"`
	// Key names work from another computer, so that it is taken once.
	Key string `json:"key,omitempty"`
	// Handed says the task was handed to this team (away.go): it starts
	// from Base and ends without a merge, its branch going back.
	Handed bool   `json:"handed,omitempty"`
	Base   string `json:"base,omitempty"`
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
	// Key is set for work passed between computers, which the hub keeps
	// (hub/farlinks.go); Owner, that only the owner answers its card.
	Key   string `json:"key,omitempty"`
	Owner bool   `json:"owner,omitempty"`
	// Hand is set on a card that asks before a task is handed over, and
	// names that hand-over (away.go).
	Hand string `json:"hand,omitempty"`
}

// State is state.json.
type State struct {
	// Format is the number of the saved files' format (format.go).
	Format  int                     `json:"format"`
	Members map[string]*MemberState `json:"members"`
	// Limits is the last reading of each Anthropic model's own usage
	// limit, by provider/id (fallback.go).
	Limits map[string]*LimitReading `json:"limits,omitempty"`

	// Provider is the maker the team was made on, for the members added
	// later; Refused when a provider last refused a model (latest.go).
	Provider string               `json:"provider,omitempty"`
	Refused  map[string]time.Time `json:"refused,omitempty"`

	Config   Config             `json:"config"`
	Counters map[string]int     `json:"counters"`
	Spend    map[string]float64 `json:"spend"`
	// OwnerZone is the time zone of the owner's browser, last seen
	// (schedules.go).
	OwnerZone string `json:"ownerZone,omitempty"`
	// Pause is set while the team is paused, PauseOver the line about a
	// pause that ran out until the phone has it (pause.go).
	Pause     *Pause `json:"pause,omitempty"`
	PauseOver string `json:"pauseOver,omitempty"`
	// Order is the owner's own order of the members, set by drag and drop.
	Order []string `json:"order,omitempty"`
	// Linked: work can be handed between this team and another (teamwords.go).
	Linked bool `json:"linked,omitempty"`
	// LeadQueue is the Lead's turns, waiting or running (leadq.go).
	LeadQueue []*LeadTurn `json:"leadQueue,omitempty"`
	// LeadCut are the turns the Lead was given and had not answered when
	// the hub stopped: the next turn tells the Lead not to answer them
	// there (leadq.go).
	LeadCut []LeadCut `json:"leadCut,omitempty"`
	// OutsideTaken are the messages from outside the page the Lead was
	// given, OutsideReplies its answers not sent back yet (outside.go).
	OutsideTaken   []string       `json:"outsideTaken,omitempty"`
	OutsideReplies []OutsideReply `json:"outsideReplies,omitempty"`
	// PhoneFiles are the files the Lead showed that wait to go to the
	// owner's phone (phonefiles.go).
	PhoneFiles []PhoneFile `json:"phoneFiles,omitempty"`
	// Sessions are the session lines of roles and tasks, by their root id
	// (roles.go).
	Sessions map[string]*SessionState `json:"sessions,omitempty"`
	// Folds are the near-copies (Builder2) the owner was asked about once,
	// with the answer: asked, yes or no (fold.go).
	Folds map[string]string `json:"folds,omitempty"`
	// Pins are the roles' counts set by hand, by role (scaling.go).
	Pins map[string]*Pin `json:"pins,omitempty"`
	// ScaleLog is the Scaling list, the last 200 lines; ScaleSeq numbers
	// its lines, and ScaleTold is the last one the Lead was told of.
	ScaleLog  []ScaleEntry `json:"scaleLog,omitempty"`
	ScaleSeq  int          `json:"scaleSeq,omitempty"`
	ScaleTold int          `json:"scaleTold,omitempty"`
	// NotesTold are lines about the Lead's notes that ended, told at the
	// start of its next turn (memory.go).
	NotesTold []string `json:"notesTold,omitempty"`
	// NotesSince is since when they wait for a turn, LookAt when the last
	// weekly look was done (stale.go).
	NotesSince string `json:"notesSince,omitempty"`
	LookAt     string `json:"lookAt,omitempty"`
	// HeldNotes are lines for the Lead that wait for its next turn
	// (heldnotes.go).
	HeldNotes []HeldNote `json:"heldNotes,omitempty"`
	// Long is what the looks at a task that takes long go by, by task
	// (longwatch.go).
	Long map[string]*LongWatch `json:"long,omitempty"`
	// Told are the cards waiting on the owner that the Lead was told of,
	// by card id (stuck.go, leadCardsLine).
	Told map[string]bool `json:"told,omitempty"`
	// Clashes are the pairs of open tasks the Lead was told change the
	// same files, by "T-1 T-2" (older first), with the files told (clash.go).
	Clashes map[string][]string `json:"clashes,omitempty"`
	// Damaged are the files in items/damaged/ the owner was told of on a
	// card (damaged.go).
	Damaged []string `json:"damaged,omitempty"`
	// FlakyTold are the tests the Lead was told fail by luck (flaky.go).
	FlakyTold map[string]bool `json:"flakyTold,omitempty"`
	// Send is "Send merged work to" while it is on (send.go).
	Send *Send `json:"send,omitempty"`
	// SwitchesInFolder: the small route and auto mode are read from the
	// folder. A state.json without it is from before they moved there, and
	// its own values are written to the folder once (folderSwitches).
	SwitchesInFolder bool `json:"switchesInFolder,omitempty"`
	// AddedSkills are the skills the owner added from the internet, with the
	// roles that have each (skills.go).
	AddedSkills []*AddedSkill `json:"addedSkills,omitempty"`
	// Retro is what is kept between the Lead's retros (retro.go).
	Retro *Retro `json:"retro,omitempty"`
	// MergedOld are the archived tasks that were merged, which the retro's
	// count still counts without reading the archive (archive.go).
	MergedOld []string `json:"mergedOld,omitempty"`
	// WorkOld are the archived work items with a task's kind of id, from
	// before tasks: they are not counted as done tasks.
	WorkOld []string `json:"workOld,omitempty"`
	// Tidy is what is kept between sweeps (tidy.go).
	Tidy *TidyState `json:"tidy,omitempty"`
	// LinkedFolders are the project folders of the teams that passed work
	// here: this team reads them and does not change them (guard.go).
	LinkedFolders []string `json:"linkedFolders,omitempty"`
	// Received are the keys of work and notes taken from another computer,
	// with the item each went to (passed.go).
	Received map[string]string `json:"received,omitempty"`
	// Parents are the teams that can answer this one's cards
	// (parentcards.go).
	Parents *Parents `json:"parents,omitempty"`
	// Held stops all work (hold.go); MovedFrom is the project folder a
	// restored team was saved in.
	Held      bool   `json:"held,omitempty"`
	MovedFrom string `json:"movedFrom,omitempty"`
}

// MemberState is what is kept about one role across restarts, for all its
// copies.
type MemberState struct {
	Worker      string    `json:"worker"`
	DisplayName string    `json:"displayName"`
	Model       *ModelRef `json:"model,omitempty"`

	// Line is the line of models the seat follows (opus), or "" for the one
	// model in Model; Pick counts the owner's choices (latest.go).
	Line string `json:"line,omitempty"`
	Pick int    `json:"pick,omitempty"`

	// ChatCopy is the number of the copy last on the role's own chat; 0 is 1.
	ChatCopy int `json:"chatCopy,omitempty"`

	Thinking string `json:"thinking,omitempty"`
	// HandoverAt is how many tokens the context of the role's copies may
	// hold before rig-roll has them write a handover note and start a fresh
	// session. Nil means the default; 0 turns it off.
	HandoverAt *int     `json:"handoverTokens,omitempty"`
	ToolsOff   []string `json:"toolsOff,omitempty"`
	// Extensions are the owner's own Pi extensions switched on for the role,
	// ExtTools the tools each brought at the last start and ExtFault what is
	// wrong with one, by id (ownext.go).
	Extensions []string            `json:"extensions,omitempty"`
	ExtTools   map[string][]string `json:"extTools,omitempty"`
	ExtFault   map[string]string   `json:"extFault,omitempty"`
	// SessionID, Handover, Fresh and Work are from older state.json files,
	// read once and moved to State.Sessions.
	SessionID string  `json:"sessionId,omitempty"`
	Cost      float64 `json:"cost"` // over all of the role's sessions
	// SessionCost is the cost Pi last reported for each session, so a
	// session that is used again is not counted twice.
	SessionCost map[string]float64 `json:"sessionCost,omitempty"`
	Handover    string             `json:"handover,omitempty"`
	Fresh       int                `json:"fresh,omitempty"`
	Work        string             `json:"work,omitempty"`
	// Tools is every tool the member's Pi has, as rig-roll's extension
	// reported it from pi.getAllTools().
	Tools []ToolInfo `json:"tools,omitempty"`
	// Skills are the skills its Pi found on this computer by itself, name to
	// path, until T-165; they stay its own and no new one is found (skills.go).
	Skills map[string]string `json:"skills,omitempty"`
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
	// OldHandoverAt is the one fresh-start number a team had for all its
	// members; Open gives it to each of them and drops it.
	OldHandoverAt *int `json:"handoverTokens,omitempty"`
	// Check is a command rig-roll runs itself on a conversation's branch
	// before review and before the merge card; empty means none.
	Check string `json:"check,omitempty"`
	// SpendLimit is the most the factory may spend in a day, in USD. Nil
	// means DefaultSpendLimit; 0 means no limit. Raised holds what the owner
	// added for a day at the limit's card.
	SpendLimit *float64           `json:"spendLimit,omitempty"`
	Raised     map[string]float64 `json:"raised,omitempty"`
	StoppedOn  string             `json:"stoppedOn,omitempty"` // the day the owner said No at the limit
	// NoRoute turns off the Lead's small route (8.6, team quality 2). It is
	// a copy of x-rig-roll.smallRoute in factory.yaml, the one stored value.
	NoRoute bool `json:"-"`
	// NoScale switches scaling off for the whole team: every role stays at
	// its lowest (or its pin); a copy that ends is still replaced.
	NoScale bool `json:"noScale,omitempty"`
	// Auto is auto mode: the run does not stop for the owner at its own
	// cards, only at the ones that really need them. It is a copy of
	// x-rig-roll.auto in factory.yaml, the one stored value.
	Auto bool `json:"-"`
	// TeamCap is the most copies the team may run, the Lead included (nil
	// is DefaultTeamCap; 0 means no cap); IdleSeconds is how long a copy sits
	// idle before it is stopped; SlowAtPercent is the share of the daily
	// limit from which no copy above a role's lowest starts.
	TeamCap       *int     `json:"teamCap,omitempty"`
	IdleSeconds   *float64 `json:"idleSeconds,omitempty"`
	SlowAtPercent *int     `json:"slowAtPercent,omitempty"`
	// LeadFree lists the actions that need the owner's approval by
	// default which the owner lets the Lead do without asking ("The Lead
	// may do without asking" in Settings), by action name.
	LeadFree map[string]bool `json:"leadFree,omitempty"`
	// BrowserAllow are the addresses on this computer, besides the test
	// hub's, that a member's browser may open (http://localhost:3000).
	BrowserAllow []string `json:"browserAllow,omitempty"`
	// PageFiles are the files whose change changes how a page looks
	// (shots.go): nil is DefaultPageFiles, an empty list switches the
	// screenshot rule off. An entry ending in "/" is a folder.
	PageFiles *[]string `json:"pageFiles,omitempty"`
	// ModelFallbacks are the owner's rules for models with a usage limit
	// of their own (fallback.go); the spec's apply to models not named here.
	ModelFallbacks []ModelFallback `json:"modelFallbacks,omitempty"`
	// RetroEvery is how many merged tasks the Lead's retro comes after
	// (retro.go): nil is DefaultRetroEvery, 0 means only on Retro now.
	RetroEvery *int `json:"retroEvery,omitempty"`
	// TasksAtOnce is the owner's limit on tasks started at once (slots,
	// side.go): nil means rig-roll counts it from the members' highest.
	TasksAtOnce *int `json:"tasksAtOnce,omitempty"`
}

// DefaultSpendLimit is a factory's daily spend limit unless set.
const DefaultSpendLimit = 10.0

func (c Config) spendLimit() float64 {
	if c.SpendLimit == nil {
		return DefaultSpendLimit
	}
	return *c.SpendLimit
}

// DefaultHandoverAt is a member's fresh-start number unless set: the same
// limit as the owner's auto-handover extension.
const DefaultHandoverAt = 175000

func (ms *MemberState) handoverAt() int {
	if ms == nil || ms.HandoverAt == nil {
		return DefaultHandoverAt
	}
	return *ms.HandoverAt
}

// spreadHandoverAt gives the team's old number to the members it had.
func (f *Factory) spreadHandoverAt() {
	old := f.st.Config.OldHandoverAt
	if old == nil {
		return
	}
	for _, ms := range f.st.Members {
		if ms.HandoverAt == nil {
			v := *old
			ms.HandoverAt = &v
		}
	}
	f.st.Config.OldHandoverAt = nil
}

// Factory is one factory.
type Factory struct {
	own ownProbes // ownext.go
	// checkMu keeps one check at a time in the shared check worktree
	// (.rig-roll/check), so a check never runs on files another check
	// checked out under it. A merge's check goes before a review's.
	checkMu checkLock
	// pieces wait to go onto their goal's branch, and piecesOn says a
	// runner takes them (goalbatch.go). Both under mu.
	pieces   []*waitingPiece
	piecesOn bool
	checks   atomic.Int32 // checks running now, for the restart's words
	// checkJobs counts checkBranch calls and shared merge checks under way,
	// the wait for checkMu included: a rebuild waits for them (selfupdate.go).
	checkJobs         atomic.Int32
	diffOf            sync.Map   // a conversation to the two commits its diff.patch is of (writeDiff)
	logMu             sync.Mutex // the decisions log: next id and append (declog.go)
	ID, Name, Project string
	opt               Options
	creating          bool     // the team is being made, while Open runs
	lock              *hubLock // the folder's hub.lock (lock.go)
	dir, work         string
	git               bool
	checkout          checkoutWatch // checkout.go
	leftOut           []string      // what the import left out, read once at Open (importreport.go)
	usage             usage.Index   // the session files' figures (usage.go)
	usageOnce         sync.Once
	removed           map[string]removedSkill // what Remove took, for Undo (skills.go)

	// yamlMu keeps two edits of the definition (factory.yaml, a worker.md)
	// from overwriting each other; it is taken before mu.
	yamlMu  sync.Mutex
	mu      sync.Mutex
	notesMu sync.Mutex
	// retroMu keeps two retros from being asked for at once; it is taken
	// before mu.
	retroMu sync.Mutex
	// passMu takes passed work once (passed.go); it is taken before mu.
	passMu sync.Mutex
	// steerMu keeps steered messages in order (teamwords.go); before mu.
	steerMu sync.Mutex
	// tidyMu keeps one sweep at a time; it is taken before mu.
	tidyMu sync.Mutex
	// tidyFailed is what the last try to remove a thing said, by its name;
	// tidyQuiet, in a test that moves the tasks itself, starts no sweep.
	// Guarded by mu.
	tidyFailed map[string]string
	// arch are the archived items read so far, in short, and archN how many
	// tasks and conversations the archive holds (archive.go).
	arch      map[string]*Item
	archN     int
	tidyQuiet bool
	// leadLineKey is the line as the Lead was last told it, with the
	// session it was told in (memory.go).
	leadLineKey string
	def         *ofs.Factory
	st          State
	roles       []*Role
	members     []*Member // every copy of every role, in the roles' order
	items       map[string]*Item
	log         eventLog
	wake        chan struct{}
	closed      chan struct{}
	send        sender
	// free is signalled, on mu, when a copy is let go or a task stops
	// waiting: the tasks waiting for a copy look again.
	free *sync.Cond
	// active are the tasks being driven now, side by side, the first taken
	// first. It is never saved: after a restart nothing is driven.
	active []string
	// busy is the task each copy works a stage for now, by copy name.
	busy map[string]string
	// shut is set, with mu held, once Close has written the state for the
	// last time: a member's goroutine that finishes late writes nothing.
	shut   bool
	engine sync.WaitGroup
	// closeOnce makes every caller of Close wait for the one that closes.
	closeOnce sync.Once
	// scaleQuiet, set with mu held, makes the scaling loop skip its
	// passes; a test that drives logHolds by hand sets it.
	scaleQuiet bool
	limits     goalLimits // goals at their limits (goallimits.go)
	defErr     string
	// leadWait is the answer channel of each Lead turn a run waits for;
	// leadImgs the pictures sent with a turn; leadWake starts the Lead's
	// queue (leadq.go). Guarded by mu.
	leadWait map[string]chan leadResult
	leadImgs map[string][]Image
	leadWake chan struct{}
	// The scaling loop (scaling.go): scaleWake has it look again; holds
	// are the roles it holds back now; fails the roles' start failures;
	// lastDemand when something last waited for a role; lineAt when a
	// task's stage asked for a copy of a role (role/task, line.go); msgWait the messages waiting for a
	// free copy, by role. Guarded by mu.
	scaleWake  chan struct{}
	holds      map[string]ScaleHold
	fails      map[string]*startFail
	lastDemand map[string]time.Time
	lineAt     map[string]time.Time
	clashFiles map[string]taskFiles // the files each task changes (clashhold.go)
	msgWait    map[string]int
	// waits are the messages waiting for a free copy, by id (W-n), so the
	// owner can send one to a busy copy at once (SendNow). Guarded by mu.
	waits   map[string]*waitMsg
	waitSeq int
	// lastQueue is the line as the page was last told it, so each task
	// whose place changes gets a new "In line N" tag. Guarded by mu.
	lastQueue []string
	// backlogAgain is when the Lead is asked about the Backlog again after
	// a turn that failed (backlogturn.go). Guarded by mu.
	backlogAgain time.Time
	// longAt is the last pass of watchLong. Guarded by mu.
	longAt time.Time
	// lookAgain is the same for the weekly look; lateSeen is the top bar's
	// count of tasks that waited long on the owner, as the page last had it
	// (stale.go).
	lookAgain time.Time
	lateSeen  int
	// drain is set while a rebuild waits: no new stage starts (drain.go).
	// holdShown are the holds the Scaling list says now; holdGone when
	// each went missing, so a hold that flickers between two stages writes
	// no line (scaling.go). Guarded by mu.
	drain bool
	// hold is set while a restart or a pause holds the members, and closed
	// when they go on (restarthold.go, pause.go). restarting says a restart
	// does, holdMembers that its members wait too. pausedSum is the time
	// paused before the pause that pauseMark began. Guarded by mu.
	hold        chan struct{}
	restarting  bool
	holdMembers bool
	pausedSum   time.Duration
	pauseMark   time.Time
	aside       *Member // the Lead's second session (aside.go)
	looker      *Member // the retro's look at junk code (retrolook.go)
	holdShown   map[string]ScaleHold
	holdGone    map[string]time.Time
	// tests are the members' test hubs (testtools.go).
	tests testHubs
	// design is the team's mock site and impeccable's helper (design.go).
	design designRun
	// ending are the copies whose stage a move by hand cut, by copy, until
	// their turn has ended; checkStop stops a task's running check, by
	// task; laneRefused are the engine's moves the table refused (lanes.go).
	// Guarded by mu.
	ending    map[string]string
	checkStop map[string]func()
	// reviewChecks are the checks that run beside a review, by task
	// (reviewcheck.go).
	reviewChecks map[string]*reviewCheck
	underCheck   map[string]*checkRun // by task (atwork.go)
	laneRefused  []MoveLine
	sched        scheduleFile // schedules.go, under mu
}

// holdEngine, set by a test before Open, keeps the factory's loops idle:
// the test moves the tasks itself.
var holdEngine bool

// Dir is the factory's state folder, <project>/.rig-roll.
func (f *Factory) Dir() string { return f.dir }

// WorkDir is where the members work.
func (f *Factory) WorkDir() string { return f.work }

// Git reports whether the project is a git repository.
func (f *Factory) Git() bool { return f.git }

// StateDir is where a project's factory keeps everything of its own.
func StateDir(project string) string { return filepath.Join(project, ".rig-roll") }

// DefDir is the factory's definition, an Open Factory Spec folder.
func DefDir(project string) string { return filepath.Join(project, ".rig-roll", "factory") }

// onOpen is told of each factory that opens; the tests look at them when a
// wait of theirs runs out (stood_test.go).
var onOpen = func(*Factory) {}

// Open loads a factory from its project folder and starts its engine. No
// member's Pi is started until it is needed.
func Open(opt Options) (_ *Factory, err error) {
	f := &Factory{ID: opt.ID, Name: opt.Name, Project: opt.Project, opt: opt,
		dir: filepath.Join(opt.Project, ".rig-roll"), items: map[string]*Item{},
		wake: make(chan struct{}, 1), closed: make(chan struct{}),
		busy: map[string]string{}, ending: map[string]string{}, checkStop: map[string]func(){},
		limits:    goalLimits{short: map[string]string{}},
		scaleWake: make(chan struct{}, 1), holds: map[string]ScaleHold{}, holdGone: map[string]time.Time{}, fails: map[string]*startFail{},
		lastDemand: map[string]time.Time{}, lineAt: map[string]time.Time{}, msgWait: map[string]int{}, waits: map[string]*waitMsg{}, tests: testHubs{hubs: map[string]*testhub.Hub{}, starting: map[string]bool{}}}
	f.tidyFailed, f.tidyQuiet = map[string]string{}, holdEngine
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
	repo := worktree.IsRepo(opt.Project)
	f.git = repo && !def.Report // a research team makes no branch and no merge
	// Files from a newer rig-roll: nothing is written, not even the lock.
	if _, err := readFormat(f.dir); err != nil {
		return nil, err
	}
	if f.lock, err = takeLock(f.dir, opt.URL); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			f.lock.release(f.dir)
		}
	}()
	if err := (&upgrade{dir: f.dir, def: def, git: f.git}).run(); err != nil {
		return nil, err
	}
	moved := false
	for name := range def.Workers {
		ok, err := f.moveRules(name)
		if err != nil {
			return nil, err
		}
		moved = moved || ok
	}
	if moved {
		if def, err = ofs.Load(DefDir(opt.Project)); err != nil {
			return nil, err
		}
		f.def = def
	}
	f.leftOut = importLeftOut(f.dir)
	f.work = opt.Project
	if repo && !f.git {
		worktree.Exclude(opt.Project, "/.rig-roll/")
	}
	if f.git {
		f.work = filepath.Join(f.dir, "work")
		worktree.Exclude(opt.Project, "/.rig-roll/")
		if err := worktree.Ensure(opt.Project, f.work); err != nil {
			return nil, err
		}
	}
	old, err := store.ReadJSON(filepath.Join(f.dir, "state.json"), &f.st)
	if err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", filepath.Join(f.dir, "state.json"), err)
	}
	if err := f.folderSwitches(old); err != nil {
		return nil, err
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
	if f.st.Pause != nil {
		f.pauseMark = time.Now()
		f.openHold()
	}
	f.startLead()
	f.migrateSessions()
	if f.creating = !old; f.creating {
		f.st.Provider = opt.Provider
		f.st.Config.NoScale = !f.def.Scaling && !scaleNewTeams
	}
	f.buildRoles()
	f.creating = false
	f.spreadHandoverAt()
	f.dropOldWriting()
	if err := f.loadItems(); err != nil {
		return nil, err
	}
	f.archN = len(f.archivedIDs()) - f.archivedPieces()
	f.tidyAtOpen()
	f.seatLanes()
	f.tellGoneStages()
	f.mendRefused()
	f.loadEvents()
	f.notesMu.Lock()
	f.cleanUp() // a restart cut it
	f.notesMu.Unlock()
	if !f.st.Held {
		f.resumeRuns()
	}
	f.freshenWaits()
	f.dropOrphanTurns()
	if !f.st.Held {
		f.watchOnce()
	}
	f.offerFolds()
	f.initRetro()
	f.offerDamaged()
	f.startPlans() // one left open before auto mode was switched on
	if f.sched, _, err = readSchedules(f.dir); err != nil {
		return nil, err
	}
	f.tickSchedules() // times missed while rig-roll was off run once
	f.saveState()
	f.initSend()
	onOpen(f)
	if holdEngine || f.st.Held {
		return f, nil
	}
	f.startWork()
	return f, nil
}

// startWork starts the team's loops.
func (f *Factory) startWork() {
	f.mu.Lock()
	f.recheckAfterRestart()
	f.mu.Unlock()
	f.lookRoom()
	f.engine.Add(7)
	go f.sendLoop()
	go f.loop()
	go f.leadLoop()
	go f.asideLoop()
	go f.lookLoop()
	go f.scaleLoop()
	go f.watchLoop()
	f.wakeScale()
	f.mu.Lock()
	f.tidyDaily(true)
	f.mu.Unlock()
	f.retroDue() // the merge that made it due may have been the last thing before the stop
	f.carryAskedAtStart()
}

// folderSwitches takes the small route and auto mode from the folder. A
// team whose state.json (old) still holds them itself has them written to
// its folder first, once: they are what the team ran on until now.
func (f *Factory) folderSwitches(old bool) error {
	if old && !f.st.SwitchesInFolder {
		var was struct {
			Config struct {
				NoRoute bool `json:"noRoute"`
				Auto    bool `json:"auto"`
			} `json:"config"`
		}
		if _, err := store.ReadJSON(filepath.Join(f.dir, "state.json"), &was); err != nil {
			return err
		}
		route := !was.Config.NoRoute
		if err := ofs.SetSwitches(DefDir(f.Project), &route, &was.Config.Auto); err != nil {
			return fmt.Errorf("The team's small route and auto mode could not be moved into its factory.yaml:\n%w", err)
		}
		def, err := ofs.Load(DefDir(f.Project))
		if err != nil {
			return err
		}
		f.def = def
	}
	f.st.SwitchesInFolder = true
	f.copySwitches()
	return nil
}

// copySwitches fills the config's copies from the definition; f.mu is held.
func (f *Factory) copySwitches() {
	f.st.Config.NoRoute, f.st.Config.Auto = !f.def.SmallRoute, f.def.Auto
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

func closedChan() chan struct{} { c := make(chan struct{}); close(c); return c }

// Member returns the member with this name: a copy by its own name
// (builder-2), or a role's first copy by the role's name.
func (f *Factory) Member(name string) *Member {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.member(name)
}

func (f *Factory) member(name string) *Member {
	if r := f.role(name); r != nil {
		if len(r.copies) > 0 {
			return r.copies[0]
		}
		return f.parked(r)
	}
	return f.copyNamed(name)
}

// Lead is the member who leads: the factory's foreman.
func (f *Factory) Lead() string { return f.def.Foreman }

func (f *Factory) saveState() {
	if err := f.writeState(); err != nil {
		f.log.add(Event{Kind: "error", Text: "State could not be saved: " + err.Error()})
	}
}

func (f *Factory) writeState() error {
	if f.shut {
		return nil
	}
	f.queueMoved()
	f.st.Format = FileFormat
	return store.WriteJSON(filepath.Join(f.dir, "state.json"), f.st)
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

// Close stops the engine and every member, in order. A second caller
// waits until the first has stopped everything.
func (f *Factory) Close() { f.closeOnce.Do(f.close) }

func (f *Factory) close() {
	select {
	case <-f.closed:
		return
	default:
	}
	close(f.closed)
	f.mu.Lock()
	f.free.Broadcast()
	ms := append([]*Member(nil), f.members...)
	for _, r := range f.roles {
		if r.parked != nil {
			ms = append(ms, r.parked)
		}
	}
	f.mu.Unlock()
	var wg sync.WaitGroup
	for _, m := range ms {
		wg.Add(1)
		go func() { defer wg.Done(); m.shutdown() }()
	}
	wg.Wait()
	f.stopTestHubs()
	f.engine.Wait()
	f.mu.Lock()
	f.saveState()
	f.shut = true
	f.mu.Unlock()
	// A late event is still shown, but no longer written.
	f.log.close()
	f.lock.release(f.dir) // last: nothing is written after it
}

// Reload reads the factory's definition again after a settings edit. Every
// member's Pi starts again the next time it is idle.
func (f *Factory) Reload() error { return f.reload(true) }

// reload is Reload; without all, only the members whose own worker.md
// changed start again. A restart puts the whole prompt into a session once
// more, so an edit of one member's prompt must not cost the others that.
func (f *Factory) reload(all bool) error {
	// Read under the lock, so a switch flipped meanwhile is not undone by
	// an older reading of factory.yaml.
	f.mu.Lock()
	dropped, err := f.reloadLocked(all)
	f.mu.Unlock()
	if err != nil {
		return err
	}
	for _, m := range dropped {
		m.shutdown()
	}
	f.changed()
	return nil
}

// reloadLocked reads the definition in. Call with f.mu held; after letting
// go of it, shut the members it returns down and call changed.
func (f *Factory) reloadLocked(all bool) ([]*Member, error) {
	def, err := ofs.Load(DefDir(f.Project))
	if err == nil {
		err = checkRunnable(def)
	}
	if err != nil {
		return nil, err
	}
	old := f.def
	f.def = def
	f.copySwitches()
	dropped := f.buildRoles()
	for _, r := range f.roles {
		f.log.restore(r.Name)
	}
	for _, m := range f.members {
		if !all && reflect.DeepEqual(old.Workers[m.Name], def.Workers[m.Name]) {
			continue
		}
		m.mu.Lock()
		m.needRestart = true
		m.mu.Unlock()
	}
	f.tellGoneStages()
	f.saveState()
	f.wakeScale()
	f.startPlans()
	f.wakeEngine()
	return dropped, nil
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
	Kind   string       `json:"kind"`             // delta text tool tool_end you error note item member msg file
	From   string       `json:"from,omitempty"`   // msg: the member who sent it
	Member string       `json:"member,omitempty"` // the role
	Copy   string       `json:"copy,omitempty"`   // the copy of the role that said or did it
	Text   string       `json:"text,omitempty"`
	Tool   string       `json:"tool,omitempty"`
	ID     string       `json:"id,omitempty"`
	Raw    string       `json:"raw,omitempty"`
	Bad    bool         `json:"bad,omitempty"`
	About  string       `json:"about,omitempty"`
	Via    string       `json:"via,omitempty"`   // you: "phone" when it came from the owner's phone
	Quote  string       `json:"quote,omitempty"` // you: the message on the phone that Text answers
	Item   *ItemSummary `json:"item,omitempty"`
	List   int64        `json:"list,omitempty"` // item: its list number, one higher per item event of the team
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
	list   int64 // the last item event's list number
	events []Event
	subs   map[chan struct{}]struct{}
	dir    string

	// fileMu is held while an event is written to its member's file and
	// while a retired seat's files move. retired gives, by member, the
	// folder a retired seat's files moved to: an event that comes late (the
	// scaling loop's note, a stopped copy's last words) goes there and does
	// not make the seat's file in logs/agents/ again.
	fileMu  sync.Mutex
	retired map[string]string
	shut    bool // the factory has closed: its files are no longer written
}

// close ends the writing of events to files: a goroutine that finishes after
// Close writes nothing.
func (l *eventLog) close() {
	l.fileMu.Lock()
	l.shut = true
	l.fileMu.Unlock()
}

// retire runs move, which moves a member's files into dir, while no event is
// written, and sends the member's later events to dir.
func (l *eventLog) retire(member, dir string, move func() error) error {
	l.fileMu.Lock()
	defer l.fileMu.Unlock()
	if err := move(); err != nil {
		return err
	}
	if l.retired == nil {
		l.retired = map[string]string{}
	}
	l.retired[member] = dir
	return nil
}

// putBack runs move, which moves a retired member's files back to
// logs/agents/,
// while no event is written, and sends the member's later events there too.
// The undo it returns takes both back.
func (l *eventLog) putBack(member string, move func() (undo func() error, err error)) (func() error, error) {
	l.fileMu.Lock()
	defer l.fileMu.Unlock()
	undo, err := move()
	if err != nil {
		return nil, err
	}
	was, had := l.retired[member]
	delete(l.retired, member)
	return func() error {
		l.fileMu.Lock()
		defer l.fileMu.Unlock()
		if had {
			l.retired[member] = was
		}
		return undo()
	}, nil
}

// restore sends a member's events to its files in logs/agents/ again: the seat is
// in the team (its folder put back by hand, or its removal failed).
func (l *eventLog) restore(member string) {
	l.fileMu.Lock()
	delete(l.retired, member)
	l.fileMu.Unlock()
}

const keepEvents = 6000

func (l *eventLog) init() { l.subs = map[chan struct{}]struct{}{} }

func (l *eventLog) add(e Event) Event {
	l.mu.Lock()
	l.seq++
	e.Seq = l.seq
	if e.Kind == "item" {
		l.list++
		e.List = l.list
	}
	if e.At == "" {
		e.At = now()
	}
	if e.Kind == "text" && e.Member != "" {
		// The finished text replaces the pieces streamed before it.
		kept := l.events[:0]
		for _, o := range l.events {
			if !(o.Kind == "delta" && o.Member == e.Member && o.Copy == e.Copy) {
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
		l.fileMu.Lock()
		if to := l.retired[e.Member]; to != "" {
			dir = to
		}
		if !l.shut {
			store.Append(filepath.Join(dir, eventsName(e.Member, monthOf(e.At))), e)
		}
		l.fileMu.Unlock()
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
	dir := agentLogs(f.dir)
	var all []Event
	for _, r := range f.roles {
		for _, line := range tailEvents(dir, r.Name, 2000) {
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

// ConversationSession is the session a role uses for one conversation,
// whichever of its copies works it.
func (f *Factory) ConversationSession(role, conv string) string {
	return f.ID + "-" + role + "-" + conv
}

// CheckRunnable reports why rig-roll could not run a definition, or nil.
func CheckRunnable(def *ofs.Factory) error { return checkRunnable(def) }

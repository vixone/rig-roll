package factory

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"rigroll/internal/offered"
	"rigroll/internal/ofs"
	"rigroll/internal/pirun"
	"rigroll/internal/store"
	"rigroll/internal/usage"
)

//go:embed rigroll-tools.ts
var toolsExtension []byte

// Member is one copy of a role: one Pi process playing a worker of the
// factory's definition (roles.go).
type Member struct {
	f     *Factory
	Name  string // the role: the worker's folder name
	Copy  string // the copy's own name: builder-2, or lead for the Lead
	N     int    // the copy's number
	Kind  string // the worker's workerRole in the spec
	role  *role
	aside bool // the Lead's second session (aside.go)
	look  bool // with aside: the retro's look at junk code (retrolook.go)
	// session is the session line the copy is on (a key of State.Sessions);
	// empty for its role's own chat. Guarded by the factory's mu.
	session string
	// usedAt is when the copy was last given work or let go of it; the
	// scaling loop counts its idle time from then. Guarded by f.mu.
	usedAt time.Time
	// coming counts the messages picked for this copy and not yet with its
	// Pi (reserve.go). Guarded by f.mu.
	coming int

	askMu   sync.Mutex // the engine asks one thing at a time
	startMu sync.Mutex
	// statsMu is held for one whole usage reading, so that readings are kept
	// in the order they were asked: an older one never lands on a newer.
	statsMu sync.Mutex
	// idleMu is held while the copy starts fresh in idle time (idle.go),
	// and while an owner's message is given to it: a message that comes
	// in meanwhile waits for the new session instead of going into the
	// handover note.
	idleMu sync.Mutex

	mu          sync.Mutex
	proc        *pirun.Proc
	closing     bool
	status      string // idle | working | ended
	busy        bool
	idle        chan struct{} // closed while the member is not working
	runText     string        // the current run's hand-over: the last thing said, or said before a late message
	late        bool          // a message came in after the run had said something
	after       []string      // what was said from that message on
	userMsgs    int           // the messages given to the current run so far
	side        bool          // the run is answering a message that came in during it (a steer)
	sideText    string        // the last thing said in reply to such a message
	sideLast    bool          // the last thing said in the run was sideText
	teamLate    bool          // a linked team's words were read after the answer (teamwords.go)
	answered    bool          // the run's last message called no tool (teamwords.go)
	lastText    string        // the last thing said in the last finished run
	runErr      string        // the model error the current run's last message ended on
	lastErr     string        // the same for the last finished run
	aborted     bool
	activity    string // what the engine has it on, e.g. "Working on T-2 (build)"
	replyTo     string // a conversation the member's next answer belongs to
	replySide   bool   // replyTo came in as a steer: only the reply to it is its answer
	current     string // the conversation or item the member last worked for
	turnTask    string // the task the turn asked for is for, or "" (goallimits.go)
	needRestart bool
	unsigned    bool   // this Pi started with no sign-in (signin.go)
	dir         string // the folder its Pi runs in
	ctx         ContextUsage
	liveModel   *ModelRef
	// fellBack is the fallback model this copy's Pi was put on while its
	// own model is at its usage limit (fallback.go); nil on its own model.
	fellBack *ModelRef
	// moved is set when the turn in hand was refused its model and the copy
	// was put back on the one before; asking while askLocked waits for a
	// turn, which then asks again itself (latest.go). Guarded by mu.
	moved, asking bool
	images        bool // the model takes images
	// levels are the thinking levels the model offers, as Pi reported them;
	// empty until its Pi has started. Guarded by the factory's mu.
	levels []string
	tail   []string // the last lines Pi wrote on stderr
	// turnEnd is when its last turn ended; gone is set once the scaling
	// loop took the copy out of the team, so its Pi never starts again.
	turnEnd time.Time
	gone    bool
	// cut is set when the copy's Pi ended in the middle of a turn, until the
	// next request (askLocked).
	cut bool
	// piSess is the record of the session the Pi was started on, piID its
	// id then (startfresh.go). Guarded by mu.
	piSess *SessionState
	piID   string
	// noting is set while the copy writes a handover note (freshLocked);
	// idleNote while it starts fresh in idle time, so a rebuild waits.
	// Guarded by mu.
	noting   bool
	idleNote bool
	// The stop inside a turn (midstage.go): midOn while the turn may be
	// asked to stop, midAuto while the limit may ask, midByLimit once it did,
	// midAsked what was asked ("fresh" or "compact"), midNote once Pi gave
	// the request to the model.
	midOn, midAuto, midByLimit, midNote bool
	midAsked                            string
	// stops counts the Stops; saying is set while sayTurn follows the turn;
	// compacting while Pi summarises. Guarded by mu.
	stops              int
	saying, compacting bool
	// sending is closed once the words of whoever marked the member busy
	// are with Pi, or will not be; nil then (saymeet.go). Guarded by mu.
	sending chan struct{}
	// sendMu is held from the last look at stops until Pi has the words
	// (earlystop.go). sentStops is the count the last prompt went with,
	// opening the turns on their way; stageTask and stageGen the stage the
	// engine gave and the task's Gen then. Guarded by mu.
	sendMu             sync.Mutex
	sentStops, opening int
	// steered are the steers of this turn; ending is set once no run of it
	// would read another; resumed while words it left unread are read
	// (unread.go). Guarded by mu.
	steered         []*steeredWords
	ending, resumed bool
	leftErr         string // the failure of the turn whose unread words are read
	stageTask       string
	stageGen        int
	// calls are the tool calls the turn is in; held is set while a restart
	// holds the copy before its next one (restarthold.go). Guarded by mu.
	calls []openCall
	held  bool
	// steps are the last things it did, for the Lead's look (longwatch.go).
	steps []memberStep
	// own are the owner's extensions its Pi loads (ownext.go); shortened says
	// one of them cut a turn off with a summary rig-roll did not ask for, and
	// lastReplyTo is where the last turn's answer went. Guarded by mu.
	own         []offered.OwnExt
	shortened   bool
	lastReplyTo string
}

// ContextUsage is how full a member's context is.
type ContextUsage struct {
	Tokens  int     `json:"tokens"`
	Window  int     `json:"window"`
	Percent float64 `json:"percent"`
}

// errEnded is returned when a member's Pi exits during a request.
var errEnded = errors.New("this member's Pi ended")

var errClosed = errors.New("the factory is stopping")

func (m *Member) state() *MemberState { return m.f.st.Members[m.Name] }

// DisplayName is the name the owner gave the member, or its worker name.
func (m *Member) DisplayName() string {
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	return m.displayName()
}

// rebuilds says whether the member gets hub_rebuild: the Lead of a team on
// rig-roll's own checkout.
func (f *Factory) rebuilds(m *Member) bool {
	return f.opt.TeamTools && f.opt.CanRebuild && m.Name == f.def.Foreman
}

// memberEnv is the environment a member's Pi gets on top of rig-roll's own.
func (f *Factory) memberEnv(m *Member) []string {
	// rig-roll keeps members' sessions by id and does its own handover, so
	// an extension that replaces the session behind its back is turned off.
	env := []string{"PI_AUTO_HANDOVER_ENABLED=0", "RIGROLL_ROLE=" + m.Name, m.compactEnv()}
	if f.opt.Env != nil {
		// The copy's own name: its tools act as that copy, of its role.
		env = append(env, f.opt.Env(m.Copy)...)
	}
	env = append(env, f.junkEnv()...)
	if m.Name == f.def.Foreman {
		// The extension registers the Lead's own tools for the Lead alone.
		env = append(env, "RIGROLL_LEAD=1")
		env = append(env, f.goalEnv()...)
	}
	if later := f.laterTools(m); len(later) > 0 {
		// The extension registers these to load when needed (later.go).
		env = append(env, "RIGROLL_LATER="+strings.Join(later, ","))
	}
	if f.rebuilds(m) {
		// team_new goes with it, but not to an agent alone (aloneDrops).
		env = append(env, "RIGROLL_CAN_REBUILD=1", "RIGROLL_MAKES_TEAMS=1")
	}
	if f.opt.TeamTools {
		// The extension registers only the extra tools the spec asks for.
		if ex := extOf(f.def.Workers[m.Name]).extras; len(ex) > 0 {
			env = append(env, "RIGROLL_EXTRAS="+strings.Join(ex, ","))
		}
	}
	env = append(env, f.testLimitEnv()...)
	return append(env, f.reportEnv(m)...)
}

func (m *Member) displayName() string {
	if ms := m.state(); ms != nil && ms.DisplayName != "" {
		return ms.DisplayName
	}
	return title(m.Name)
}

// title capitalises a worker name for display: "code-review" is "Code review".
func title(s string) string {
	return ofs.DisplayName(s)
}

func (m *Member) idleChan() chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.idle
}

// Busy reports whether the member is working.
func (m *Member) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.busy
}

func (m *Member) setBusy(b bool) {
	m.mu.Lock()
	if b == m.busy {
		m.mu.Unlock()
		return
	}
	m.busy = b
	m.held, m.calls = false, nil
	if b {
		m.idle = make(chan struct{})
		m.status = "working"
	} else {
		close(m.idle)
		m.turnEnd = time.Now()
		if m.proc != nil {
			m.status = "idle"
		}
	}
	m.mu.Unlock()
	m.f.emitMember(m)
	if !b {
		m.f.turnEnded(m)
		m.f.wakeScale()
	}
}

// ensure makes sure the member's Pi is running, starting it or restarting it
// for a changed prompt or tool switch when it is idle.
func (m *Member) ensure() error {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	if m.f.isClosed() {
		return errClosed
	}
	m.mu.Lock()
	p, restart, busy, gone := m.proc, m.needRestart || m.unsigned, m.busy, m.gone
	m.mu.Unlock()
	if gone {
		return fmt.Errorf("%s has stopped.", m.Copy)
	}
	if m.f.Held() {
		return m.f.errHeld()
	}
	if p != nil && !(restart && !busy) {
		return nil
	}
	if p != nil {
		m.mu.Lock()
		m.closing = true
		m.mu.Unlock()
		p.Stop(10 * time.Second)
		m.exited(p) // as in shutdown
	}
	err := m.start()
	m.f.noteStart(m, err)
	return err
}

func (m *Member) start() error { return m.startWith(true) }

// startWith starts the member's Pi, with the owner's extensions that are on
// for it unless own is false.
func (m *Member) startWith(own bool) error {
	f := m.f
	m.takeLatest()
	f.mu.Lock()
	dir, err := f.memberDir(m)
	if err != nil {
		f.mu.Unlock()
		return err
	}
	prompt := f.composePrompt(m, dir)
	ms := *m.state()
	ms.Model = f.seatModelLocked(m)
	toolsOff, skillArgs := f.toolsOff(m.Name), f.skillArgs(m.Name, dir)
	lookSkill := ""
	if m.look {
		lookSkill = f.lookSkill()
	}
	drops := f.droppedAlone()
	sess := m.sess()
	sessionID := sess.ID
	var scratch string
	if f.opt.TeamTools && slices.Contains(extOf(f.def.Workers[m.Name]).extras, "shell") {
		scratch = f.scratchOf(m)
	}
	run := filepath.Join(f.dir, "run")
	promptFile := filepath.Join(run, m.Copy+".prompt.md")
	args := []string{"--session-id", sessionID, "--session-dir", filepath.Join(f.dir, "sessions"), "--append-system-prompt", promptFile}
	if f.opt.AgentDir != "" {
		args = append([]string{"--agent-dir", f.opt.AgentDir}, args...)
	}
	if ms.Model != nil {
		args = append(args, "--model", ms.Model.String())
	}
	if ms.Thinking != "" {
		args = append(args, "--thinking", ms.Thinking)
	}
	// A package switched off takes its extension and all its tools with it.
	pkgOff := packagesOff(toolsOff)
	gone := extraToolNames(pkgOff)
	var tools []string
	for _, t := range toolsOff {
		if !strings.HasPrefix(t, "skill:") && !strings.HasPrefix(t, "extra:") {
			tools = append(tools, t)
		}
	}
	for _, t := range gone {
		if !slices.Contains(tools, t) {
			tools = append(tools, t)
		}
	}
	webExt := ""
	if !slices.Contains(pkgOff, "web") {
		webExt = f.webExtension(m)
	}
	if m.aside {
		skillArgs, webExt = []string{"--no-skills"}, ""
		may := f.asideTools(extOf(f.def.Workers[m.Name]).tools)
		if m.look {
			// It reads the code and the log, and writes nothing.
			may = slices.DeleteFunc(may, func(t string) bool { return t != "log_search" && !slices.Contains(ReadOnlyTools, t) })
			if lookSkill != "" {
				skillArgs = append(skillArgs, "--skill", lookSkill)
			}
		}
		args = append(args, "--tools", strings.Join(may, ","))
	} else if allow := extOf(f.def.Workers[m.Name]).tools; allow != nil {
		// The worker's own allowlist, with rig-roll's team tools.
		if f.opt.TeamTools {
			allow = append(append([]string(nil), allow...), teamToolNames...)
			allow = append(allow, f.junkTools()...)
			if m.Name == f.def.Foreman {
				allow = append(allow, leadToolNames...)
				if f.def.Goals {
					allow = append(allow, goalToolNames...)
				}
			}
			if f.rebuilds(m) {
				allow = append(allow, "hub_rebuild", "team_new")
			}
			for _, t := range extraToolNames(extOf(f.def.Workers[m.Name]).extras) {
				if slices.Contains(gone, t) || slices.Contains(webToolNames, t) && webExt == "" {
					continue // switched off or not installed: no names for tools no one registers
				}
				allow = append(allow, t)
			}
			if len(f.laterTools(m)) > 0 {
				allow = append(allow, "tool_search") // Pi has it off until named
			}
		}
		if drops != nil {
			allow = slices.DeleteFunc(slices.Clone(allow), func(t string) bool { return slices.Contains(drops, t) })
		}
		args = append(args, "--tools", strings.Join(allow, ","))
	}
	if len(tools) > 0 {
		args = append(args, "--exclude-tools", strings.Join(tools, ","))
	}
	args = append(args, skillArgs...)
	if webExt != "" {
		// The owner's pi-web-access: Pi loads the extensions its package.json names.
		args = append(args, "-e", webExt)
	}
	ext := filepath.Join(run, "rigroll-tools.ts")
	if f.opt.TeamTools {
		args = append(args, "-e", ext)
	}
	env := f.memberEnv(m)
	// The definition is read above, under the lock: reloadLocked replaces it.
	f.mu.Unlock()
	if scratch != "" {
		// The shell's clones and downloads land here, outside every checkout.
		if err := os.MkdirAll(scratch, 0o755); err != nil {
			return err
		}
	}
	agents := agentLogs(f.dir)
	for _, d := range []string{run, agents, filepath.Join(f.dir, "sessions")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if err := f.writeBuiltinSkills(); err != nil {
		return err
	}
	if err := store.WriteFile(promptFile, []byte(prompt)); err != nil {
		return err
	}
	if f.opt.TeamTools {
		if err := store.WriteFile(ext, toolsExtension); err != nil {
			return err
		}
	}
	// The owner's extensions that are on for the member, last (ownext.go).
	var load ownLoad
	if own {
		load = f.loadOwn(m, dir, args, env)
		args = load.add(args)
	}
	if drops != nil {
		// The extension registers none of these.
		env = append(env, "RIGROLL_SKIP="+strings.Join(drops, ","))
	}
	raw, err := openDayFile(agents, m.Copy, ".jsonl")
	if err != nil {
		return err
	}
	errLog, err := openDayFile(agents, m.Copy, ".stderr.log")
	if err != nil {
		raw.Close()
		return err
	}
	tail := &tailWriter{w: errLog, m: m}
	p, err := pirun.Start(pirun.Config{Args: args, Dir: dir, Env: load.env(env), Stderr: tail, Raw: raw}, m.onEvent)
	if err != nil {
		raw.Close()
		errLog.Close()
		return err
	}
	m.mu.Lock()
	m.proc, m.closing, m.needRestart, m.status, m.tail, m.dir = p, false, false, "idle", nil, dir
	m.unsigned = false
	m.piSess, m.piID = sess, sessionID
	m.own, m.shortened = load.exts, false
	m.fellBack = nil // a new Pi starts on the member's own model
	if m.busy {
		m.busy = false
		close(m.idle)
	}
	m.mu.Unlock()
	go func() {
		<-p.Done()
		raw.Close()
		errLog.Close()
		m.exited(p)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if len(load.exts) > 0 {
		// Should it end over one, it is started again without them: no word of this end.
		m.mu.Lock()
		m.closing = true
		m.mu.Unlock()
	}
	if resp, err := p.Call(ctx, map[string]any{"type": "get_state"}); err == nil {
		var st struct {
			Model *struct {
				ID       string   `json:"id"`
				Provider string   `json:"provider"`
				Input    []string `json:"input"`
			} `json:"model"`
			ThinkingLevel string `json:"thinkingLevel"`
		}
		json.Unmarshal(resp.Data, &st)
		// With no sign-in Pi has no model: nothing it says of one is kept.
		unsigned := st.Model != nil && st.Model.Provider == noProvider
		if unsigned {
			st.Model, st.ThinkingLevel = nil, ""
			m.mu.Lock()
			m.unsigned = true
			m.mu.Unlock()
		}
		f.mu.Lock()
		if st.Model != nil {
			m.mu.Lock() // turns read liveModel under it
			m.liveModel = &ModelRef{st.Model.Provider, st.Model.ID}
			m.mu.Unlock()
			m.images = slices.Contains(st.Model.Input, "image")
			if m.state().Model == nil {
				m.state().Model = &ModelRef{st.Model.Provider, st.Model.ID}
			}
		}
		if m.state().Thinking == "" {
			m.state().Thinking = st.ThinkingLevel
		}
		f.saveState()
		f.mu.Unlock()
		if !unsigned {
			f.readLevels(ctx, m, p)
		}
	} else {
		if len(load.exts) > 0 {
			select {
			case <-p.Done():
				// It started in the probe and not here: go on without.
				said := m.stderrTail()
				m.exited(p)
				f.ownFailed(m, load.exts, said)
				return m.startWith(false)
			case <-time.After(time.Second):
			}
		}
		select {
		case <-p.Done():
			return fmt.Errorf("%s's Pi ended as it started. %s", m.Copy, m.stderrTail())
		default:
		}
	}
	if len(load.exts) > 0 {
		m.mu.Lock()
		m.closing = false
		m.mu.Unlock()
	}
	go m.refreshStats()
	f.emitMember(m)
	return nil
}

type tailWriter struct {
	w io.Writer
	m *Member
}

func (t *tailWriter) Write(b []byte) (int, error) {
	t.m.mu.Lock()
	for line := range strings.SplitSeq(strings.TrimRight(string(b), "\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			t.m.tail = append(t.m.tail, line)
		}
	}
	if len(t.m.tail) > 8 {
		t.m.tail = t.m.tail[len(t.m.tail)-8:]
	}
	t.m.mu.Unlock()
	return t.w.Write(b)
}

func (m *Member) stderrTail() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.tail) == 0 {
		return "It wrote nothing on stderr."
	}
	return "Its last lines on stderr:\n" + strings.Join(m.tail, "\n")
}

func (m *Member) exited(p *pirun.Proc) {
	// Read before the stage's goroutine learns of the end and may let go.
	m.f.mu.Lock()
	driven := ""
	if task := m.f.busy[m.Copy]; task != "" {
		driven = m.f.conversationSession(m.Name, task)
	}
	m.f.mu.Unlock()
	m.mu.Lock()
	if m.proc != p {
		m.mu.Unlock()
		return
	}
	closing := m.closing
	m.proc = nil
	m.turnEnd = time.Now()
	was := m.busy
	if m.busy {
		m.busy, m.cut = false, true
		close(m.idle)
	}
	if closing {
		m.status = "idle"
	} else {
		m.status = "ended"
	}
	m.mu.Unlock()
	if !closing {
		said := m.stderrTail()
		m.f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: m.f.Named("This member's Pi ended unexpectedly. The next message starts it again with the same session. ") + said})
		m.ownCrashed(said)
		if m.Name == m.f.def.Foreman && !m.aside {
			m.f.leadPiEnded()
		}
	}
	m.f.emitMember(m)
	go m.f.stopTestHub(m)
	m.f.mailPiEnded(p, !closing, driven)
	if was {
		m.f.turnEnded(m)
	}
	m.f.wakeScale()
	m.f.changed()
}

func (m *Member) shutdown() {
	// Wait for a start in progress, so its Pi is stopped too and does not
	// write after the factory has closed. ensure starts nothing once closed.
	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.mu.Lock()
	p := m.proc
	m.closing = true
	m.mu.Unlock()
	if p != nil {
		p.Stop(10 * time.Second)
		// The Pi has ended: clear it now, not only when the goroutine that
		// waits on it in start gets to it, so whoever stopped it never sees
		// it still running (exited does its work once).
		m.exited(p)
	}
}

func (m *Member) running() *pirun.Proc {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.proc
}

// lateLine stands in a hand-over between what was said before a late message
// and what came after. It must not read as a verdict line.
const lateLine = "rig-roll: a message reached this member after it had said the above. What it said after that follows. Where the two differ, what follows counts."

// onEvent turns what Pi says into page events.
func (m *Member) onEvent(e pirun.Event) {
	f := m.f
	switch e.Type {
	case "agent_start":
		m.mu.Lock()
		if !m.resumed { // else what it reads now came late in the turn
			m.userMsgs, m.side, m.sideText, m.sideLast, m.answered = 0, false, "", false, false
			m.teamLate = false
			m.leftErr, m.moved = "", false
		}
		m.ending = false
		m.mu.Unlock()
		m.setBusy(true)
	case "message_update":
		var u struct {
			E struct{ Type, Delta string } `json:"assistantMessageEvent"`
		}
		e.Decode(&u)
		if u.E.Type == "text_delta" && u.E.Delta != "" {
			f.emit(Event{Kind: "delta", Member: m.Name, Copy: m.Copy, Text: u.E.Delta, About: m.answerAbout()})
		}
	case "message_end":
		var msg struct {
			Message struct {
				Role         string
				Content      json.RawMessage
				StopReason   string `json:"stopReason"`
				ErrorMessage string `json:"errorMessage"`
				Usage        *struct {
					Total int `json:"totalTokens"`
				}
			}
		}
		e.Decode(&msg)
		if msg.Message.Role == "user" && m.teamSteered(msg.Message.Content) {
			return
		}
		if msg.Message.Role == "user" && (m.midNoteBegins(msg.Message.Content) || isCheckNote(msg.Message.Content) || m.lookInRun(msg.Message.Content)) {
			return
		}
		if msg.Message.Role == "user" {
			// The run's first message is what it was asked to do. A message
			// that comes in later (another member's message_member, the
			// owner's words) is a side message: the reply to it is not the
			// Lead's answer, which has a set form. For any other member a
			// message after it has said something is late: what it says from
			// then on is added behind the hand-over, never put in its place.
			m.mu.Lock()
			m.late = m.late || m.Name != f.def.Foreman && m.runText != ""
			m.side = m.userMsgs > 0
			m.userMsgs++
			m.mu.Unlock()
			return
		}
		if msg.Message.Role != "assistant" {
			return
		}
		m.mu.Lock()
		m.answered = msg.Message.StopReason != "toolUse"
		m.mu.Unlock()
		if u := msg.Message.Usage; u != nil && u.Total > 0 {
			m.contextNow(u.Total, msg.Message.StopReason == "toolUse")
		}
		var parts []struct{ Type, Text string }
		json.Unmarshal(msg.Message.Content, &parts)
		var said []string
		for _, p := range parts {
			if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
				said = append(said, p.Text)
			}
		}
		if text := strings.Join(said, "\n\n"); text != "" {
			m.mu.Lock()
			m.sideLast = m.side
			if m.side {
				m.sideText = text
			}
			switch {
			case m.teamLate: // it answers them, and takes no answer's place
			case m.late:
				m.after = append(m.after, text)
			case !m.side || m.Name != f.def.Foreman:
				m.runText = text
			}
			m.noteStep(memberStep{words: "said: " + ClipRunes(oneLine(text), 200)})
			m.mu.Unlock()
			f.emit(Event{Kind: "text", Member: m.Name, Copy: m.Copy, Text: text, About: m.answerAbout()})
		}
		m.mu.Lock()
		m.runErr = ""
		if msg.Message.StopReason == "error" {
			m.runErr = msg.Message.ErrorMessage
			if m.runErr == "" {
				m.runErr = "no reason was given"
			}
		}
		m.mu.Unlock()
		if msg.Message.StopReason == "error" {
			text := "The model call failed: " + msg.Message.ErrorMessage
			if e := m.signInFault(msg.Message.ErrorMessage); e != nil {
				text = e.Error()
			}
			f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: text})
			if isLimitError(msg.Message.ErrorMessage) && !f.cutByAccount(m, msg.Message.ErrorMessage) {
				f.limitHit(m)
			}
			f.modelRefused(m, msg.Message.ErrorMessage)
		}
	case "tool_execution_start":
		var t struct {
			ID   string         `json:"toolCallId"`
			Name string         `json:"toolName"`
			Args map[string]any `json:"args"`
		}
		e.Decode(&t)
		if t.Name != "message_member" {
			// Back at its own work after answering a side message: what it
			// says from now on is the run's again. What is late stays late.
			m.mu.Lock()
			m.side = false
			m.mu.Unlock()
		}
		f.noteCommand(m, t.Name, t.Args)
		m.openCall(t.ID, t.Name, t.Args)
		raw, _ := json.MarshalIndent(t.Args, "", "  ")
		if code, ok := t.Args["code"].(string); ok {
			raw = []byte(code)
		}
		f.emit(Event{Kind: "tool", Member: m.Name, Copy: m.Copy, Tool: t.Name, ID: t.ID, Text: argsSaid(t.Args), Raw: ClipRunes(string(raw), 8000)})
	case "tool_execution_end":
		var t struct {
			ID     string `json:"toolCallId"`
			Name   string `json:"toolName"`
			Result struct {
				Content           []struct{ Type, Text string }
				StructuredContent struct{ URLs []fetchedPage }
			} `json:"result"`
			IsError bool `json:"isError"`
		}
		e.Decode(&t)
		if t.Name == "fetch_content" {
			f.noteRefused(m, t.Result.StructuredContent.URLs)
		}
		var out []string
		for _, c := range t.Result.Content {
			if c.Type == "text" {
				out = append(out, c.Text)
			}
		}
		m.endCall(t.ID, strings.Contains(strings.Join(out, "\n"), endedMark))
		f.emit(Event{Kind: "tool_end", Member: m.Name, Copy: m.Copy, ID: t.ID, Bad: t.IsError, Raw: ClipRunes(strings.Join(out, "\n"), 4000)})
	case "agent_settled":
		var s struct{ Aborted bool }
		e.Decode(&s)
		m.mu.Lock()
		answered := m.runErr == ""
		m.mu.Unlock()
		if answered {
			m.onPiSession(func(s *SessionState) { s.Called = time.Now() })
		}
		if m.wordsLeft(e, s.Aborted) {
			return
		}
		m.mu.Lock()
		m.lastText, m.lastErr, m.aborted = m.runText, cmp.Or(m.leftErr, m.runErr), s.Aborted
		replyTo, text := m.replyTo, m.runText
		if n := len(m.after); n > 0 {
			// rig-roll does not judge which of the two is the hand-over.
			m.lastText = m.runText + "\n\n" + lateLine + "\n\n" + strings.Join(m.after, "\n\n")
			text = m.after[n-1]
		}
		if m.sideLast || m.replySide {
			// The owner's words came in during the run: the answer to them
			// is what was said after them, never the run's own answer.
			text = m.sideText
		}
		if (m.midNote || m.noting) && !(m.replySide && m.sideText != "") {
			// A note is no answer: the conversation is owed one still.
			text, m.replySide = "", false
		} else {
			m.replyTo, m.replySide = "", false
		}
		m.lastReplyTo = replyTo
		m.mu.Unlock()
		if replyTo != "" && text != "" {
			f.addBlock(replyTo, Block{Who: m.Name, To: "you", Text: text})
		}
		m.mu.Lock()
		noting, saying, midNote := m.noting, m.saying, m.midNote
		m.mu.Unlock()
		f.mailTurnEnded(m, s.Aborted, midNote)
		m.setBusy(false)
		m.goOnAfterRefusal(replyTo)
		if m.Name != f.def.Foreman && !noting && !saying {
			// A member's own chat starts fresh in idle time once past the
			// limit (idle.go); the Lead's queue does it after the turn's
			// answer is handed over (leadq.go). The note's own turn never
			// starts another.
			go m.idleFresh()
		} else {
			go m.refreshStats()
		}
		f.changed()
	case "extension_error":
		var x struct {
			Path  string `json:"extensionPath"`
			Error string
		}
		e.Decode(&x)
		f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: "An extension failed: " + x.Error})
		m.ownError(x.Path, x.Error)
	case "extension_ui_request":
		// Only rig-roll's own guard is heard (rigroll-tools.ts): nobody
		// reads what an extension says.
		var x struct{ Method, Message string }
		e.Decode(&x)
		if x.Method == "notify" {
			m.compactFault(x.Message)
		}
		if x.Method == "notify" && strings.HasPrefix(x.Message, "rig-roll kept ") {
			f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: f.Named(x.Message)})
		}
	case "auto_retry_start":
		var x struct {
			ErrorMessage string `json:"errorMessage"`
		}
		e.Decode(&x)
		text := "The model call failed and is being tried again: " + x.ErrorMessage
		if fault := m.signInFault(x.ErrorMessage); fault != nil {
			text = "The model call is being tried again. " + fault.Error()
		}
		f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: text})
	case "compaction_start":
		var c struct{ Reason string }
		e.Decode(&c)
		if c.Reason == "manual" {
			m.ownCompacted()
		}
		// The size is not known again until the next call.
		m.onPiSession(func(s *SessionState) { s.Tokens = 0 })
		m.mu.Lock()
		m.ctx.Tokens, m.ctx.Percent = 0, 0
		m.mu.Unlock()
		f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: "Summarising older messages to make room in the context."})
	}
}

// argsSaid is the one argument of a tool call a person wants to see.
func argsSaid(args map[string]any) string {
	for _, k := range []string{"command", "path", "file_path", "pattern", "query", "url", "code"} {
		if v, ok := args[k].(string); ok && v != "" {
			v = strings.TrimSpace(v)
			if k == "code" {
				lines := strings.SplitSeq(v, "\n")
				for l := range lines {
					if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "// @options") {
						v = t
						break
					}
				}
			}
			return ClipRunes(v, 300)
		}
	}
	if len(args) == 0 {
		return ""
	}
	b, _ := json.Marshal(args)
	return ClipRunes(string(b), 300)
}

// statsAnswered is a test seam: called with Pi's answer on the usage in hand,
// before it is kept.
var statsAnswered = func(m *Member) {}

// refreshStats asks Pi what the session has cost and how full its context
// is, and counts what is new. The member may move on to another session
// while Pi answers (a fresh start, a task's session), so the report is
// booked under the session Pi names in it, not the one the member is on.
func (m *Member) refreshStats() {
	m.statsMu.Lock()
	defer m.statsMu.Unlock()
	p := m.running()
	if p == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, err := p.Call(ctx, map[string]any{"type": "get_session_stats"})
	if err != nil {
		return
	}
	var s struct {
		SessionID    string  `json:"sessionId"`
		Cost         float64 `json:"cost"`
		ContextUsage *struct {
			Tokens        *int     `json:"tokens"`
			ContextWindow int      `json:"contextWindow"`
			Percent       *float64 `json:"percent"`
		} `json:"contextUsage"`
	}
	json.Unmarshal(resp.Data, &s)
	statsAnswered(m)
	f := m.f
	f.mu.Lock()
	ms := m.state()
	if ms.SessionCost == nil {
		ms.SessionCost = map[string]float64{}
	}
	on := m.sess().ID
	sid := s.SessionID
	if sid == "" {
		sid = on
	}
	if d := s.Cost - ms.SessionCost[sid]; d > 0 {
		f.st.Spend[today()] += d
		f.wakeScale()
		ms.Cost += d
		f.spentOn(sid, d)
		f.billGoal(m, sid, d) // goallimits.go
		// The cost goes to the task the member works for: the one task
		// running, or with several side by side, the member's own.
		var it *Item
		if len(f.active) == 1 && !m.aside {
			it = f.items[f.active[0]]
		} else if len(f.active) > 1 || m.aside {
			it = f.currentConversation(m, "")
		}
		if it != nil {
			it.Cost += d
			f.saveItem(it)
		}
		// Only ever up: two reports can be handled in the wrong order, and
		// the difference must not be counted again.
		ms.SessionCost[sid] = s.Cost
	}
	if c := s.ContextUsage; c != nil && c.Tokens != nil && sid == on {
		m.sess().Tokens = *c.Tokens
	}
	f.saveState()
	f.mu.Unlock()
	m.mu.Lock()
	if c := s.ContextUsage; c != nil && sid == on {
		m.ctx.Window = c.ContextWindow
		if c.Tokens != nil {
			m.ctx.Tokens = *c.Tokens
		}
		if c.Percent != nil {
			m.ctx.Percent = *c.Percent
		}
	}
	m.mu.Unlock()
	f.emitMember(m)
	f.changed()
}

// askWith sends the member one request from the engine and waits until it
// has finished. It returns the member's last message. stage is the task
// whose stage's turn this is, or "" (askLocked).
func (m *Member) askWith(text, stage string) (reply string, aborted bool, err error) {
	m.askMu.Lock()
	defer m.releaseAsk()
	stops := m.stopCount()
	defer m.openTurn()()
	err = m.askedFirst()
	if err == nil && stage != "" {
		err = m.freshForStage()
	} else if err == nil && m.overThreshold() {
		err = m.freshLocked("its context passed its limit")
	}
	if m.stopCount() != stops {
		return "", true, nil // stopped, not failed, also in the note
	}
	if err != nil {
		return "", false, err
	}
	m.mu.Lock()
	m.turnTask = stage // billGoal, cutByAccount (goallimits.go)
	m.mu.Unlock()
	return m.askLocked(text, nil, stage, stops)
}

// askTurn is one turn of the Lead's queue (leadq.go). A fresh start, when
// the context is too full, comes before the turn, never inside it. task is
// the task the turn is for; replyTo the task its answer is shown in; stage
// the task again when the turn works its stage, else "".
func (m *Member) askTurn(text string, images []image, replyTo, task, stage, activity string) (reply string, aborted bool, err error) {
	m.askMu.Lock()
	defer m.releaseAsk()
	stops := m.stopCount()
	defer m.openTurn()()
	// The context size as it is after the last turn, not as last read.
	m.refreshStats()
	err = m.askedFirst()
	if err == nil && m.overThreshold() {
		err = m.freshLocked("its context passed its limit")
	}
	if m.stopCount() != stops {
		return "", true, nil
	}
	if err != nil {
		return "", false, err
	}
	m.mu.Lock()
	m.replyTo, m.activity, m.turnTask = replyTo, activity, task
	if task != "" {
		m.current = task
	}
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.activity = ""; m.mu.Unlock() }()
	return m.askLocked(text, images, stage, stops)
}

// askLocked sends one prompt and waits for its answer. For a stage's turn
// (stage is its task) the prompt gets the stage's brief when the session it
// goes to does not have it: any fresh start has happened by now (asking.go).
// stops is the count of stops the turn began with: stopped since, nothing
// more of it is sent (earlystop.go).
func (m *Member) askLocked(text string, images []image, stage string, stops int) (reply string, aborted bool, err error) {
	limitRetried := false
	mids, refusals := 0, 0
	request, pictures := requestOf(text), images
	m.mu.Lock()
	outer := m.asking // a handover note asked for between two halves of a turn
	m.asking = true
	// Where this turn's answer goes, and the last run seen.
	to, last := m.replyTo, m.idle
	m.mu.Unlock()
	defer func() {
		// However the turn ends, no later turn is taken for a stage's.
		m.mu.Lock()
		m.midReset(false, false)
		m.asking = outer
		m.mu.Unlock()
	}()
	for tries := 0; ; tries++ {
		m.mu.Lock()
		waited, before := m.busy, m.stops
		m.mu.Unlock()
		toPiStep(m, "start", text)
		if err := m.ensure(); err != nil {
			return "", false, err
		}
		p := m.running()
		if p == nil {
			return "", false, errEnded
		}
		select {
		case <-m.idleChan():
		case <-p.Done():
			return "", false, errEnded
		case <-m.f.closed:
			return "", false, errClosed
		}
		m.mu.Lock()
		if waited {
			stops += m.stops - before // they ended the turn it waited for
		}
		if m.busy || m.needRestart && tries < 6 {
			// Busy again, or put on another session while it worked: look
			// again, so ensure starts it on the right one.
			m.mu.Unlock()
			continue
		}
		if m.idle != last && m.replyTo == "" {
			m.replyTo = to // a message that ran first took it
		}
		m.busy, m.idle, m.status, m.runText, m.runErr, m.aborted = true, make(chan struct{}), "working", "", "", false
		m.late, m.after = false, nil
		m.cut = false
		m.noSteers(false)
		m.midReset(!m.noting && !m.aside, mids < midStageMost)
		done := m.idle
		last = done
		sent := m.sendingLocked()
		m.mu.Unlock()
		m.pickModel(p)
		m.f.emitMember(m)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		cmd := map[string]any{"type": "prompt", "message": m.f.withBrief(m, stage, text)}
		if len(images) > 0 {
			cmd["images"] = images
		}
		var resp pirun.Response
		err := errStopped
		if !m.stageMoved(stage) {
			resp, err = m.send(ctx, p, cmd, stops)
		}
		cancel()
		if errors.Is(err, errStopped) {
			m.owedNothing()
		}
		if err != nil {
			m.setBusy(false)
		}
		sent()
		if errors.Is(err, errStopped) {
			return "", true, nil
		}
		if err != nil {
			if strings.Contains(err.Error(), "already") && tries < 3 {
				time.Sleep(500 * time.Millisecond)
				continue
			}
			return "", false, m.signInRefusal(err)
		}
		m.f.briefGiven(m, stage)
		var d struct{ Disposition string }
		json.Unmarshal(resp.Data, &d)
		if d.Disposition == "handled" {
			m.setBusy(false)
			return "", false, nil
		}
		select {
		case <-done:
		case <-p.Done():
			// Mark it ended now, so the next ask starts a new Pi.
			m.exited(p)
			return "", false, errEnded
		case <-m.f.closed:
			return "", false, errClosed
		}
		m.mu.Lock()
		if m.cut {
			// Its Pi ended in the turn: that also closes done, so the select
			// above may see either first.
			m.mu.Unlock()
			return "", false, errEnded
		}
		said, failed, aborted := m.lastText, m.lastErr, m.aborted
		midNote, kind, byLimit := m.midNote, m.midAsked, m.midByLimit
		m.midOn = false
		model := ""
		if m.liveModel != nil {
			model = " on " + m.liveModel.String()
		}
		m.mu.Unlock()
		if aborted && m.cutByExtension() {
			// The same turn goes on, without the extension (ownext.go).
			text, images = ownGoOn, nil
			continue
		}
		if failed != "" && !aborted && !limitRetried && isLimitError(failed) && !m.f.cutByAccount(m, failed) && m.onFallbackNext() {
			// The model's usage limit: the same turn goes on, on the
			// fallback (fallback.go). Pi skips the failed answer, so the
			// message is still the last one it has.
			limitRetried, text, images = true, limitGoOn, nil
			continue
		}
		if failed != "" && !aborted && refusals < len(modelLines) && m.takeMoved() {
			// The provider refused the model: the same turn goes on, on the
			// version before (latest.go).
			refusals++
			text, images = RefusedGoOn, nil
			continue
		}
		if failed != "" && !aborted {
			// A turn that ended on a failed model call is no answer, even
			// when something was said before it failed.
			if e := m.signInFault(failed); e != nil {
				return said, false, e
			}
			return said, false, fmt.Errorf("%s's model call%s failed: %s.", title(m.Name), model, strings.TrimRight(failed, "."))
		}
		if midNote && aborted {
			m.noteStopped(kind)
			return "", true, nil
		}
		if midNote {
			// What it said is its handover note or its OK, not the answer:
			// the work goes on after it (midstage.go).
			goOn, stopped, err := m.moveOn(kind, said, stops)
			if err != nil || stopped {
				m.owedNothing()
				return "", stopped, err
			}
			if byLimit {
				mids++
			}
			tries, text, images = 0, goOn+request, pictures
			continue
		}
		return said, aborted, nil
	}
}

// answerAbout is the task the Lead's words of this turn answer the owner
// in: the task thread shows them, so the Lead's own chat shows them as one
// short line only. Empty for every other member and turn.
func (m *Member) answerAbout() string {
	if m.Name != m.f.def.Foreman {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.midNote {
		return "" // its note is no answer (midstage.go)
	}
	return m.replyTo
}

// say gives the owner's words to the member: as a steer while it works, as
// a new request when it is idle. replyTo names a conversation its answer
// belongs to.
func (m *Member) say(text, replyTo string) error { return m.sayWith(text, replyTo, nil) }

// image is a picture sent to a member whose model takes images.
type image struct {
	Type     string `json:"type"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

func (m *Member) sayWith(text, replyTo string, images []image) error {
	return m.sayThen(text, replyTo, images, func() {})
}

// sayThen is sayWith that calls given once the words are with Pi, or will not
// get there.
func (m *Member) sayThen(text, replyTo string, images []image, given func()) error {
	locked := m.idleMu.TryLock()
	if locked && !m.dueBeforeSay() {
		defer given()
		defer m.idleMu.Unlock()
		err := m.sayLocked(text, replyTo, images, m.stopCount())
		if m.f.mailSaid(m, text, err) {
			return nil
		}
		return err
	}
	// The copy writes its handover note in idle time, compacts, or has to
	// first: the message waits, and is never steered into the note.
	words := "Writing its handover note first; the message follows on the fresh session."
	m.mu.Lock()
	if m.compacting {
		words = "Compacting first; the message follows."
	}
	m.mu.Unlock()
	if locked {
		words = "Making room in its context first; the message follows."
	}
	m.f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: words})
	go func() {
		defer given()
		if !locked {
			m.idleMu.Lock()
		}
		defer m.idleMu.Unlock()
		m.doBeforeSay()
		// A Stop until here ended the note, not the message behind it.
		err := m.sayLocked(text, replyTo, images, m.stopCount())
		if !m.f.mailSaid(m, text, err) && err != nil && !isSignIn(err) {
			m.f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: "The message could not be given: " + err.Error()})
		}
	}()
	return nil
}

func (m *Member) sayLocked(text, replyTo string, images []image, stops int) error {
	defer m.openTurn()()
	toPiStep(m, "start", text)
	if err := m.ensure(); err != nil {
		return err
	}
	p := m.running()
	if p == nil {
		return errEnded
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	m.mu.Lock()
	if sending := m.sending; m.busy && sending != nil {
		// Its prompt is not with Pi yet: a steer would be refused, and a
		// prompt would take its place (saymeet.go).
		m.mu.Unlock()
		sayWaits(m)
		select {
		case <-sending:
			return m.sayLocked(text, replyTo, images, stops)
		case <-m.f.closed:
			return errClosed
		}
	}
	working := m.busy
	follow := false
	if !working {
		// sayTurn follows the turn, so it can be stopped in its middle and
		// go on. While askMu is another's, it runs to its end.
		follow = !m.aside && m.askMu.TryLock()
		m.busy, m.idle, m.status, m.runText, m.runErr, m.aborted = true, make(chan struct{}), "working", "", "", false
		m.late, m.after = false, nil
		m.turnTask = "" // the owner's chat is no goal's (goallimits.go)
		m.noSteers(false)
		m.midReset(follow, follow)
		if follow {
			m.cut = false // askMu is ours: no askLocked has yet to read it
		}
		m.saying = follow
		defer m.sendingLocked()()
	}
	done := m.idle
	m.mu.Unlock()
	followed := false
	if follow {
		defer func() {
			if followed {
				return
			}
			m.mu.Lock()
			m.midReset(false, false)
			m.saying = false
			m.mu.Unlock()
			m.releaseAsk()
		}()
	}
	if !working {
		m.pickModel(p)
	}
	m.mu.Lock()
	wasTo, wasSide := m.replyTo, m.replySide
	if replyTo != "" {
		m.replyTo = replyTo
		m.replySide = working
	}
	m.mu.Unlock()
	m.f.emitMember(m)
	cmd := func(typ string) map[string]any {
		c := map[string]any{"type": typ, "message": text}
		if len(images) > 0 {
			c["images"] = images
		}
		return c
	}
	// A turn ends in Pi a moment after its last event: a steer can find the
	// turn over ("not running") and a prompt the turn still on ("already").
	// Another's turn is waited out. In the message's own, each refusal sends
	// the other kind, for a second at most.
	typ := "prompt"
	if working {
		typ = "steer"
	}
	m.f.mailHanded(m, p, text)
	var resp pirun.Response
	var err error
	for flips := 0; ; flips++ {
		resp, err = m.send(ctx, p, cmd(typ), stops)
		if err == nil || errors.Is(err, errStopped) || flips >= 100 {
			break
		}
		if working && strings.Contains(err.Error(), "not running") {
			m.mu.Lock()
			if replyTo != "" && m.replyTo == replyTo && m.replySide {
				m.replyTo, m.replySide = wasTo, wasSide // the ending turn's answer
			}
			m.mu.Unlock()
			select {
			case <-done:
			case <-p.Done():
				m.exited(p)
			case <-m.f.closed:
				return errClosed
			}
			return m.sayLocked(text, replyTo, images, stops)
		}
		if typ == "steer" && strings.Contains(err.Error(), "not running") {
			// Its turn ended just before the steer arrived: a new prompt then.
			m.mu.Lock()
			m.replySide = false
			m.mu.Unlock()
			typ = "prompt"
		} else if typ == "prompt" && strings.Contains(err.Error(), "already") {
			// It started working in the meantime: steer instead.
			typ = "steer"
		} else {
			break
		}
		if flips > 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if errors.Is(err, errStopped) {
		// Dropped, as a stop drops the queued messages.
		m.f.mailDropped(text)
		m.owedNothing()
		if !working {
			m.setBusy(false)
		}
		return nil
	}
	if err != nil {
		if typ == "prompt" || !working {
			m.setBusy(false)
		}
		return m.signInRefusal(err)
	}
	if typ == "steer" {
		return nil
	}
	var d struct{ Disposition string }
	json.Unmarshal(resp.Data, &d)
	if d.Disposition == "handled" {
		m.f.mailDropped(text)
		m.setBusy(false)
	} else if follow {
		followed = true
		go m.sayTurn(p, done, text, images, stops)
	}
	return nil
}

// stop ends the member's current turn: queued messages are dropped, then
// the run is aborted.
func (m *Member) stop() error {
	m.mu.Lock()
	m.stops++
	m.mu.Unlock()
	m.f.mailStopped(m.Copy)
	// Words on their way to Pi get there first (send).
	m.sendMu.Lock()
	defer m.sendMu.Unlock()
	p := m.running()
	if p == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p.Call(ctx, map[string]any{"type": "clear_queue"})
	_, err := p.Call(ctx, map[string]any{"type": "abort"})
	return err
}

// overThreshold reports whether the member's context is fuller than its
// role lets it get before a fresh start.
func (m *Member) overThreshold() bool {
	m.f.mu.Lock()
	at := m.state().handoverAt()
	tokens := m.sess().Tokens // kept over a restart, when no Pi has told yet
	m.f.mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.proc != nil && m.ctx.Tokens > 0 {
		tokens = m.ctx.Tokens
	}
	return at > 0 && tokens >= at
}

// useSession puts the copy on the session line with the given root id from
// its next request, in the folder work (relative to .rig-roll; empty for
// the shared worktree). The session keeps its own fresh starts and handover
// note, and stays in the folder it was made in. Another copy of the role
// that was on it lets go of it.
func (m *Member) useSession(id, work, why string) {
	f := m.f
	f.mu.Lock()
	// A copy a message is on its way to stays on that session (reserve.go).
	changed := (m.coming == 0 || m.sessKey() == id) && f.putOnSession(m, id, work)
	f.mu.Unlock()
	if changed {
		f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: why})
	}
}

// putOnSession is useSession with f.mu held; it reports whether the copy
// moved.
func (f *Factory) putOnSession(m *Member, id, work string) bool {
	s := f.st.Sessions[id]
	if s == nil {
		s = &SessionState{ID: id}
		f.st.Sessions[id] = s
	}
	moved := false
	if id != f.chatSession(m.Name) && s.Work != work {
		s.Work = work
		moved = true // its folder changed: a Pi on it starts again there
	}
	if m.sessKey() == id {
		if moved {
			m.mu.Lock()
			m.needRestart = true
			m.mu.Unlock()
		}
		return false
	}
	for _, o := range m.role.copies {
		if o != m && o.sessKey() == id {
			o.session = "-" // on a scratch session of its own until it is put on one
			o.mu.Lock()
			o.needRestart = true
			o.ctx = ContextUsage{}
			o.mu.Unlock()
		}
	}
	m.session = id
	if id == f.chatSession(m.Name) {
		f.holdChat(m)
	}
	f.saveState()
	m.mu.Lock()
	m.needRestart = true
	m.ctx = ContextUsage{}
	m.mu.Unlock()
	return true
}

// handoverPrompt asks a member for the note it starts its next session with.
const handoverPrompt = usage.HandoverOpening + ", which will not have this conversation. " +
	"Write a handover note for yourself: what you are working on, what was decided and why, the files involved " +
	"(name them, do not paste them), and what comes next. Keep it under 400 words. First save anything that should " +
	"outlive this conversation with note_add, if you have that tool. Then reply with the handover note only."

func (m *Member) freshLocked(why string) error {
	return m.freshSaying("Starting a fresh session because " + why + ". Asking for a handover note first.")
}

// freshSaying is freshLocked with its own first line in the chat.
func (m *Member) freshSaying(say string) error {
	f := m.f
	stops := m.stopCount()
	defer m.openTurn()()
	note := ""
	f.mu.Lock()
	key := m.sessKey() // the session the note is for, even if the copy moves meanwhile
	f.mu.Unlock()
	if f.kept(m) > 0 {
		// The note is asked for only of a running Pi.
		if err := m.ensure(); err != nil {
			return err
		}
	}
	if m.running() != nil {
		m.f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: say})
		m.mu.Lock()
		m.noting = true
		m.mu.Unlock()
		reply, aborted, err := m.askLocked(handoverPrompt, nil, "", stops)
		m.mu.Lock()
		m.noting = false
		m.mu.Unlock()
		if err != nil {
			return err
		}
		if aborted {
			return errors.New("The handover note was stopped, so the session was kept.")
		}
		note = strings.TrimSpace(reply)
	}
	return m.startFreshOn(key, note)
}

// startFresh puts the copy's session on a new Pi session that begins with
// note.
func (m *Member) startFresh(note string) error {
	m.f.mu.Lock()
	key := m.sessKey()
	m.f.mu.Unlock()
	return m.startFreshOn(key, note)
}

// startFreshOn is startFresh for the session with the root id key, which
// the copy may have left meanwhile.
func (m *Member) startFreshOn(key, note string) error {
	f := m.f
	f.mu.Lock()
	s := f.st.Sessions[key]
	if s == nil {
		s = m.sess()
		key = m.sessKey()
	}
	s.Fresh++
	id := fmt.Sprintf("%s.%d", key, s.Fresh)
	s.ID = id
	s.Handover = note
	s.Tokens, s.Called = 0, time.Time{}
	s.Want = nil // a fresh session is what was asked for, or more
	m.freshPinLocked(key)
	f.saveState()
	f.mu.Unlock()
	m.mu.Lock()
	m.needRestart = true
	m.ctx = ContextUsage{}
	m.mu.Unlock()
	from := f.Named("the member's prompt")
	if note != "" {
		from += " and its handover note"
	}
	f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: "Fresh session " + id + ". It starts from " + from + "."})
	f.emitMember(m)
	return m.ensure()
}

// modelName is the member's model as provider/id, as far as rig-roll knows.
func (m *Member) modelName() string {
	m.mu.Lock()
	live := m.liveModel
	m.mu.Unlock()
	if live != nil {
		return live.String()
	}
	if ms := m.f.st.Members[m.Name]; ms != nil && ms.Model != nil {
		return ms.Model.String()
	}
	return ""
}

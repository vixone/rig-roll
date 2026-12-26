package factory

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// A team is made of roles: the workers of the factory's definition. Each
// role runs as one or more copies, named after it (builder-1, builder-2;
// the Lead's one copy keeps the plain name lead). The role owns its prompt,
// model, notes, cost and the owner's direct chat; a task owns its sessions
// (<factory>-<role>-<task>), which any copy of the role can pick up; a copy
// holds only its Pi process and the session it is on now.
//
// A new role starts with its lowest number of copies; after that the
// scaling loop (scale.go, scaling.go) alone starts and stops copies. A
// copy's Pi starts the first time it is needed.

// Role is one worker of the team and its copies.
type Role struct {
	Name    string // the worker's folder name
	Kind    string // the worker's workerRole in the spec (implement, review, ...)
	Index   int
	Lowest  int
	Highest int
	copies  []*Member // by number
	// parked stands in for the role while it has no copy (lowest 0): for
	// its chat, notes and settings. The next copy started takes it over.
	parked *Member
}

// SessionState is what is kept about one session line across restarts:
// <factory>-<role> for a role's own chat, <factory>-<role>-<task> for a
// task's. A fresh start moves the line on to <root>.<n>.
type SessionState struct {
	ID       string `json:"id"`                 // the session in use now: the root, or root.<n> after fresh starts
	Fresh    int    `json:"fresh,omitempty"`    // fresh starts within this line
	Handover string `json:"handover,omitempty"` // the note the next fresh session starts with
	// Work is the task worktree the session was made in, relative to
	// .rig-roll; empty for the shared worktree.
	Work string `json:"work,omitempty"`
	// Tokens is the context size last reported, and Called when the model
	// was last called: what a stage starts on (startfresh.go).
	Tokens int       `json:"tokens,omitempty"`
	Called time.Time `json:"called,omitzero"`
	// Want is a fresh start or a compaction asked for and still to come
	// (asked.go).
	Want *Want `json:"want,omitempty"`
	// Model is the version this session took for a seat on a line, as of the
	// owner's choice Pick (latest.go).
	Model *ModelRef `json:"model,omitempty"`
	Pick  int       `json:"pick,omitempty"`
}

// copyName is the name of copy n of a role: builder-2. The Lead's copy has
// the role's own name.
func (f *Factory) copyName(role string, n int) string {
	if role == f.def.Foreman {
		return role
	}
	return fmt.Sprintf("%s-%d", role, n)
}

// splitCopy cuts a copy name into its role and number.
func splitCopy(name string) (string, int, bool) {
	i := strings.LastIndex(name, "-")
	if i <= 0 {
		return "", 0, false
	}
	n, err := strconv.Atoi(name[i+1:])
	if err != nil || n < 1 {
		return "", 0, false
	}
	return name[:i], n, true
}

// buildRoles lines the roles up (the foreman first, then in the order the
// owner put them, then as the blueprint uses them, then the rest by name)
// and gives each its copies. It returns the copies that are no longer
// part of the team, for the caller to stop outside the lock. Call with f.mu
// held.
func (f *Factory) buildRoles() []*Member {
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
	old := map[string]*Role{}
	for _, r := range f.roles {
		old[r.Name] = r
	}
	var dropped []*Member
	f.roles, f.members = nil, nil
	for i, n := range order {
		w := f.def.Workers[n]
		ms := f.st.Members[n]
		if ms == nil {
			ms = &MemberState{Worker: n}
			f.st.Members[n] = ms
		}
		if ms.Model != nil && ms.Model.Provider == noProvider {
			ms.Model, ms.Thinking = nil, "" // saved with no sign-in (signin.go)
		}
		if ms.Model == nil {
			model, line := f.opt.seatStart(f.def, n, f.creating, f.st.Provider, f.models)
			if p, id, ok := strings.Cut(model, "/"); ok {
				ms.Model, ms.Line = &ModelRef{p, id}, line
			}
		}
		r := old[n]
		delete(old, n)
		fresh := r == nil
		if fresh {
			r = &Role{Name: n}
		}
		r.Kind, r.Index, r.Lowest, r.Highest = w.Role, i, w.Lowest, w.Highest
		if n == f.def.Foreman || r.Highest < 1 {
			r.Lowest, r.Highest = 1, 1
		}
		if fresh || n == f.def.Foreman {
			// A new role starts at its lowest, the Lead always at one; from
			// then on only the scaling loop starts or stops a copy.
			for len(r.copies) < r.Lowest {
				f.addCopy(r)
			}
		}
		for _, m := range r.copies {
			m.Kind, m.Index = r.Kind, i
		}
		if r.parked != nil {
			r.parked.Kind, r.parked.Index = r.Kind, i
		}
		f.roles = append(f.roles, r)
		f.members = append(f.members, r.copies...)
	}
	f.members = append(f.members, f.seatAside()...)
	for _, r := range old {
		dropped = append(dropped, r.copies...)
		if r.parked != nil {
			dropped = append(dropped, r.parked)
		}
	}
	return dropped
}

// parked is the stand-in of a role with no copy. Call with f.mu held.
func (f *Factory) parked(r *Role) *Member {
	if r.parked == nil {
		r.parked = &Member{f: f, Name: r.Name, Copy: f.copyName(r.Name, 1), N: 1, role: r, Kind: r.Kind, Index: r.Index, status: "idle", idle: closedChan()}
	}
	return r.parked
}

// addCopy starts a new copy of a role under the lowest free number. Its Pi
// starts when it is first needed. Call with f.mu held.
func (f *Factory) addCopy(r *Role) *Member {
	n := 1
	for {
		taken := false
		for _, c := range r.copies {
			if c.N == n {
				taken = true
			}
		}
		if !taken {
			break
		}
		n++
	}
	m := r.parked
	if m != nil && m.N == n {
		r.parked = nil // the stand-in becomes the copy, with its Pi if it has one
	} else {
		m = &Member{f: f, Name: r.Name, Copy: f.copyName(r.Name, n), N: n, role: r, Kind: r.Kind, Index: r.Index, status: "idle", idle: closedChan()}
	}
	// One copy at a time is on the role's chat: the one that held it last, or
	// the only one the role may have. Any other starts on a chat of its own.
	ms := f.st.Members[r.Name]
	if (n == max(ms.ChatCopy, 1) || r.Highest <= 1) && !f.chatTaken(m) {
		m.session = ""
		f.holdChat(m)
	} else {
		m.session = "-"
		m.mu.Lock()
		m.needRestart = true // the stand-in's Pi may be on the chat
		m.mu.Unlock()
	}
	m.usedAt = time.Now()
	r.copies = append(r.copies, m)
	sort.Slice(r.copies, func(i, j int) bool { return r.copies[i].N < r.copies[j].N })
	return m
}

// copyBusy says whether a copy is at work: in a stage, or in a turn of its
// Pi. Call with f.mu held.
func (f *Factory) copyBusy(m *Member) bool {
	if f.busy[m.Copy] != "" || m.coming > 0 {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Between a turn stopped as asked and the work going on (midstage.go).
	return m.busy || m.saying && m.midAsked != ""
}

// role is the role with this name, or nil. Call with f.mu held.
func (f *Factory) role(name string) *Role {
	for _, r := range f.roles {
		if r.Name == name {
			return r
		}
	}
	return nil
}

// copyNamed is the copy with exactly this name, or nil. Call with f.mu held.
func (f *Factory) copyNamed(name string) *Member {
	for _, m := range f.members {
		if m.Copy == name {
			return m
		}
	}
	return nil
}

// RoleOf is the role a member name belongs to: a role's own name, or the
// role of a copy (builder-2 is builder). Empty when there is none.
func (f *Factory) RoleOf(name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.roleOf(name)
}

func (f *Factory) roleOf(name string) string {
	if r := f.role(name); r != nil {
		return r.Name
	}
	if m := f.copyNamed(name); m != nil {
		return m.Name
	}
	return ""
}

// stoppedCopy says, for a name like builder-2 whose role exists but which is
// no copy now, that the copy has stopped. Call with f.mu held.
func (f *Factory) stoppedCopy(name string) error {
	role, n, ok := splitCopy(name)
	if !ok || f.role(role) == nil || f.copyNamed(name) != nil {
		return nil
	}
	return fmt.Errorf("%s-%d has stopped. Write to %s.", f.memberName(role), n, role)
}

// chatSession is the session of a role's own chat with the owner.
func (f *Factory) chatSession(role string) string { return f.ID + "-" + role }

// ownChat says whether the session line key is a chat and no task's: the
// member's own, or this copy's.
func (m *Member) ownChat(key string) bool {
	return key == m.f.chatSession(m.Name) || key == m.f.ID+"-"+m.Copy
}

// ChatMember is what a member's name stands for where its chat is meant
// (Fresh start, Compact, the context meter): the copy on the member's chat,
// else whom Member gives.
func (f *Factory) ChatMember(name string) *Member {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.chatMember(name)
}

func (f *Factory) chatMember(name string) *Member {
	if r := f.role(name); r != nil {
		for _, m := range r.copies {
			if m.sessKey() == f.chatSession(name) {
				return m
			}
		}
	}
	return f.member(name)
}

// sessKey is the session line a copy is on: the role's chat, a task's, or a
// chat of its own. Call with f.mu held.
func (m *Member) sessKey() string {
	switch m.session {
	case "":
		return m.f.chatSession(m.Name)
	case "-":
		// The copy's own chat, so two Pis never share one.
		return m.f.ID + "-" + m.Copy
	}
	return m.session
}

// sess is the record of the session a copy is on. Call with f.mu held.
func (m *Member) sess() *SessionState {
	key := m.sessKey()
	s := m.f.st.Sessions[key]
	if s == nil {
		s = &SessionState{ID: key}
		m.f.st.Sessions[key] = s
	}
	return s
}

// migrateSessions moves what older state.json files kept per member (the
// session, its fresh starts, handover note and folder) to the session's own
// record. Call with f.mu held.
func (f *Factory) migrateSessions() {
	if f.st.Sessions == nil {
		f.st.Sessions = map[string]*SessionState{}
	}
	for _, ms := range f.st.Members {
		if ms.SessionID == "" {
			continue
		}
		root, _, _ := strings.Cut(ms.SessionID, ".")
		if f.st.Sessions[root] == nil {
			f.st.Sessions[root] = &SessionState{ID: ms.SessionID, Fresh: ms.Fresh, Handover: ms.Handover, Work: ms.Work}
		}
		ms.SessionID, ms.Fresh, ms.Handover, ms.Work = "", 0, "", ""
	}
}

// copyLabel is a copy as the owner reads it: "Builder-2", or the role's
// own name for the Lead. Call with f.mu held.
func (m *Member) copyLabel() string {
	if m.look {
		return m.displayName() + " · junk look"
	}
	if m.aside {
		return m.displayName() + " · sizing"
	}
	if m.Copy == m.Name {
		return m.displayName()
	}
	return fmt.Sprintf("%s-%d", m.displayName(), m.N)
}

// CopyInfo is one copy of a role as the page shows it.
type CopyInfo struct {
	Name        string `json:"name"`        // builder-2
	DisplayName string `json:"displayName"` // Builder-2
	Status      string `json:"status"`      // idle | working | ended
	StatusText  string `json:"statusText"`
	Task        string `json:"task,omitempty"`  // the task it works a stage for now
	Stage       string `json:"stage,omitempty"` // that task's stage
	Running     bool   `json:"running"`
	Session     string `json:"session"`
	Asked       string `json:"asked,omitempty"` // "fresh" or "compact", still to come (asked.go)
	// Context is this copy's own, for the row of its chat.
	Context ContextUsage `json:"context"`
}

// StopCopy stops one idle copy of a role by hand: its Pi ends and the copy
// is gone. Nothing of the role or of a task is lost. The scaling loop then
// starts a new copy if the role is below its lowest. A copy at work is not
// stopped.
func (f *Factory) StopCopy(name string) error {
	f.mu.Lock()
	m := f.copyNamed(name)
	if m == nil {
		err := f.stoppedCopy(name)
		f.mu.Unlock()
		if err == nil {
			err = fmt.Errorf("There is no copy %q.", name)
		}
		return err
	}
	if m.Name == f.def.Foreman {
		f.mu.Unlock()
		return errors.New(f.Named("The Lead always runs as one and is not stopped this way."))
	}
	if f.copyBusy(m) {
		f.mu.Unlock()
		return fmt.Errorf("%s is working. It stops only when it is idle.", m.copyLabel())
	}
	f.dropCopy(m)
	f.scaleNote(m.Name, fmt.Sprintf("Stopped %s, by you.", m.copyLabel()))
	f.saveState()
	f.mu.Unlock()
	m.shutdown()
	f.emitMember(m)
	f.scaleOnce()
	f.changed()
	return nil
}

// workerLabel names the copy that does something, as the owner reads it:
// "Builder-2" when its role may have several copies, else "Builder". Call
// with f.mu held.
func (f *Factory) workerLabel(m *Member) string {
	if m.role != nil && (len(m.role.copies) > 1 || m.role.Highest > 1) {
		return m.copyLabel()
	}
	return m.displayName()
}

// routeCopy picks the copy of a role that takes a message about a task, or
// the role's own chat when task is empty (spec section 7): the copy working
// a stage of that task; else a copy already on that session and not in
// another stage; else a free copy, which is put on the session. It returns
// nil while every copy is busy. Call with f.mu held.
func (f *Factory) routeCopy(r *Role, task string) *Member {
	return f.routeCopySkip(r, task, "")
}

// routeCopySkip is routeCopy that never picks the copy named skip: the
// copy that sent the message.
func (f *Factory) routeCopySkip(r *Role, task, skip string) *Member {
	sess, work := f.chatSession(r.Name), ""
	if task != "" {
		sess = f.ConversationSession(r.Name, task)
		if c := f.items[task]; c != nil && f.git {
			work = c.Work
		}
		for _, m := range r.copies {
			if f.busy[m.Copy] == task && m.Copy != skip {
				// It may have been given the stage a moment ago and not be on
				// the task's session yet (tryStage puts it there after
				// takeMember): put it there now, so the message does not land
				// in the session it worked before.
				f.putOnSession(m, sess, work)
				return m
			}
		}
	}
	for _, m := range r.copies {
		if m.Copy != skip && f.busy[m.Copy] == "" && m.sessKey() == sess {
			m.usedAt = time.Now()
			return m
		}
	}
	for _, m := range r.copies {
		if m.Copy != skip && !f.copyBusy(m) && !f.seatFull(r, m) {
			f.putOnSession(m, sess, work)
			m.usedAt = time.Now()
			return m
		}
	}
	return nil
}

// waitMsg is a message waiting for a free copy of its role.
type waitMsg struct {
	id, role, task, text, replyTo string
	skip                          string // the sender's own copy, never given it
	images                        []Image
	taken                         bool // given to a copy, or by SendNow
}

// deliver gives a message to the role, about a task or to its own chat,
// on the copy routeCopy picks. While every copy is busy it waits in line
// for the first one that is free, and wait names it (W-n). The Lead takes
// everything as turns of its own (leadq.go) and is not delivered this way.
func (f *Factory) deliver(role, task, text, replyTo string, images []Image) (wait string, err error) {
	return f.deliverFrom(role, task, text, replyTo, images, "")
}

// deliverFrom is deliver from a copy of the same role, which is never
// given its own message.
func (f *Factory) deliverFrom(role, task, text, replyTo string, images []Image, skip string) (wait string, err error) {
	f.mu.Lock()
	r := f.role(role)
	if r == nil {
		f.mu.Unlock()
		return "", fmt.Errorf("There is no member %q.", role)
	}
	m := f.routeCopySkip(r, task, skip)
	var given func()
	if m != nil {
		given = f.reserve(m)
	}
	if m != nil && task != "" {
		m.mu.Lock()
		m.current = task
		m.mu.Unlock()
	}
	var w *waitMsg
	if m == nil {
		// It waits for a free copy, and counts as work waiting for the role.
		f.msgWait[role]++
		f.waitSeq++
		w = &waitMsg{id: fmt.Sprintf("W-%d", f.waitSeq), role: role, task: task, text: text, replyTo: replyTo, images: images, skip: skip}
		f.waits[w.id] = w
		f.wakeScale()
	}
	f.mu.Unlock()
	if m != nil {
		return "", m.sayThen(text, replyTo, images, given)
	}
	go f.deliverLater(w)
	return w.id, nil
}

// deliverLater waits for a free copy of the role and gives it the message,
// unless the owner sent it on with SendNow first.
func (f *Factory) deliverLater(w *waitMsg) {
	defer func() {
		f.mu.Lock()
		w.taken = true
		delete(f.waits, w.id)
		if f.msgWait[w.role]--; f.msgWait[w.role] <= 0 {
			delete(f.msgWait, w.role)
		}
		f.mu.Unlock()
		f.changed()
	}()
	for {
		select {
		case <-f.closed:
			return
		case <-time.After(deliverPoll):
		}
		f.mu.Lock()
		r := f.role(w.role)
		if r == nil || w.taken {
			f.mu.Unlock()
			return
		}
		m := f.routeCopySkip(r, w.task, w.skip)
		var given func()
		if m != nil {
			given = f.reserve(m)
			w.taken = true
			if w.task != "" {
				m.mu.Lock()
				m.current = w.task
				m.mu.Unlock()
			}
		}
		f.mu.Unlock()
		if m != nil {
			if err := m.sayThen(w.text, w.replyTo, w.images, given); err != nil && !isSignIn(err) {
				f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: "A message waiting for a free copy could not be given: " + err.Error()})
			}
			return
		}
	}
}

// SendNow is the owner's "Send to Builder-1 now" on a message that waits
// for a free copy: it steers the message into that copy, busy or not, and
// it is not given again when a copy is free.
func (f *Factory) SendNow(id, copy string) error {
	f.mu.Lock()
	w := f.waits[id]
	if w == nil || w.taken {
		f.mu.Unlock()
		return errors.New("That message is no longer waiting: it has been given to a copy already.")
	}
	m := f.copyNamed(copy)
	if m == nil || m.Name != w.role || m.Name == f.def.Foreman {
		f.mu.Unlock()
		return fmt.Errorf("There is no copy %q of %s.", copy, f.memberName(w.role))
	}
	w.taken = true
	delete(f.waits, id)
	label := m.copyLabel()
	f.mu.Unlock()
	if err := m.sayWith(w.text, w.replyTo, w.images); err != nil {
		return err
	}
	f.emit(Event{Kind: "note", Member: w.role, Copy: m.Copy, Text: "Sent to " + label + " now."})
	f.changed()
	return nil
}

// waitsFor lists the ids of the messages waiting for a free copy of a
// role, oldest first. Call with f.mu held.
func (f *Factory) waitsFor(role string) []string {
	out := []string{}
	for id, w := range f.waits {
		if w.role == role && !w.taken {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return waitNum(out[i]) < waitNum(out[j]) })
	return out
}

func waitNum(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "W-"))
	return n
}

// deliverPoll is how often a message waiting for a free copy looks again.
var deliverPoll = 250 * time.Millisecond

// busyLine says for whom a message waits: "Builder (2 busy: T-31, T-32)".
// Call with f.mu held.
func (f *Factory) busyLine(r *Role) string {
	var tasks []string
	n := 0
	for _, m := range r.copies {
		t := f.busy[m.Copy]
		if t != "" || f.copyBusy(m) {
			n++
		}
		if t != "" && !inList(tasks, t) {
			tasks = append(tasks, t)
		}
	}
	if len(tasks) == 0 {
		return f.memberName(r.Name)
	}
	return fmt.Sprintf("%s (%d busy: %s)", f.memberName(r.Name), n, strings.Join(tasks, ", "))
}

// backToChat puts a copy back on its role's own chat, or on a chat of its
// own while another copy is on that one. Call with f.mu held.
func (f *Factory) backToChat(m *Member) {
	if f.chatTaken(m) {
		m.session = "-"
		return
	}
	m.session = ""
	f.holdChat(m)
}

// chatTaken says whether another copy of the role is on its chat. Call with
// f.mu held.
func (f *Factory) chatTaken(m *Member) bool {
	for _, o := range m.role.copies {
		if o != m && o.sessKey() == f.chatSession(m.Name) {
			return true
		}
	}
	return false
}

// holdChat records that the copy is on its role's chat, so that it is the
// one on it again after a restart. Call with f.mu held.
func (f *Factory) holdChat(m *Member) {
	if ms := f.st.Members[m.Name]; ms != nil {
		ms.ChatCopy = m.N
	}
}

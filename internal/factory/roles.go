package factory

import (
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
// There is no scaling yet: every role runs at its lowest number of copies,
// and at least one, whose Pi starts the first time it is needed.

// Role is one worker of the team and its copies.
type Role struct {
	Name    string // the worker's folder name
	Kind    string // the worker's workerRole in the spec (implement, review, ...)
	Index   int
	Lowest  int
	Highest int
	copies  []*Member // by number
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
		if ms.Model == nil {
			model := f.opt.DefaultModel
			if t := f.opt.TierModels[extOf(w).Tier]; t != "" {
				model = t
			}
			if p, id, ok := strings.Cut(model, "/"); ok {
				ms.Model = &ModelRef{p, id}
			}
		}
		r := old[n]
		delete(old, n)
		if r == nil {
			r = &Role{Name: n}
		}
		r.Kind, r.Index, r.Lowest, r.Highest = w.Role, i, w.Lowest, w.Highest
		if n == f.def.Foreman || r.Highest < 1 {
			r.Lowest, r.Highest = 1, 1
		}
		want := r.Lowest
		if want < 1 {
			// Without the scaling loop a role at lowest 0 still keeps one
			// copy; its Pi starts only when work comes.
			want = 1
		}
		for len(r.copies) > want {
			last := r.copies[len(r.copies)-1]
			if f.copyBusy(last) {
				break // never stopped in the middle of work
			}
			r.copies = r.copies[:len(r.copies)-1]
			dropped = append(dropped, last)
		}
		for len(r.copies) < want {
			f.addCopy(r)
		}
		for _, m := range r.copies {
			m.Kind, m.Index = r.Kind, i
		}
		f.roles = append(f.roles, r)
		f.members = append(f.members, r.copies...)
	}
	for _, r := range old {
		dropped = append(dropped, r.copies...)
	}
	return dropped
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
	m := &Member{f: f, Name: r.Name, Copy: f.copyName(r.Name, n), N: n, role: r, Kind: r.Kind, Index: r.Index, status: "idle", idle: closedChan()}
	r.copies = append(r.copies, m)
	sort.Slice(r.copies, func(i, j int) bool { return r.copies[i].N < r.copies[j].N })
	return m
}

// copyBusy says whether a copy is at work: in a stage, or in a turn of its
// Pi. Call with f.mu held.
func (f *Factory) copyBusy(m *Member) bool {
	if f.busy[m.Copy] != "" {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.busy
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

// sessKey is the session line a copy is on: the role's chat unless it was
// put on a task's. Call with f.mu held.
func (m *Member) sessKey() string {
	switch m.session {
	case "":
		return m.f.chatSession(m.Name)
	case "-":
		// Let go of a session another copy took: a scratch line of its own,
		// so two Pis never share one.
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
	Task        string `json:"task,omitempty"` // the task it works a stage for now
	Running     bool   `json:"running"`
	Session     string `json:"session"`
}

// StopCopy stops one copy of a role, as the scaling loop will: its Pi ends
// and the copy is gone. Nothing of the role or of a task is lost. While the
// role is below its lowest, a new copy takes the lowest free number; its Pi
// starts when it is needed. A copy at work is not stopped.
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
		return fmt.Errorf("The Lead always runs as one and is not stopped this way.")
	}
	if f.copyBusy(m) {
		f.mu.Unlock()
		return fmt.Errorf("%s is working. It stops only when it is idle.", m.copyLabel())
	}
	r := m.role
	var kept []*Member
	for _, c := range r.copies {
		if c != m {
			kept = append(kept, c)
		}
	}
	r.copies = kept
	want := r.Lowest
	if want < 1 {
		want = 1
	}
	for len(r.copies) < want {
		f.addCopy(r)
	}
	f.members = nil
	for _, x := range f.roles {
		f.members = append(f.members, x.copies...)
	}
	label := m.copyLabel()
	f.mu.Unlock()
	m.shutdown()
	f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: "Stopped " + label + "."})
	f.emitMember(m)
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
	if task != "" {
		for _, m := range r.copies {
			if f.busy[m.Copy] == task {
				return m
			}
		}
	}
	sess, work := f.chatSession(r.Name), ""
	if task != "" {
		sess = f.ConversationSession(r.Name, task)
		if c := f.items[task]; c != nil && f.git {
			work = c.Work
		}
	}
	for _, m := range r.copies {
		if f.busy[m.Copy] == "" && m.sessKey() == sess {
			return m
		}
	}
	for _, m := range r.copies {
		if !f.copyBusy(m) {
			f.putOnSession(m, sess, work)
			return m
		}
	}
	return nil
}

// deliver gives a message to the role, about a task or to its own chat,
// on the copy routeCopy picks. While every copy is busy it waits in line
// for the first one that is free, and queued says so. The Lead takes
// everything as turns of its own (leadq.go) and is not delivered this way.
func (f *Factory) deliver(role, task, text, replyTo string, images []Image) (queued bool, err error) {
	f.mu.Lock()
	r := f.role(role)
	if r == nil {
		f.mu.Unlock()
		return false, fmt.Errorf("There is no member %q.", role)
	}
	m := f.routeCopy(r, task)
	if m != nil && task != "" {
		m.mu.Lock()
		m.current = task
		m.mu.Unlock()
	}
	f.mu.Unlock()
	if m != nil {
		return false, m.sayWith(text, replyTo, images)
	}
	go f.deliverLater(role, task, text, replyTo, images)
	return true, nil
}

// deliverLater waits for a free copy of the role and gives it the message.
func (f *Factory) deliverLater(role, task, text, replyTo string, images []Image) {
	for {
		select {
		case <-f.closed:
			return
		case <-time.After(deliverPoll):
		}
		f.mu.Lock()
		r := f.role(role)
		if r == nil {
			f.mu.Unlock()
			return
		}
		m := f.routeCopy(r, task)
		if m != nil && task != "" {
			m.mu.Lock()
			m.current = task
			m.mu.Unlock()
		}
		f.mu.Unlock()
		if m != nil {
			if err := m.sayWith(text, replyTo, images); err != nil {
				f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: "A message waiting for a free copy could not be given: " + err.Error()})
			}
			return
		}
	}
}

// deliverPoll is how often a message waiting for a free copy looks again.
var deliverPoll = 250 * time.Millisecond

// busyLine says for whom a message waits: "Builder (2 busy: T-31, T-32)".
// Call with f.mu held.
func (f *Factory) busyLine(r *Role) string {
	var tasks []string
	for _, m := range r.copies {
		if t := f.busy[m.Copy]; t != "" && !inList(tasks, t) {
			tasks = append(tasks, t)
		}
	}
	if len(tasks) == 0 {
		return f.memberName(r.Name)
	}
	return fmt.Sprintf("%s (busy with %s)", f.memberName(r.Name), strings.Join(tasks, " and "))
}

// backToChat puts a copy back on its role's own chat, or on a scratch line
// of its own while another copy is on the chat. Call with f.mu held.
func (f *Factory) backToChat(m *Member) {
	m.session = ""
	for _, o := range m.role.copies {
		if o != m && o.sessKey() == f.chatSession(m.Name) {
			m.session = "-"
		}
	}
}

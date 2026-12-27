package factory

import (
	"fmt"
	"strings"
	"time"

	"rigroll/internal/ofs"
)

// Tasks run side by side: as many at once as the team may run copies of
// the roles with the implement role that the blueprint uses (their highest,
// or their fixed number), or as many as the owner set in Settings ("Tasks
// started at once"). Each task works in its own worktree. A stage goes to a
// free copy of the stage's own role;
// while all of them are busy, the task waits in line for one, first come
// first served. Merge cards come one at a time.

// slots is how many tasks may run at once. Without git every task works in
// the project folder itself, so only one runs at a time. The caller holds
// f.mu.
func (f *Factory) slots() int { return f.slotsBy(f.mostOf) }

// slotsBy is slots with each seat counted as most says. The caller holds
// f.mu.
func (f *Factory) slotsBy(most func(*Role) int) int {
	if !f.git {
		return 1
	}
	n := 0
	for _, r := range f.slotsRolesBy(most) {
		n += most(r)
	}
	n = max(n, 1)
	// With Scaling off the owner's limit cannot add work the copies have no
	// room for.
	if at := f.st.Config.TasksAtOnce; at != nil && (!f.st.Config.NoScale || *at < n) {
		return *at
	}
	return n
}

// floorOf is how many copies of a role run with Scaling off: its fixed
// number, else its lowest, and at least one. The caller holds f.mu.
func (f *Factory) floorOf(r *Role) int {
	if p := f.st.Pins[r.Name]; p != nil {
		return p.N
	}
	return max(r.Lowest, 1)
}

// shared says whether a task works in the shared worktree: one started
// before tasks had their own, whose branch is checked out there. Such a
// task runs alone. A goal has no worktree either, but writes no files. The
// caller holds f.mu.
func (f *Factory) shared(it *Item) bool {
	return f.git && it != nil && it.Work == "" && it.Run != nil && it.Run.Step != "start" && !f.isGoal(it)
}

// sharedActive says whether a running task works in the shared worktree.
func (f *Factory) sharedActive() bool {
	for _, id := range f.active {
		if f.shared(f.items[id]) {
			return true
		}
	}
	return false
}

// isActive says whether a task is being driven now. The caller holds f.mu.
func (f *Factory) isActive(id string) bool {
	for _, a := range f.active {
		if a == id {
			return true
		}
	}
	return false
}

func (f *Factory) dropActive(id string) {
	a := f.active[:0]
	for _, x := range f.active {
		if x != id {
			a = append(a, x)
		}
	}
	f.active = a
}

// startingLine is the summary of a task that starts at once.
const startingLine = "Starting."

// startLine is the summary of a new task in line: why it waits, or
// startingLine. The caller holds f.mu.
func (f *Factory) startLine(it *Item) string {
	if s := f.queuedText(it); s != "" {
		return s
	}
	return startingLine
}

// queuedText is the summary of a new task that waits in line, or "" when it
// starts at once. It says why it cannot run beside the others, and counts
// the new tasks in line before it: all of them when it is not in line yet.
// The caller holds f.mu.
func (f *Factory) queuedText(it *Item) string {
	ahead := 0
	for _, x := range f.newLine() {
		if x == it {
			break
		}
		ahead++
	}
	later, n, held := f.newTaskHold(ahead)
	if !held && !f.sharedActive() && !f.noStarts() {
		return ""
	}
	if f.st.Pause != nil {
		return pauseQueued
	}
	if f.drain {
		return drainQueued
	}
	if !f.git {
		return "Queued: " + f.oneByOneWhy()
	}
	why := f.slotsWhy()
	if f.sharedActive() || why == "" {
		n := f.openTasks()
		if n > 1 {
			return fmt.Sprintf("Queued. %d tasks are running.", n)
		}
		return "Queued. Another task is running."
	}
	if later != nil {
		return fmt.Sprintf("Queued: %s. It starts when fewer wait there.", f.laterWhy(later, n))
	}
	k := n + ahead
	return fmt.Sprintf("Queued: %d %s ahead of it, and %s. It starts when a place is free.", k, plural2(k, "task is", "tasks are"), why)
}

// freshenLine gives the tasks that have not started the words that are true
// now: why each waits, or "Starting.". One held at the spend limit keeps
// its words. The caller holds f.mu.
func (f *Factory) freshenLine() {
	for _, it := range f.newLine() {
		if strings.HasPrefix(it.Summary, "Held") && f.overLimit() {
			continue
		}
		s := f.startLine(it)
		if it.Summary != s {
			it.Summary = s
			f.saveItem(it)
		}
	}
}

// noGitWhy is why tasks in a folder without git run one at a time.
const noGitWhy = "this folder has no git, so tasks cannot run side by side."

// noGitNote is the Scaling list's standing note for such a folder.
const noGitNote = "Tasks run one at a time: " + noGitWhy

// slotsRoles are the roles whose copies set how many tasks run at once:
// those with the implement role that a blueprint stage names, or the one
// other seat that may run more copies than they may (copiesSeat). The
// caller holds f.mu.
func (f *Factory) slotsRoles() []*Role { return f.slotsRolesBy(f.mostOf) }

func (f *Factory) slotsRolesBy(most func(*Role) int) []*Role {
	used := map[string]bool{}
	if f.def.Blueprint != nil {
		for _, s := range f.def.Blueprint.Root.Stages {
			used[s.Worker] = true
		}
	}
	var out []*Role
	for _, r := range f.roles {
		if r.Kind == "implement" && r.Name != f.def.Foreman && used[r.Name] {
			out = append(out, r)
		}
	}
	return f.copiesSeat(out, most)
}

// slotsWhy says what sets the number of tasks that run at once, as slots
// counts it: "3 is Builder's highest", or "Builder is fixed at 2 by you",
// or the owner's own limit. The caller holds f.mu.
func (f *Factory) slotsWhy() string {
	if n := f.st.Config.TasksAtOnce; n != nil && *n == f.slots() {
		return fmt.Sprintf(`"Tasks started at once" is set to %d in Settings`, *n)
	}
	var parts []string
	for _, r := range f.slotsRoles() {
		parts = append(parts, f.mostWhy(r))
	}
	return joinAnd(parts)
}

// mostWhy says what sets the most copies of one role, as mostOf counts it.
// The caller holds f.mu.
func (f *Factory) mostWhy(r *Role) string {
	label := f.memberName(r.Name)
	if p := f.st.Pins[r.Name]; p != nil {
		by := "you"
		if p.By == "lead" {
			by = "the Lead"
		}
		return fmt.Sprintf("%s is fixed at %d by %s", label, p.N, by)
	}
	if n := f.floorOf(r); f.st.Config.NoScale && r.Highest > n {
		return fmt.Sprintf("%s runs as %d %s while Scaling is off", label, n, plural2(n, "copy", "copies"))
	}
	return fmt.Sprintf("%d is %s's highest", r.Highest, label)
}

// laterWhy says that a later seat holds new tasks back: "5 tasks are at
// the Reviewer, and 2 is Reviewer's highest". The caller holds f.mu.
func (f *Factory) laterWhy(r *Role, n int) string {
	return fmt.Sprintf("%d %s at the %s, and %s", n, plural2(n, "task is", "tasks are"), f.memberName(r.Name), f.mostWhy(r))
}

// limitWhy is what keeps a role from running more copies than it has now:
// its pin, scaling switched off, or its highest. Empty when the loop may
// still start one. The caller holds f.mu.
func (f *Factory) limitWhy(r *Role) string {
	label := f.memberName(r.Name)
	n := len(r.copies)
	if p := f.st.Pins[r.Name]; p != nil {
		if n < p.N {
			return ""
		}
		by := "you"
		if p.By == "lead" {
			by = "the Lead"
		}
		return fmt.Sprintf("%s is fixed at %d by %s", label, p.N, by)
	}
	if f.st.Config.NoScale {
		if n < f.floorOf(r) {
			return ""
		}
		if r.Highest > f.floorOf(r) {
			return "scaling is switched off in Settings, Scaling"
		}
	}
	if n < r.Highest {
		return ""
	}
	return fmt.Sprintf("%d is %s's highest", r.Highest, label)
}

// takeMember picks the copy of the stage's role that works a stage of a
// task and marks it busy: the copy the task had for this role before, if it
// is free, else the lowest-numbered free one. While every copy is busy the
// task waits in line for the role and its summary says for whom. The Lead
// is not picked this way: its asks queue on their own. Call with f.mu held;
// it is held again on return. It returns nil when the task stopped waiting:
// it was closed or paused, or the factory is closing (then with errClosed).
func (f *Factory) takeMember(it *Item, stage *ofs.Stage) (*Member, error) {
	if stage.Worker == f.def.Foreman {
		return f.member(stage.Worker), nil
	}
	key := stage.Worker
	defer f.leaveLine(key, it.ID)
	gen := it.Gen
	for {
		if f.isClosed() {
			return nil, errClosed
		}
		if it.State == "done" || it.Run == nil || it.Run.Paused != "" || it.Gen != gen {
			// Moved meanwhile (by hand): this wait is not its any more.
			return nil, nil
		}
		if f.noStarts() {
			return nil, errDrain
		}
		r := f.role(key)
		if r == nil {
			return nil, fmt.Errorf("the team has no %s any more", f.memberName(key))
		}
		if why := f.goalFull(it); why != "" { // goal.go
			if !f.lineAt[lineKey(key, it.ID)].IsZero() {
				f.leaveLine(key, it.ID)
			}
			if it.Summary != why {
				it.Summary = why
				f.saveItem(it)
			}
			f.free.Wait()
			continue
		}
		line := f.roleLine(key)
		if len(line) == 0 || line[0] == it.ID {
			if m := f.freeCopy(it, r); m != nil {
				f.busy[m.Copy] = it.ID
				f.workerGiven(it) // goallimits.go
				m.usedAt = time.Now()
				if it.Run.Members == nil {
					it.Run.Members = map[string]string{}
				}
				it.Run.Members[key] = m.Copy
				return m, nil
			}
		}
		if f.lineAt[lineKey(key, it.ID)].IsZero() {
			f.lineAt[lineKey(key, it.ID)] = time.Now()
			f.wakeScale() // a stage waits: the loop may start a copy
		}
		if s := f.waitText(it.ID, r); it.Summary != s {
			it.Summary = s
			f.saveItem(it)
		}
		f.free.Wait()
	}
}

// freeCopy is the copy of the role this task gets now, or nil: the one it
// had before, then one already on the task's session, then the first one
// not in a turn, then any not in a stage; never one a draining seat gives
// nothing new (seatFull). Call with f.mu held.
func (f *Factory) freeCopy(it *Item, r *Role) *Member {
	sess := f.ConversationSession(r.Name, it.ID)
	free := func(m *Member) bool {
		return f.busy[m.Copy] == "" && f.ending[m.Copy] == "" && (m.coming == 0 || m.sessKey() == sess) && !f.seatFull(r, m)
	}
	// A message is on its way to this task's session: only its copy may take
	// the stage, or the session would move from under it (reserve.go).
	for _, m := range r.copies {
		if m.coming > 0 && m.sessKey() == sess {
			if free(m) {
				return m
			}
			return nil
		}
	}
	if held := f.copyNamed(it.Run.Members[r.Name]); held != nil && held.role == r && free(held) {
		return held
	}
	for _, m := range r.copies {
		if free(m) && m.sessKey() == sess {
			return m
		}
	}
	for _, m := range r.copies {
		if !f.copyBusy(m) && free(m) {
			return m
		}
	}
	for _, m := range r.copies {
		if free(m) {
			return m
		}
	}
	return nil
}

// waitText says plainly what a task waits for.
func (f *Factory) waitText(id string, r *Role) string {
	var tasks []string
	all := true
	for _, m := range r.copies {
		t := f.busy[m.Copy]
		all = all && t != ""
		if t != "" && !inList(tasks, t) {
			tasks = append(tasks, t)
		}
	}
	who := f.memberName(r.Name)
	if line := f.roleLine(r.Name); !all && len(line) > 0 && line[0] != id {
		return fmt.Sprintf("Waiting for %s: %s is first in line.", who, line[0])
	}
	if s := f.drainWaitText(r); s != "" {
		return s
	}
	if h, ok := f.holds[r.Name]; ok && h.Kind != "highest" {
		return h.Wait
	}
	if len(tasks) == 0 {
		return fmt.Sprintf("Waiting for %s: a copy is starting.", who)
	}
	if why := f.limitWhy(r); why != "" && all {
		busy := fmt.Sprintf("all %d copies are busy", len(r.copies))
		switch len(r.copies) {
		case 1:
			busy = "its only copy is busy"
		case 2:
			busy = "both copies are busy"
		}
		return fmt.Sprintf("Waiting for %s: %s (%s), and %s. It goes on when one is free.", who, busy, strings.Join(tasks, ", "), why)
	}
	return fmt.Sprintf("Waiting for %s (busy with %s).", who, strings.Join(tasks, " and "))
}

// leaveLine takes a task out of a role's line and lets the others look again.
func (f *Factory) leaveLine(key, id string) {
	delete(f.lineAt, lineKey(key, id))
	f.free.Broadcast()
}

// releaseMember lets a copy go after its stage. The caller holds f.mu.
func (f *Factory) releaseMember(name, id string) {
	if f.ending[name] == id {
		delete(f.ending, name) // its cut stage has ended
	}
	if f.busy[name] == id {
		delete(f.busy, name)
		if m := f.copyNamed(name); m != nil {
			m.usedAt = time.Now()
		}
	}
	f.free.Broadcast()
	f.wakeScale()
	f.tidyTask(id) // a task that ended meanwhile kept its folder for this copy
}

// releaseTask lets go of every member and every line a task still holds.
// The caller holds f.mu.
func (f *Factory) releaseTask(id string) {
	f.endTask(id)
	for name, t := range f.busy {
		if t == id {
			delete(f.busy, name)
			if m := f.copyNamed(name); m != nil {
				m.usedAt = time.Now()
			}
		}
	}
	for _, r := range f.roles {
		delete(f.lineAt, lineKey(r.Name, id))
	}
	f.free.Broadcast()
	f.wakeScale()
}

// BusyWith is the task each copy works a stage for now, by copy name
// (builder-1).
func (f *Factory) BusyWith() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for k, v := range f.busy {
		out[k] = v
	}
	return out
}

func inList(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// mergeAhead names the task whose merge goes before this one's, or "" when
// it is this task's turn. One merge card is open at a time; a task keeps its
// turn from the moment it reaches the merge until it leaves that step. The
// caller holds f.mu.
func (f *Factory) mergeAhead(it *Item) string {
	if !f.git || it.Run == nil || it.Run.Step != "merge" || f.goalOf(it) != nil {
		return ""
	}
	if a := f.clashAhead(it); a != "" {
		return a
	}
	// A task held for a clashed one does not hold up those behind it.
	var line []string
	for _, x := range f.mergeLine() {
		if x == it || openMergeCard(x) != nil || f.clashAhead(x) == "" {
			line = append(line, x.ID)
		}
	}
	if !inList(line, it.ID) {
		line = append(line, it.ID)
	}
	if line[0] != it.ID {
		// The tasks of a shared check that passed raise their cards while
		// the first of them holds the turn, and merge in the line's order
		// (together.go).
		if passesInGroup(it, f.items[line[0]]) {
			return groupAhead(it, line)
		}
		return line[0]
	}
	return ""
}

// mergeWait is the summary of a task waiting for another's merge.
func mergeWait(ahead string) string {
	return fmt.Sprintf("Waiting for the merge of %s first.", ahead)
}

// heldName is the name of the copy a task had for a stage's role, or of
// the stage's role when it had none yet. The caller holds f.mu.
func (f *Factory) heldName(it *Item, s *ofs.Stage) string {
	if it.Run != nil {
		if held := f.copyNamed(it.Run.Members[s.Worker]); held != nil && held.Name == s.Worker {
			if len(held.role.copies) > 1 {
				return held.copyLabel()
			}
			return held.displayName()
		}
	}
	return f.memberName(s.Worker)
}

// WorkingMembers is how many of the team's members are in a turn now.
func (f *Factory) WorkingMembers() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, m := range f.members {
		if m.aside && f.leadBusy() {
			continue // the Lead is counted once
		}
		m.mu.Lock()
		if m.status == "working" {
			n++
		}
		m.mu.Unlock()
	}
	return n
}

// Busy lists, in plain words, who in the factory is working now: members
// in a turn, and tasks being driven that are not only waiting on a card or
// on another task's merge. A restart while it is empty cuts nothing off.
func (f *Factory) Busy() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, m := range f.members {
		m.mu.Lock()
		working, noting := m.status == "working", m.idleNote
		if f.st.Pause != nil && m.held {
			working, noting = false, false // a restart may cut it: it goes on at Resume
		}
		m.mu.Unlock()
		if working {
			if line := f.workerLabel(m) + " is working"; !inList(out, line) { // the Lead's two sessions
				out = append(out, line)
			}
		} else if noting {
			out = append(out, f.workerLabel(m)+" is writing its handover note")
		}
	}
	openCard := func(x *Item) bool {
		if x == nil {
			return false
		}
		for _, d := range x.Decisions {
			if d.Answer == "" {
				return true
			}
		}
		return false
	}
	for _, id := range f.active {
		it := f.items[id]
		if f.st.Pause != nil || it == nil || it.Run == nil || it.Run.Paused != "" || it.State == "done" {
			continue
		}
		if it.Merging {
			continue // said below
		}
		if openCard(it) || openCard(f.items[it.Run.WorkItem]) || waitsForMerge(it.Summary) {
			continue
		}
		out = append(out, fmt.Sprintf("%s %q is running", it.ID, it.Title))
	}
	// A check or a merge counts whatever the task's cards and words say:
	// a rebuild must not cut them (T-125).
	return append(out, f.checksAndMerges()...)
}

// TellLead gives the Lead a line from rig-roll itself, outside any task,
// and shows it on the page.
func (f *Factory) TellLead(text string) {
	lead := f.Member(f.Lead())
	if lead == nil {
		return
	}
	f.emit(Event{Kind: "note", Member: lead.Name, Text: text})
	f.queueLeadNote("", "note", text, "", false, nil)
}

// CanRebuild says whether the factory's Lead may rebuild rig-roll.
func (f *Factory) CanRebuild() bool { return f.opt.CanRebuild }

// endTask forgets the copies whose stage of a task a move cut once the
// task's run has let go of them. The caller holds f.mu.
func (f *Factory) endTask(id string) {
	if f.isActive(id) {
		return // the run still waits for the copy's turn to end
	}
	for name, t := range f.ending {
		if t == id {
			delete(f.ending, name)
		}
	}
}

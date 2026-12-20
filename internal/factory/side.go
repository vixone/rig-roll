package factory

import (
	"fmt"
	"sort"
	"strings"

	"rigroll/internal/ofs"
)

// Tasks run side by side: as many at once as the team has members with the
// implement role. Each task works in its own worktree. A stage goes to a
// free member with the role of the stage's worker; while all of them are
// busy, the task waits in line for one, first come first served. Merge
// cards come one at a time.

// slots is how many tasks may run at once. Without git every task works in
// the project folder itself, so only one runs at a time. The caller holds
// f.mu.
func (f *Factory) slots() int {
	if !f.git {
		return 1
	}
	n := 0
	for _, m := range f.members {
		if m.Role == "implement" && m.Name != f.def.Foreman {
			n++
		}
	}
	if n < 1 {
		n = 1
	}
	return n
}

// shared says whether a task works in the shared worktree: one started
// before tasks had their own, whose branch is checked out there. Such a
// task runs alone. The caller holds f.mu.
func (f *Factory) shared(it *Item) bool {
	return f.git && it != nil && it.Work == "" && it.Run != nil && it.Run.Step != "start"
}

// sharedActive says whether a running task works in the shared worktree.
func (f *Factory) sharedActive() bool {
	for _, id := range f.st.Active {
		if f.shared(f.items[id]) {
			return true
		}
	}
	return false
}

// isActive says whether a task is being driven now. The caller holds f.mu.
func (f *Factory) isActive(id string) bool {
	for _, a := range f.st.Active {
		if a == id {
			return true
		}
	}
	return false
}

func (f *Factory) dropActive(id string) {
	a := f.st.Active[:0]
	for _, x := range f.st.Active {
		if x != id {
			a = append(a, x)
		}
	}
	f.st.Active = a
}

// queuedText is the summary of a new task that waits in line, or "" when it
// starts at once. The caller holds f.mu.
func (f *Factory) queuedText() string {
	ahead := 0
	for _, q := range f.st.Queue {
		if it := f.items[q]; it != nil && it.Run != nil && it.Run.Paused == "" && it.Run.Step != "merge" && it.State != "done" {
			ahead++
		}
	}
	n := len(f.st.Active)
	if n+ahead < f.slots() && !f.sharedActive() {
		return ""
	}
	if n > 1 {
		return fmt.Sprintf("Queued. %d tasks are running.", n)
	}
	return "Queued. Another task is running."
}

// poolKey names the line a stage's member is picked from: the role of its
// worker, or the worker itself when it has no role.
func (f *Factory) poolKey(worker string) string {
	if m := f.member(worker); m != nil && m.Role != "" {
		return "role:" + m.Role
	}
	return "member:" + worker
}

// pool is every member who can work a stage written for worker: the worker
// first, then the others with its role, in the team's order. The Lead is
// never one of them. The caller holds f.mu.
func (f *Factory) pool(worker string) []string {
	out := []string{worker}
	w := f.member(worker)
	if w == nil || w.Role == "" {
		return out
	}
	for _, m := range f.members {
		if m.Name != worker && m.Name != f.def.Foreman && m.Role == w.Role {
			out = append(out, m.Name)
		}
	}
	return out
}

// takeMember picks the member who works a stage of a task and marks it
// busy: the member the task had for this role before, if it is free, else
// the first free one. While every one of them is busy the task waits in line
// and its summary says for whom. The Lead is not picked this way: its asks
// queue on their own. Call with f.mu held; it is held again on return. It
// returns "" when the task stopped waiting: it was closed or paused, or the
// factory is closing (then with errClosed).
func (f *Factory) takeMember(it *Item, stage *ofs.Stage) (string, error) {
	if stage.Worker == f.def.Foreman {
		return stage.Worker, nil
	}
	key := f.poolKey(stage.Worker)
	defer f.leaveLine(key, it.ID)
	for {
		if f.isClosed() {
			return "", errClosed
		}
		if it.State == "done" || it.Run == nil || it.Run.Paused != "" {
			return "", nil
		}
		pool := f.pool(stage.Worker)
		line := f.lines[key]
		if len(line) == 0 || line[0] == it.ID {
			if name := f.freeMember(it, key, pool); name != "" {
				f.busy[name] = it.ID
				if it.Run.Members == nil {
					it.Run.Members = map[string]string{}
				}
				it.Run.Members[key] = name
				return name, nil
			}
		}
		if !inList(line, it.ID) {
			f.lines[key] = append(line, it.ID)
		}
		if s := f.waitText(it.ID, key, pool); it.Summary != s {
			it.Summary = s
			f.saveItem(it)
		}
		f.free.Wait()
	}
}

// freeMember is the member of the pool this task gets now, or "".
func (f *Factory) freeMember(it *Item, key string, pool []string) string {
	if held := it.Run.Members[key]; held != "" && f.busy[held] == "" && inList(pool, held) {
		return held
	}
	for _, name := range pool {
		if f.busy[name] == "" {
			return name
		}
	}
	return ""
}

// waitText says plainly what a task waits for.
func (f *Factory) waitText(id, key string, pool []string) string {
	var names, tasks []string
	all := true
	for _, name := range pool {
		names = append(names, f.memberName(name))
		t := f.busy[name]
		all = all && t != ""
		if t != "" && !inList(tasks, t) {
			tasks = append(tasks, t)
		}
	}
	who := strings.Join(names, " or ")
	if len(pool) > 1 {
		who = "a free " + who
	}
	if line := f.lines[key]; !all && len(line) > 0 && line[0] != id {
		return fmt.Sprintf("Waiting for %s: %s is first in line.", who, line[0])
	}
	return fmt.Sprintf("Waiting for %s (busy with %s).", who, strings.Join(tasks, " and "))
}

// leaveLine takes a task out of a role's line and lets the others look again.
func (f *Factory) leaveLine(key, id string) {
	line := f.lines[key]
	out := line[:0]
	for _, x := range line {
		if x != id {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		delete(f.lines, key)
	} else {
		f.lines[key] = out
	}
	f.free.Broadcast()
}

// releaseMember lets a member go after its stage. The caller holds f.mu.
func (f *Factory) releaseMember(name, id string) {
	if f.busy[name] == id {
		delete(f.busy, name)
	}
	f.free.Broadcast()
}

// releaseTask lets go of every member and every line a task still holds.
// The caller holds f.mu.
func (f *Factory) releaseTask(id string) {
	for name, t := range f.busy {
		if t == id {
			delete(f.busy, name)
		}
	}
	for key := range f.lines {
		f.leaveLine(key, id)
	}
	f.free.Broadcast()
}

// BusyWith is the task each member works a stage for now, by member name.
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
	if !f.git || it.Run == nil || it.Run.Step != "merge" {
		return ""
	}
	holds := func(x *Item) bool {
		return x != nil && x.Kind == "conversation" && x.Run != nil && x.Run.Step == "merge" && x.State != "done" &&
			(x.Run.Paused == "" || x.Run.Paused == "decision")
	}
	line := f.merges[:0]
	for _, id := range f.merges {
		if holds(f.items[id]) {
			line = append(line, id)
		}
	}
	// A merge card already open, from before a restart, keeps its turn.
	var open []string
	for id, x := range f.items {
		if holds(x) && !inList(line, id) {
			for _, d := range x.Decisions {
				if d.Kind == "merge" && d.Answer == "" {
					open = append(open, id)
					break
				}
			}
		}
	}
	sort.Slice(open, func(i, j int) bool { return idNum(open[i]) < idNum(open[j]) })
	line = append(open, line...)
	if !inList(line, it.ID) {
		line = append(line, it.ID)
	}
	f.merges = line
	if line[0] != it.ID {
		return line[0]
	}
	return ""
}

// mergeWait is the summary of a task waiting for another's merge.
func mergeWait(ahead string) string {
	return fmt.Sprintf("Waiting for the merge of %s first.", ahead)
}

// heldName is the name of the member a task had for a stage's role, or of
// the stage's own worker when it had none yet. The caller holds f.mu.
func (f *Factory) heldName(it *Item, s *ofs.Stage) string {
	if it.Run != nil {
		if held := it.Run.Members[f.poolKey(s.Worker)]; held != "" && f.member(held) != nil {
			return f.memberName(held)
		}
	}
	return f.memberName(s.Worker)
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
		working := m.status == "working"
		m.mu.Unlock()
		if working {
			out = append(out, m.displayName()+" is working")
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
	ids := append([]string(nil), f.st.Active...)
	if f.st.Running != "" {
		ids = append(ids, f.st.Running)
	}
	for _, id := range ids {
		it := f.items[id]
		if it == nil || it.Run == nil || it.Run.Paused != "" || it.State == "done" {
			continue
		}
		if openCard(it) || openCard(f.items[it.Run.WorkItem]) || strings.HasPrefix(it.Summary, "Waiting for the merge of") {
			continue
		}
		out = append(out, fmt.Sprintf("%s %q is running", it.ID, it.Title))
	}
	return out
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

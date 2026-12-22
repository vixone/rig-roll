package factory

import (
	"sort"
	"time"
)

// TaskRef names a task: its id and title.
type TaskRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// RunningTasks are the tasks removing the team would cut short now: the
// ones being driven, and the ones whose check runs again, in task order.
func (f *Factory) RunningTasks() []TaskRef {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []TaskRef{}
	for id, it := range f.items {
		if f.isActive(id) || it.Checking {
			out = append(out, TaskRef{id, it.Title})
		}
	}
	sort.Slice(out, func(i, j int) bool { return idNum(out[i].ID) < idNum(out[j].ID) })
	return out
}

// job runs fn on its own as one of the factory's jobs: Close waits for
// it, so it writes nothing afterwards. A factory that is closing starts
// none, and job says so with false. The caller holds f.mu.
func (f *Factory) job(fn func()) bool {
	if f.isClosed() {
		return false
	}
	// Close takes f.mu before it waits, so this Add comes before the wait.
	f.engine.Add(1)
	go func() {
		defer f.engine.Done()
		fn()
	}()
	return true
}

// WaitTestHubs waits, after Close, until no member's test hub is still
// being built and started in its worktree (it is stopped as soon as it is
// up). False means one still was after wait.
func (f *Factory) WaitTestHubs(wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for {
		f.tests.mu.Lock()
		n := len(f.tests.starting)
		f.tests.mu.Unlock()
		if n == 0 {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

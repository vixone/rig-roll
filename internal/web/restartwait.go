package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// A restart of rig-roll cuts no running command (T-273). Every build
// starts while the members work. Once it works, and before the binary is
// swapped, the updater calls WaitForMembers: running checks and merges end
// while the members work, then every member finishes the command it is in and
// waits before the next one (factory/restarthold.go).

// RestartLimit is how long a restart waits for running work. Then the
// page's button, or a Lead's rebuild, restarts anyway and names what it
// cuts; auto mode's own update lets the members go on and tries again
// later. A merge is never cut.
const RestartLimit = 5 * time.Minute

// restartWait is the build under way: who asked for it, and the owner's
// Restart now and Cancel.
type restartWait struct {
	auto        bool
	factory     string // whose Lead asked, or whose auto mode; "" for the page
	now, cancel chan struct{}
}

func newRestartWait(auto bool, factory string) *restartWait {
	return &restartWait{auto: auto, factory: factory, now: make(chan struct{}), cancel: make(chan struct{})}
}

// shut closes ch once. Call with s.rmu held.
func shut(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func (s *Server) restartLimit() time.Duration {
	if s.RestartLimit > 0 {
		return s.RestartLimit
	}
	return RestartLimit
}

// build starts the build and keeps who asked for it.
func (s *Server) build(r *restartWait) error {
	// Held over Rebuild, so WaitForMembers never sees the one before.
	s.rmu.Lock()
	defer s.rmu.Unlock()
	if err := s.Update.Rebuild(); err != nil {
		return err
	}
	s.restart = r
	s.following++ // follow(p) counts it down
	return nil
}

// underWay is the build that can still be cancelled or hurried, or nil.
func (s *Server) underWay() *restartWait {
	if s.Update == nil {
		return nil
	}
	if st := s.Update.State(); st != "building" && st != "waiting" {
		return nil
	}
	s.rmu.Lock()
	defer s.rmu.Unlock()
	return s.restart
}

// cancelBuild ends the build under way without a restart, and reports
// whether there was one.
func (s *Server) cancelBuild() *restartWait {
	r := s.underWay()
	if r == nil {
		return nil
	}
	var head string
	if r.auto {
		head = s.Update.Status().Head
	}
	s.rmu.Lock()
	defer s.rmu.Unlock()
	if r.auto {
		s.skipHead = head // auto mode does not set it again for this head
	}
	shut(r.cancel)
	return r
}

// abandonWait drops the note of a restart that is still waiting when the
// server stops: it never comes. One under way to restart keeps its note.
func (s *Server) abandonWait() {
	if s.underWay() != nil {
		s.Hub.DropRebuildNote()
	}
}

// appRestartNow is the page's Restart now: the wait ends at once.
func (s *Server) appRestartNow(w http.ResponseWriter, r *http.Request) {
	p := s.underWay()
	if p == nil {
		fail(w, http.StatusConflict, errors.New("No restart is waiting."))
		return
	}
	// The answer goes first: the server stops soon after the wait ends.
	reply(w, 200, s.app())
	http.NewResponseController(w).Flush()
	s.rmu.Lock()
	shut(p.now)
	s.rmu.Unlock()
}

// release lets the members go on, and the line: no restart comes, so its
// note goes too, or the next restart would report it.
func (s *Server) release() {
	s.Hub.DropRebuildNote()
	s.Hub.SetHold(false)
	s.Hub.SetDrain(false)
}

// WaitForMembers holds every team in two steps and waits until a restart
// cuts nothing.
// It reports whether to go on with the restart.
func (s *Server) WaitForMembers() bool {
	s.rmu.Lock()
	r := s.restart
	s.rmu.Unlock()
	if r == nil {
		r = newRestartWait(false, "")
	}
	select {
	case <-r.cancel:
		s.release()
		return false
	default:
	}
	s.Hub.SetHold(true)
	tick := time.NewTicker(s.poll())
	defer tick.Stop()
	end := time.Now().Add(s.restartLimit())
	hurry, hurried := r.now, false
	var quiet time.Time
	for {
		// The members go on while a check or a merge runs.
		if hurried || !r.auto && !time.Now().Before(end) || !s.Hub.CheckOrMerge() {
			s.Hub.HoldMembers()
		}
		select {
		case <-r.cancel:
			s.release()
			return false
		case <-hurry:
			hurry, hurried = nil, true
		case <-tick.C:
		}
		if r.auto && !s.selfAuto() {
			s.release()
			return false
		}
		what, merging := s.Hub.AtWork()
		late := !time.Now().Before(end)
		switch {
		case len(what) == 0:
			// Quiet for a moment, so nothing is between two steps.
			if quiet.IsZero() {
				quiet = time.Now()
			}
			if hurried || time.Since(quiet) >= s.settle() {
				return true
			}
			continue
		case r.auto && late && !hurried:
			s.giveUp(r, what)
			return false
		case (late || hurried) && !merging:
			fmt.Println(time.Now().Format(time.RFC3339), "restart: did not wait for:", strings.Join(what, "; "))
			logUnsaved("the record of what this restart cut off", s.Hub.SaveCut(what))
			return true
		}
		quiet = time.Time{}
	}
}

// giveUp ends a self-update that has waited RestartLimit. The gap to the
// next one counts from now; one line in the team's activity says so, and
// the Lead gets no turn for it.
func (s *Server) giveUp(r *restartWait, what []string) {
	more := ""
	if len(what) > 1 {
		more = ", and " + strconv.Itoa(len(what)-1) + " more"
	}
	// The line comes before the teams go on, so whoever sees them go on can
	// read why.
	if f := s.Hub.Factory(r.factory); f != nil {
		f.ActivityNote("rig-roll put off its own update after waiting " + minutes(s.restartLimit()) + ": " + what[0] + more +
			". It tries again in " + minutes(SelfUpdateGap) + ", or sooner once every team is quiet.")
	}
	logUnsaved("the time of the last self-update", s.Hub.SaveSelfUpdate(s.now()))
	s.release()
}

func minutes(d time.Duration) string {
	return strconv.Itoa(int(d/time.Minute)) + " minutes"
}

// waitingStatus fills in what the page says while a restart waits.
func (s *Server) waitingStatus(a *AppStatus) {
	s.rmu.Lock()
	r := s.restart
	s.rmu.Unlock()
	if r == nil {
		return
	}
	what, merging := s.Hub.AtWork()
	a.WaitingOn = what
	then := "it restarts anyway and names what it cut"
	if r.auto {
		a.PendingBy, then = selfBy, "it gives up, the members go on, and it tries again later"
	} else if f := s.Hub.Factory(r.factory); f != nil {
		a.PendingBy = f.Named("the Lead") + " of " + f.Name
	}
	a.Waits = "The new build is ready. Members go on while a running check or merge ends; then each finishes the command it is in and waits. After " +
		minutes(s.restartLimit()) + " " + then + "."
	if merging {
		a.Waits += " A merge is never cut."
	}
}

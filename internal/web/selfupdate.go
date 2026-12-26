package web

import "time"

// Auto mode updates rig-roll by itself (T-125). While the team that works
// on rig-roll's own checkout has auto mode on and the checkout has commits
// the running binary lacks, rig-roll builds them while the members work,
// then holds the members for the restart (restartwait.go).
//
// When it builds: at once when every team is quiet (nothing runs or waits
// to run); while teams work, only once no check or merge runs or waits to
// run, and at most one self-update in SelfUpdateGap. A rebuild already set
// or building is left alone, and a head whose build failed is not tried
// again. A self-update that waits RestartLimit for running work gives up
// and is tried again SelfUpdateGap later, or at once when every team is
// quiet.

// SelfUpdateGap is the least time between two self-updates while the
// teams work.
const SelfUpdateGap = 30 * time.Minute

// selfBy names auto mode where the page names the Lead who set a rebuild.
const selfBy = "auto mode"

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) selfPoll() time.Duration {
	if s.SelfPoll > 0 {
		return s.SelfPoll
	}
	return 10 * time.Second
}

// selfAuto says whether the team on rig-roll's own checkout has auto mode
// on.
func (s *Server) selfAuto() bool {
	f := s.Hub.SelfFactory()
	return f != nil && f.AutoMode()
}

// StartSelfUpdate starts the loop that updates rig-roll in auto mode. It
// looks every SelfPoll (not on every change of the hub: the checkout's
// status asks git). stop ends it.
func (s *Server) StartSelfUpdate() (stop func()) {
	quit := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(s.selfPoll())
		defer tick.Stop()
		for {
			select {
			case <-quit:
				return
			case <-tick.C:
			}
			s.selfUpdateOnce()
		}
	}()
	return func() { close(quit); <-done }
}

// selfUpdateOnce sets a self-update when it is due, and says whether it
// did.
func (s *Server) selfUpdateOnce() bool {
	if s.Update == nil || s.Hub.Draining() || s.pendingRebuild() != nil {
		return false
	}
	f := s.Hub.SelfFactory()
	if f == nil || !f.AutoMode() {
		return false
	}
	st := s.Update.Status()
	if st.Newer <= 0 || st.Error != "" || st.State == "building" || st.State == "waiting" || st.State == "restarting" {
		return false
	}
	s.rmu.Lock()
	skip := s.following > 0 || s.skipHead != "" && st.Head == s.skipHead
	s.rmu.Unlock()
	if skip {
		return false
	}
	now := s.now()
	if !s.Hub.Quiet() {
		if s.Hub.MergeWaiting() {
			return false
		}
		if last := s.Hub.LastSelfUpdate(); !last.IsZero() && now.Sub(last) < SelfUpdateGap {
			return false
		}
	}
	logUnsaved("the time of the last self-update", s.Hub.SaveSelfUpdate(now))
	s.start(&pendingRebuild{factory: f.ID, by: selfBy, auto: true, newer: st.Newer})
	return true
}

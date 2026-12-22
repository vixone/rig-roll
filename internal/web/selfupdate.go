package web

import "time"

// Auto mode updates rig-roll by itself (T-125). While the team that works
// on rig-roll's own checkout has auto mode on and the checkout has commits
// the running binary lacks, rig-roll sets a rebuild through the same path
// as the Lead's hub_rebuild: the drain, then watch, which starts the build
// once no member, check or merge works in any team.
//
// When it sets one: at once when every team is quiet (nothing runs or
// waits to run); while teams work, only once no check or merge runs or
// waits to run, and at most one self-update in SelfUpdateGap, so the drain
// does not hold the Builders after every merge. A rebuild already set or
// building is left alone, and a head whose build failed is not tried again.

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
	if st.Newer <= 0 || st.Error != "" || st.State == "building" || st.State == "restarting" {
		return false
	}
	s.rmu.Lock()
	failed := s.skipHead != "" && st.Head == s.skipHead
	s.rmu.Unlock()
	if failed {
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
	if s.setRebuild(f.ID, selfBy, true, st.Newer) == nil {
		return false
	}
	s.Hub.SaveSelfUpdate(now)
	s.Hub.Notify()
	return true
}

// cancelled keeps auto mode from setting a cancelled self-update again
// for the same head of the checkout.
func (s *Server) cancelled(p *pendingRebuild) {
	if !p.auto || s.Update == nil {
		return
	}
	head := s.Update.Status().Head
	s.rmu.Lock()
	s.skipHead = head
	s.rmu.Unlock()
}

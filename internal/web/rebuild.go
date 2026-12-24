package web

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/update"
)

// A Lead's hub_rebuild does not build at once: the Lead is in the middle
// of its own turn, and other teams may be working. It is set for later and
// starts once every member of every team has been idle for RebuildSettle,
// once only. It is held in memory, so a restart or a cancel forgets it.
// While it waits it drains the teams: no new stage starts anywhere, the
// running ones finish, and the line goes on after the restart, or at once
// when the rebuild is cancelled or does not start.

type pendingRebuild struct {
	factory string // the factory whose Lead asked, or the self-updating one
	by      string // "the Lead of <name>" or "auto mode", for the page
	cancel  chan struct{}
	// auto marks a self-update of auto mode, bringing newer commits.
	auto  bool
	newer int
	since time.Time // when it was set
}

var errNotYours = errors.New("Only the Lead of the team that works on rig-roll itself can rebuild it.")

func (s *Server) settle() time.Duration {
	if s.RebuildSettle > 0 {
		return s.RebuildSettle
	}
	return 5 * time.Second
}

func (s *Server) poll() time.Duration {
	if s.RebuildPoll > 0 {
		return s.RebuildPoll
	}
	return time.Second
}

func (s *Server) pendingRebuild() *pendingRebuild {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	return s.pending
}

// takePending forgets the rebuild set for later and stops its watcher.
func (s *Server) takePending() *pendingRebuild {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	p := s.pending
	if p != nil {
		s.pending = nil
		close(p.cancel)
	}
	return p
}

// hubRebuild is the Lead's hub_rebuild tool.
func (s *Server) hubRebuild(f *factory.Factory, member string, cancel bool) (string, error) {
	// In the image without a source no Lead can rebuild; say how instead.
	if s.Container && s.Update != nil && !cancel {
		if st := s.Update.Status(); st.Source == "" && st.Error != "" {
			return "", errors.New(st.Error)
		}
	}
	if member != f.Lead() || !f.CanRebuild() || s.Update == nil {
		return "", errNotYours
	}
	if cancel {
		p := s.takePending()
		if p == nil {
			return "No rebuild was set, so there is nothing to cancel.", nil
		}
		s.cancelled(p)
		s.Hub.SetDrain(false)
		return "The rebuild set for later is cancelled. rig-roll keeps running as it is.", nil
	}
	st := s.Update.Status()
	if st.State == "building" || st.State == "restarting" {
		return "rig-roll is already being built. It restarts on its own when the build works; you will get a line when it runs on the new build.", nil
	}
	if st.Error != "" {
		return "", errors.New(st.Error)
	}
	if s.setRebuild(f.ID, "the Lead of "+f.Name, false, 0) == nil {
		return "A rebuild is already set for when the team is idle. hub_rebuild with cancel stops it.", nil
	}
	msg := waitsFor(s.Hub.DrainStages()) + " No new stage starts in any team until then; the stages running now finish first. It starts once no member of any team has worked for a few seconds, and rig-roll then restarts once and the line goes on by itself. Finish your reply now: your own turn counts as working. You get one line when rig-roll runs on the new build, or the build error if it fails. hub_rebuild with cancel stops it, and the line goes on at once."
	if busy := s.Hub.Busy(); len(busy) > 0 {
		msg += "\nWorking now: " + strings.Join(busy, "; ") + "."
	}
	return msg, nil
}

// setRebuild sets a rebuild for later, drains the teams and watches for
// the moment to start it. It returns nil, and does nothing, when a rebuild
// is already set.
func (s *Server) setRebuild(fid, by string, auto bool, newer int) *pendingRebuild {
	s.rmu.Lock()
	if s.pending != nil {
		s.rmu.Unlock()
		return nil
	}
	p := &pendingRebuild{factory: fid, by: by, cancel: make(chan struct{}), auto: auto, newer: newer, since: s.now()}
	s.pending = p
	s.rmu.Unlock()
	s.Hub.SetDrain(true)
	go s.watch(p)
	return p
}

// watch starts the rebuild once every team has been idle long enough.
func (s *Server) watch(p *pendingRebuild) {
	wake, done := s.Hub.Subscribe()
	defer done()
	tick := time.NewTicker(s.poll())
	defer tick.Stop()
	var idle time.Time
	for {
		select {
		case <-p.cancel:
			return
		case <-wake:
		case <-tick.C:
		}
		if p.auto && !s.selfAuto() {
			// Auto mode was switched off: its self-update goes, quietly.
			if s.dropPending(p) {
				s.Hub.SetDrain(false)
				s.Hub.Notify()
			}
			return
		}
		// Busy counts every check and merge too, so a rebuild cuts none.
		if len(s.Hub.Busy()) > 0 {
			idle = time.Time{}
			if p.auto && s.now().Sub(p.since) >= SelfUpdateWait {
				s.giveWay(p)
				return
			}
			continue
		}
		if idle.IsZero() {
			idle = time.Now()
			continue
		}
		if time.Since(idle) < s.settle() {
			continue
		}
		s.rmu.Lock()
		if s.pending != p {
			s.rmu.Unlock()
			return
		}
		s.pending = nil
		s.rmu.Unlock()
		s.start(p)
		return
	}
}

// dropPending forgets p if it is still the rebuild set for later.
func (s *Server) dropPending(p *pendingRebuild) bool {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	if s.pending != p {
		return false
	}
	s.pending = nil
	return true
}

// start leaves the note for after the restart and starts the build.
func (s *Server) start(p *pendingRebuild) {
	fid := p.factory
	s.saveNote(p)
	if err := s.Update.Rebuild(); err != nil {
		s.Hub.DropRebuildNote()
		s.Hub.SetDrain(false)
		why := err.Error()
		if errors.Is(err, update.ErrBusy) {
			why = "rig-roll was already being built, started from the page."
		}
		if p.auto {
			s.tell(fid, "Auto mode's update of rig-roll did not start: "+why+" The running rig-roll is unchanged.")
		} else {
			s.tell(fid, "The rebuild you set did not start: "+why+" The running rig-roll is unchanged.")
		}
		s.Hub.Notify()
		return
	}
	s.Hub.Notify()
	s.follow(p)
}

// saveNote leaves the note the new server reads after the restart.
func (s *Server) saveNote(p *pendingRebuild) {
	if p.auto {
		s.Hub.SaveSelfNote(p.factory, p.newer)
	} else {
		s.Hub.SaveRebuildNote(p.factory)
	}
}

// follow waits for the build. On success the server restarts and the new
// one tells the Lead, or for a self-update writes one line in the team's
// activity; on failure the Lead is told here, once, and auto mode does not
// try that checkout's head again.
func (s *Server) follow(p *pendingRebuild) {
	for {
		st := s.Update.Status()
		switch st.State {
		case "building":
			time.Sleep(s.poll())
			continue
		case "failed":
			s.rmu.Lock()
			s.skipHead = st.Head
			s.rmu.Unlock()
			s.Hub.DropRebuildNote()
			s.Hub.SetDrain(false)
			what := "The rebuild failed"
			if p.auto {
				what = "Auto mode's update of rig-roll failed, and it is not tried again until the checkout's head changes"
			}
			s.tell(p.factory, what+"; the running rig-roll is unchanged. The end of the build's output:\n"+lastLines(st.Output, 15, 1500))
			s.Hub.Notify()
		}
		return
	}
}

// waitsFor is the line about a rebuild that waits: "Rebuild waits for 3
// stages."
func waitsFor(n int) string {
	if n == 0 {
		return "Rebuild is set: no stage is running, so it starts in a few seconds."
	}
	if n == 1 {
		return "Rebuild waits for 1 stage."
	}
	return "Rebuild waits for " + strconv.Itoa(n) + " stages."
}

func (s *Server) tell(fid, text string) {
	if f := s.Hub.Factory(fid); f != nil {
		f.TellLead(text)
	}
}

// lastLines is the end of out: at most n lines and max bytes.
func lastLines(out string, n, max int) string {
	out = strings.TrimSpace(out)
	if out == "" {
		return "(no output)"
	}
	lines := strings.Split(out, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out = strings.Join(lines, "\n")
	if len(out) > max {
		out = out[len(out)-max:]
	}
	return out
}

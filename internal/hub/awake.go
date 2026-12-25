package hub

import "time"

// StayAwake keeps the computer awake while any team works (a member in a
// turn, a check or a merge) or also says so: the owner's phone. It looks
// every `every`, calls hold when a reason starts and the release hold gave
// when none is left. stop ends it and lets go.
//
// A sleeping computer stops every member. A Mac on mains power does not
// sleep with its lid open, but with the lid closed it slept 15 of every 16
// minutes in the night of 2026-12-24 while a team was on auto.
func (h *Hub) StayAwake(every time.Duration, also func() bool, hold func() (release func())) (stop func()) {
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(every)
		defer tick.Stop()
		var release func()
		for {
			busy := len(h.Busy()) > 0 || also()
			if busy && release == nil {
				release = hold()
			} else if !busy && release != nil {
				release()
				release = nil
			}
			select {
			case <-quit:
				if release != nil {
					release()
				}
				return
			case <-tick.C:
			}
		}
	}()
	return func() { close(quit); <-done }
}

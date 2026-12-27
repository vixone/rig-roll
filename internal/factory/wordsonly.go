package factory

import (
	"errors"
	"strings"
)

// SayOnly gives the owner's words about a task to the Lead and moves nothing:
// no restart, no carrying on and no reopening, also on a task that is done or
// stopped. The Board's panel sends so for a task nobody works on.
func (f *Factory) SayOnly(member, text, about string, files []string, marks []int) error {
	if about == "" || member != f.Lead() {
		return errors.New("Only words to the Lead about a task leave it where it is.")
	}
	_, err := f.sayIn(LaneWaiting, member, text, about, files, marks, false, true)
	return err
}

// onlyMark stands behind the task's id in a turn's replyTo, where the Lead's
// answer goes, when the words moved nothing: the answer is then no report of
// the work (lastFrom), in any lane. It goes wherever replyTo goes, so it holds
// after a restart and a cut turn too.
const onlyMark = " only"

// answeringOnly says whether the member's turn answers such words on the task,
// so what it shows there is no report either.
func (m *Member) answeringOnly(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.replyTo == id+onlyMark
}

// replyTask is the task a replyTo shows the answer in, and whether it is an
// answer to such words.
func replyTask(replyTo string) (id string, only bool) { return strings.CutSuffix(replyTo, onlyMark) }

package factory

import "testing"

func TestAScheduledTaskStartsFromTheNewCommits(t *testing.T) {
	s := sending(t, false, live)
	s.on(t, "work")
	theirs := s.theirs(t, "work", "c.txt", "c\n")
	id, err := s.f.RunSchedule(daily(t, s.f))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the task's branch", func() bool { it, ok := s.f.Item(id); return ok && it.Branch != "" })
	if got := item(t, s.f, id).Run.BaseCommit; got != theirs {
		t.Errorf("the task starts from %s, want %s", got, theirs)
	}
}

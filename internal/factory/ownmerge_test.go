package factory

import (
	"context"
	"strings"
	"testing"
)

// watchedStage runs act in a stage of a task during which a member's command
// touched the checkout, and returns what the task then says about it.
func watchedStage(t *testing.T, s *sendTeam, act func()) string {
	t.Helper()
	f := s.f
	id := newTask(f, "Watched")
	f.mu.Lock()
	f.items[id].Run = &Run{}
	f.mu.Unlock()
	before := f.lookAtCheckout(id)
	f.mu.Lock()
	f.checkout.touched = map[string]string{id: "builder"}
	f.mu.Unlock()
	act()
	f.sawCheckout(id, "build", before)
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.items[id].Run.Checkout, "\n")
}

func TestNoWarningForRigRollsOwnMerges(t *testing.T) {
	// branch makes a task's branch with one commit, the checkout staying put.
	branch := func(t *testing.T, s *sendTeam) string {
		git(t, s.dir, "checkout", "-q", "-b", "rig-roll/T-9-other")
		s.mine(t, "theirtask.txt", "x\n")
		git(t, s.dir, "checkout", "-q", "main")
		return "rig-roll/T-9-other"
	}
	merge := func(t *testing.T, s *sendTeam, b string) {
		t.Helper()
		if _, err := s.f.mergeTask("T-9", b); err != nil {
			t.Fatal(err)
		}
	}
	// only says that the warning names these files and nothing of rig-roll's.
	only := func(t *testing.T, got, count, files string) {
		t.Helper()
		if !strings.Contains(got, "("+count+"); changed files: "+files+". rig-roll undid nothing") {
			t.Errorf("want %s of %s, got %q", count, files, got)
		}
	}
	for name, test := range map[string]func(t *testing.T, s *sendTeam){
		"a merge of another task": func(t *testing.T, s *sendTeam) {
			b := branch(t, s)
			if got := watchedStage(t, s, func() { merge(t, s, b) }); got != "" {
				t.Error(got)
			}
		},
		"taken in by moving forward": func(t *testing.T, s *sendTeam) {
			s.on(t, "work")
			theirs := s.theirs(t, "work", "c.txt", "c\n")
			if got := watchedStage(t, s, func() { s.f.takeIn(newTask(s.f, "Next")) }); got != "" {
				t.Error(got)
			}
			if head := git(t, s.dir, "rev-parse", "HEAD"); head != theirs {
				t.Errorf("not taken in: %s", head)
			}
		},
		"taken in by a merge": func(t *testing.T, s *sendTeam) {
			s.on(t, "work")
			theirs := s.theirs(t, "work", "c.txt", "c\n")
			s.mine(t, "mine.txt", "mine\n")
			if got := watchedStage(t, s, func() {
				if err := s.f.takeTheirs(context.Background(), *s.f.sendSetting()); err != nil {
					t.Error(err)
				}
			}); got != "" {
				t.Error(got)
			}
			if !strings.Contains(git(t, s.dir, "rev-list", "HEAD"), theirs) {
				t.Error("not taken in")
			}
		},
		"an own commit before and after": func(t *testing.T, s *sendTeam) {
			b := branch(t, s)
			only(t, watchedStage(t, s, func() {
				s.mine(t, "early.txt", "x\n")
				merge(t, s, b)
			}), "1 new commits, 0 gone", "early.txt")
			git(t, s.dir, "checkout", "-q", "-b", "rig-roll/T-8-more", "rig-roll/T-9-other")
			s.mine(t, "more.txt", "x\n")
			git(t, s.dir, "checkout", "-q", "main")
			only(t, watchedStage(t, s, func() {
				merge(t, s, "rig-roll/T-8-more")
				s.mine(t, "late.txt", "x\n")
			}), "1 new commits, 0 gone", "late.txt")
		},
		"a commit that says it is rig-roll's": func(t *testing.T, s *sendTeam) {
			b := branch(t, s)
			only(t, watchedStage(t, s, func() {
				git(t, s.dir, "-c", "user.name=rig-roll", "-c", "user.email=rig-roll@localhost", "merge", "-q", "--no-ff", "-m", "Merge branch '"+b+"'", b)
			}), "2 new commits, 0 gone", "theirtask.txt")
		},
		"a merge the member made first": func(t *testing.T, s *sendTeam) {
			b := branch(t, s)
			only(t, watchedStage(t, s, func() {
				git(t, s.dir, "merge", "-q", "--no-ff", "--no-edit", b)
				merge(t, s, b)
			}), "2 new commits, 0 gone", "theirtask.txt")
		},
	} {
		t.Run(name, func(t *testing.T) { test(t, sending(t, false, openHeld)) })
	}
}

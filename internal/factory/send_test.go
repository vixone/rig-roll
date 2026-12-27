package factory

import (
	"encoding/pem"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/gittest"
	"rigroll/internal/pirun/pitest"
)

const sendToken = "s3cret-token-of-the-team"

// sendTeam is a team on a checkout with a git address, its key kept as
// hub/clone.go keeps it.
type sendTeam struct {
	dir, bare, home, log string
	f                    *Factory
}

func sending(t *testing.T, ssh bool, open func(*testing.T, Options) *Factory) *sendTeam {
	t.Helper()
	s := &sendTeam{dir: project(t, linear, "analyst:spec", "builder:implement"), home: t.TempDir()}
	s.log = pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}})
	root := t.TempDir()
	s.bare = filepath.Join(root, "app.git")
	git(t, root, "clone", "-q", "--bare", s.dir, s.bare)
	git(t, s.bare, "config", "http.receivepack", "true")
	keys := filepath.Join(s.home, "keys", "test")
	os.MkdirAll(keys, 0o700)
	url := "git@host:app.git"
	if ssh {
		gittest.SSH(t, root)
		key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte(sendToken)})
		os.WriteFile(filepath.Join(keys, "deploy-key"), key, 0o600)
	} else {
		url = gittest.HTTPS(t, root, sendToken) + "/app.git"
		os.WriteFile(filepath.Join(keys, "token"), []byte(sendToken), 0o600)
	}
	git(t, s.dir, "remote", "add", "origin", url)
	s.f = open(t, Options{ID: "test", Name: "Test", Project: s.dir, HubHome: s.home})
	return s
}

func live(t *testing.T, o Options) *Factory {
	t.Helper()
	f, err := Open(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f
}

func openHeld(t *testing.T, o Options) *Factory {
	t.Helper()
	holdEngine = true
	t.Cleanup(func() { holdEngine = false })
	return live(t, o)
}

func (s *sendTeam) on(t *testing.T, branch string) {
	t.Helper()
	if _, err := s.f.SetSendTo(branch); err != nil {
		t.Fatal(err)
	}
}

// at is the commit a branch at the address is on, "" when it has none.
func (s *sendTeam) at(t *testing.T, branch string) string {
	t.Helper()
	return git(t, s.bare, "for-each-ref", "--format=%(objectname)", "refs/heads/"+branch)
}

// theirs commits a file to a branch at the address, as the owner would from
// another computer.
func (s *sendTeam) theirs(t *testing.T, branch, file, text string) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "theirs")
	git(t, s.dir, "clone", "-q", s.bare, d)
	if s.at(t, branch) != "" {
		git(t, d, "checkout", "-q", branch)
	}
	os.WriteFile(filepath.Join(d, file), []byte(text), 0o644)
	git(t, d, "add", file)
	git(t, d, "commit", "-q", "-m", "theirs "+file)
	git(t, d, "push", "-q", "origin", "HEAD:"+branch)
	return git(t, d, "rev-parse", "HEAD")
}

func (s *sendTeam) mine(t *testing.T, file, text string) string {
	t.Helper()
	os.WriteFile(filepath.Join(s.dir, file), []byte(text), 0o644)
	git(t, s.dir, "add", file)
	git(t, s.dir, "commit", "-q", "-m", "mine "+file)
	return git(t, s.dir, "rev-parse", "HEAD")
}

// merge asks for a task and says Yes to its merge. first runs before the
// Yes, when the task has started.
func (s *sendTeam) merge(t *testing.T, first ...func()) string {
	t.Helper()
	s.f.Say("lead", "Change the readme", "")
	d := cardShown(t, s.f, "T-1", "merge")
	for _, do := range first {
		do()
	}
	if err := s.f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the merge", func() bool { return item(t, s.f, "T-1").Ended == EndMerged })
	return git(t, s.dir, "rev-parse", "HEAD")
}

func blocks(t *testing.T, f *Factory, id string) string {
	t.Helper()
	var b strings.Builder
	for _, x := range item(t, f, id).Blocks {
		b.WriteString(x.Text + "\n")
	}
	return b.String()
}

// card is the open card about sending; n counts every one ever made.
func (s *sendTeam) card() (d *Decision, n int) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	for _, it := range s.f.items {
		for _, x := range it.Decisions {
			if x.Kind == "diverged" || x.Kind == "refused" {
				n++
				if x.Answer == "" && !x.Withdrawn {
					c := *x
					d = &c
				}
			}
		}
	}
	return d, n
}

func (s *sendTeam) openCard(t *testing.T, kind string) *Decision {
	t.Helper()
	waitFor(t, "the "+kind+" card", func() bool { d, _ := s.card(); return d != nil && d.Kind == kind })
	d, _ := s.card()
	return d
}

// noKey fails when the key is in any file of the checkout or of the team.
func (s *sendTeam) noKey(t *testing.T) {
	t.Helper()
	for _, root := range []string{s.dir, filepath.Dir(s.log)} {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if data, _ := os.ReadFile(p); strings.Contains(string(data), sendToken) {
				t.Errorf("the key is in %s", p)
			}
			return nil
		})
	}
}

func TestMergedWorkIsSentToTheGitAddress(t *testing.T) {
	for name, ssh := range map[string]bool{"https": false, "ssh": true} {
		t.Run(name, func(t *testing.T) {
			s := sending(t, ssh, live)
			main := s.at(t, "main")
			s.on(t, "work")
			head := s.merge(t)
			waitFor(t, "the send", func() bool { return strings.Contains(blocks(t, s.f, "T-1"), "Sent to work at") })
			if got := s.at(t, "work"); got != head {
				t.Errorf("work is at %q, want %s", got, head)
			}
			if got := s.at(t, "main"); got != main {
				t.Errorf("main at the address moved to %s", got)
			}
			if got := item(t, s.f, "T-1").Summary; got != "Merged into main and sent to work at the git address." {
				t.Errorf("summary: %q", got)
			}
			if v := s.f.SendTo(); v.Branch != "work" || v.Local != "main" || len(v.Waiting) != 0 || v.SSH != ssh {
				t.Errorf("view: %+v", v)
			}
			s.noKey(t)
		})
	}
}

func TestSendingIsOffUntilSetAndAMergeElsewhereIsNotSent(t *testing.T) {
	s := sending(t, false, live)
	if v := s.f.SendTo(); v.Branch != "" || v.Cannot != "" || v.Address == "" {
		t.Errorf("view of a team that sends nothing: %+v", v)
	}
	s.on(t, "work")
	s.f.Say("lead", "Change the readme", "")
	d := cardShown(t, s.f, "T-1", "merge")
	git(t, s.dir, "checkout", "-q", "-b", "side")
	s.f.Answer(d.ID, "yes", "")
	waitFor(t, "the merge", func() bool { return item(t, s.f, "T-1").Ended == EndMerged })
	s.f.sendNow()
	if got := s.at(t, "work") + s.at(t, "side"); got != "" {
		t.Errorf("sent %q", got)
	}
	if got := blocks(t, s.f, "T-1"); !strings.Contains(got, "only main is, and this merge went into side") {
		t.Errorf("blocks: %s", got)
	}
}

// address rewrites the saved URL the team sends to.
func (s *sendTeam) address(u string) {
	s.f.mu.Lock()
	s.f.st.Send.URL = u
	s.f.saveState()
	s.f.mu.Unlock()
}

func TestWorkThatCouldNotBeSentIsSentAfterARestart(t *testing.T) {
	s := sending(t, false, live)
	s.on(t, "work")
	url := s.f.sendSetting().URL
	s.address("https://127.0.0.1:1/app.git")
	head := s.merge(t)
	waitFor(t, "why it waits", func() bool { return strings.Contains(s.f.SendTo().Why, "cannot reach") })
	if _, n := s.card(); n != 0 {
		t.Error("an address that cannot be reached got a card")
	}
	s.f.Close()
	s.f = openHeld(t, Options{ID: "test", Name: "Test", Project: s.dir, HubHome: s.home})
	if v := s.f.SendTo(); strings.Join(v.Waiting, " ") != "T-1" {
		t.Fatalf("waiting after the restart: %+v", v)
	}
	s.address(url)
	s.f.sendNow()
	if got := s.at(t, "work"); got != head {
		t.Errorf("work is at %q, want %s", got, head)
	}
}

func TestNewCommitsAreTakenInBeforeATaskStarts(t *testing.T) {
	s := sending(t, false, openHeld)
	s.on(t, "work")
	take := func(t *testing.T) string {
		id := newTask(s.f, "Next")
		s.f.takeIn(id)
		return blocks(t, s.f, id)
	}
	head := func() string { return git(t, s.dir, "rev-parse", "HEAD") }
	before := head()
	if got := take(t); strings.Contains(got, "git address") || head() != before {
		t.Errorf("no branch there yet: %s", got)
	}
	theirs := s.theirs(t, "work", "README.md", "from the owner\n")
	os.WriteFile(filepath.Join(s.dir, "README.md"), []byte("not committed\n"), 0o644)
	if got := take(t); !strings.Contains(got, "were not taken in") || head() != before {
		t.Errorf("uncommitted changes: %s", got)
	}
	if data, _ := os.ReadFile(filepath.Join(s.dir, "README.md")); string(data) != "not committed\n" {
		t.Errorf("the uncommitted change is now %q", data)
	}
	git(t, s.dir, "checkout", "-q", "README.md")
	if got := take(t); !strings.Contains(got, "Took in the new commits") || head() != theirs {
		t.Errorf("fast forward: %s", got)
	}

	url := s.f.sendSetting().URL
	s.f.st.Send.URL = "https://127.0.0.1:1/app.git"
	if got := take(t); !strings.Contains(got, "were not taken in") || !strings.Contains(got, "Git said") || head() != theirs {
		t.Errorf("no connection: %s", got)
	}
	s.f.st.Send.URL = url

	git(t, s.dir, "checkout", "-q", "-b", "side")
	s.theirs(t, "work", "c.txt", "c\n")
	if got := take(t); !strings.Contains(got, "The checkout is on side") || head() != theirs {
		t.Errorf("another branch: %s", got)
	}
	git(t, s.dir, "checkout", "-q", "main")

	mine := s.mine(t, "mine.txt", "mine\n")
	if got := take(t); !strings.Contains(got, "Both sides have new commits") || head() != mine {
		t.Errorf("both sides: %s", got)
	}
	s.openCard(t, "diverged")
	take(t)
	if _, n := s.card(); n != 1 {
		t.Errorf("%d cards", n)
	}
}

func TestATaskStartsFromTheNewCommits(t *testing.T) {
	for name, start := range map[string]func(t *testing.T, s *sendTeam){
		"asked for": func(t *testing.T, s *sendTeam) { s.f.Say("lead", "Change the readme", "") },
		"moved by hand": func(t *testing.T, s *sendTeam) {
			id := newTask(s.f, "Change the readme")
			hand(t, s.f, id, "build", HandMove{})
		},
		"by a schedule": func(t *testing.T, s *sendTeam) {
			if _, err := s.f.RunSchedule(daily(t, s.f)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			open := live
			if name == "moved by hand" {
				open = openHeld
			}
			s := sending(t, false, open)
			s.on(t, "work")
			theirs := s.theirs(t, "work", "c.txt", "c\n")
			start(t, s)
			waitFor(t, "the task's branch", func() bool { it, ok := s.f.Item("T-1"); return ok && it.Branch != "" })
			if got := item(t, s.f, "T-1").Run.BaseCommit; got != theirs {
				t.Errorf("the task starts from %s, want %s", got, theirs)
			}
		})
	}
}

// diverge puts a commit on each side and lets rig-roll find it out.
func (s *sendTeam) diverge(t *testing.T, file, text string) (theirs, mine string) {
	t.Helper()
	s.on(t, "work")
	mine = s.merge(t, func() { theirs = s.theirs(t, "work", file, text) })
	s.openCard(t, "diverged")
	return theirs, mine
}

func (s *sendTeam) has(t *testing.T, branch string, commits ...string) {
	t.Helper()
	all := git(t, s.bare, "rev-list", branch)
	for _, c := range commits {
		if !strings.Contains(all, c) {
			t.Errorf("%s at the address has no %s", branch, c)
		}
	}
}

func TestNewCommitsOnBothSidesGetOneCard(t *testing.T) {
	t.Run("yes merges and sends", func(t *testing.T) {
		s := sending(t, false, live)
		theirs, mine := s.diverge(t, "c.txt", "c\n")
		if s.at(t, "work") != theirs || git(t, s.dir, "rev-parse", "HEAD") != mine {
			t.Fatal("something changed before the answer")
		}
		s.f.sendNow()
		s.f.sendNow()
		d, n := s.card()
		if n != 1 {
			t.Fatalf("%d cards", n)
		}
		s.f.mu.Lock()
		for _, a := range []string{"no", "other"} {
			if s.f.leadMayAnswer(d, a, true) == nil {
				t.Errorf("the Lead may answer %s", a)
			}
		}
		may := s.f.leadMayAnswer(d, "yes", true)
		s.f.mu.Unlock()
		if may != nil {
			t.Errorf("the Lead may not say yes: %v", may)
		}
		later := s.mine(t, "later.txt", "later\n")
		if err := s.f.Answer(d.ID, "yes", ""); err != nil {
			t.Fatal(err)
		}
		s.has(t, "work", theirs, mine, later)
		if d, _ := s.card(); d != nil {
			t.Error("the card is still open")
		}
		if got := blocks(t, s.f, "T-1"); !strings.Contains(got, "Sent to work at") {
			t.Errorf("blocks: %s", got)
		}
	})
	t.Run("a clash keeps the card", func(t *testing.T) {
		s := sending(t, false, live)
		theirs, mine := s.diverge(t, "README.md", "from the owner\n")
		d, _ := s.card()
		if err := s.f.Answer(d.ID, "yes", ""); err == nil || !strings.Contains(err.Error(), "The card stays open") {
			t.Errorf("yes: %v", err)
		}
		if s.at(t, "work") != theirs || git(t, s.dir, "rev-parse", "HEAD") != mine || git(t, s.dir, "status", "--porcelain", "--untracked-files=no") != "" {
			t.Error("the clash changed something")
		}
		if d, _ := s.card(); d == nil {
			t.Error("the card is gone")
		}
	})
	t.Run("no turns it off", func(t *testing.T) {
		s := sending(t, false, live)
		theirs, mine := s.diverge(t, "c.txt", "c\n")
		d, _ := s.card()
		if err := s.f.Answer(d.ID, "no", ""); err != nil {
			t.Fatal(err)
		}
		if s.f.sendSetting() != nil || s.at(t, "work") != theirs || git(t, s.dir, "rev-parse", "HEAD") != mine {
			t.Error("no did not just turn it off")
		}
		if got := blocks(t, s.f, "T-1"); !strings.Contains(got, "Not sent") {
			t.Errorf("blocks: %s", got)
		}
	})
	t.Run("other names a branch", func(t *testing.T) {
		s := sending(t, false, live)
		theirs, mine := s.diverge(t, "c.txt", "c\n")
		d, _ := s.card()
		for _, bad := range []string{"a b", "ghp_0123456789abcdefghijklmnopqrstuvwx"} {
			if err := s.f.Answer(d.ID, "other", bad); err == nil {
				t.Errorf("%q was taken", bad)
			}
		}
		if err := s.f.Answer(d.ID, "other", "team"); err != nil {
			t.Fatal(err)
		}
		if s.at(t, "work") != theirs || s.at(t, "team") != mine || s.f.SendTo().Branch != "team" {
			t.Errorf("work %s team %s", s.at(t, "work"), s.at(t, "team"))
		}
		if got := blocks(t, s.f, "T-1"); strings.Contains(got, "ghp_") {
			t.Error("the token is on the task")
		}
	})
}

func TestARefusedPushGetsACardOnlyTheOwnerAnswers(t *testing.T) {
	s := sending(t, false, live)
	key := filepath.Join(s.home, "keys", "test", "token")
	os.WriteFile(key, []byte("s3cret-wrong-token-here"), 0o600)
	s.on(t, "work")
	head := s.merge(t)
	d := s.openCard(t, "refused")
	if all := d.Question + strings.Join(d.Evidence, " "); strings.Contains(all, "s3cret") {
		t.Errorf("the key is on the card: %s", all)
	}
	s.f.mu.Lock()
	lead := s.f.leadMayAnswer(d, "yes", true)
	s.f.mu.Unlock()
	if lead == nil || !ownerKeeps(d.Kind) {
		t.Error("the Lead may answer it")
	}
	if err := s.f.Answer(d.ID, "yes", ""); err == nil {
		t.Error("yes worked with the wrong key")
	}
	// Other merged work goes on, and there is no second card.
	later := s.mine(t, "later.txt", "later\n")
	s.f.sendNow()
	if _, n := s.card(); n != 1 || s.at(t, "work") != "" {
		t.Fatalf("%d cards, work %q", n, s.at(t, "work"))
	}
	// A new key: what waits goes out and the card is closed.
	os.WriteFile(key, []byte(sendToken), 0o600)
	s.f.sendNow()
	s.has(t, "work", head, later)
	if d, _ := s.card(); d != nil {
		t.Error("the card is still open")
	}
	s.noKey(t)
}

// A restored team has its setting but no origin and no key: it says so, the
// merge goes through and the work waits.
func TestNoOriginOrNoKeyKeepsTheWorkAsNotSent(t *testing.T) {
	s := sending(t, false, live)
	s.on(t, "work")
	key := filepath.Join(s.home, "keys", "test", "token")
	url := git(t, s.dir, "remote", "get-url", "origin")
	s.f.takeIn("") // the team notes that it has a key of its own
	os.Remove(key)
	git(t, s.dir, "remote", "remove", "origin")
	if v := s.f.SendTo(); !strings.Contains(v.Why, "no git address") {
		t.Errorf("no origin: %+v", v)
	}
	head := s.merge(t)
	says := func(what string) {
		t.Helper()
		s.f.sendNow()
		v := s.f.SendTo()
		if !strings.Contains(v.Why, what) || strings.Join(v.Waiting, " ") != "T-1" || s.at(t, "work") != "" {
			t.Errorf("view: %+v", v)
		}
	}
	says("no git address")
	git(t, s.dir, "remote", "add", "origin", url)
	says("access token is missing")
	if got := blocks(t, s.f, "T-1"); !strings.Contains(got, "Not sent yet.") {
		t.Errorf("blocks: %s", got)
	}
	os.WriteFile(key, []byte(sendToken), 0o600)
	s.f.sendNow()
	if got := s.at(t, "work"); got != head {
		t.Errorf("work is at %q, want %s", got, head)
	}
}

func TestEachAnswerToARefusedPush(t *testing.T) {
	refused := func(t *testing.T) (s *sendTeam, hook, head, id string) {
		s = sending(t, false, live)
		hook = filepath.Join(s.bare, "hooks", "update")
		os.MkdirAll(filepath.Dir(hook), 0o755)
		os.WriteFile(hook, []byte("#!/bin/sh\n[ \"$1\" != refs/heads/work ]\n"), 0o755)
		s.on(t, "work")
		head = s.merge(t)
		return s, hook, head, s.openCard(t, "refused").ID
	}
	answer := func(t *testing.T, s *sendTeam, id, verdict, text string) {
		t.Helper()
		if err := s.f.Answer(id, verdict, text); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("yes tries again", func(t *testing.T) {
		s, hook, head, id := refused(t)
		os.Remove(hook)
		answer(t, s, id, "yes", "")
		s.has(t, "work", head)
	})
	t.Run("no turns it off", func(t *testing.T) {
		s, _, head, id := refused(t)
		answer(t, s, id, "no", "")
		if s.f.sendSetting() != nil || s.at(t, "work") != "" || git(t, s.dir, "rev-parse", "HEAD") != head {
			t.Error("no did not just turn it off")
		}
	})
	t.Run("other names a branch", func(t *testing.T) {
		s, _, head, id := refused(t)
		answer(t, s, id, "other", "team")
		s.has(t, "team", head)
		if v := s.f.SendTo(); len(v.Waiting) != 0 {
			t.Errorf("still waiting: %v", v.Waiting)
		}
		if d, _ := s.card(); d != nil || s.at(t, "work") != "" {
			t.Errorf("card %v, work %q", d, s.at(t, "work"))
		}
	})
}

func TestAHeldTeamSendsNothingUntilReleased(t *testing.T) {
	s := sending(t, false, live)
	s.on(t, "work")
	url := s.f.sendSetting().URL
	s.address("https://127.0.0.1:1/app.git")
	head := s.merge(t)
	waitFor(t, "why it waits", func() bool { return strings.Contains(s.f.SendTo().Why, "cannot reach") })
	s.f.Close()
	if _, err := SetHeld(s.dir, true); err != nil {
		t.Fatal(err)
	}
	s.f = live(t, Options{ID: "test", Name: "Test", Project: s.dir, HubHome: s.home})
	s.address(url)
	s.f.sendNow()
	s.f.takeIn("")
	if v := s.f.SendTo(); s.at(t, "work") != "" || !strings.Contains(v.Why, HeldSaid("test")) || strings.Join(v.Waiting, " ") != "T-1" {
		t.Fatalf("held: work %q, view %+v", s.at(t, "work"), v)
	}
	s.f.Release()
	waitFor(t, "the send", func() bool { return s.at(t, "work") == head })
}

// A card about sending is named the same on the phone as on the page.
func TestASendingCardOnThePhone(t *testing.T) {
	s := sending(t, false, live)
	os.WriteFile(filepath.Join(s.home, "keys", "test", "token"), []byte("s3cret-wrong-token-here"), 0o600)
	s.on(t, "work")
	s.merge(t)
	d := s.openCard(t, "refused")
	for _, c := range s.f.PhoneCards() {
		if c.ID != d.ID {
			continue
		}
		if c.Kind != "Not sent" || !c.Words || strings.Contains(strings.Join(c.Facts, " "), "s3cret") {
			t.Errorf("on the phone: %+v", c)
		}
		return
	}
	t.Error("the card does not go to the phone")
}

// The owner names another branch while a push runs: the tasks still wait for
// that one.
func TestABranchChangedDuringAPushStillGetsTheWork(t *testing.T) {
	s := sending(t, false, live)
	at := t.TempDir()
	pushing, release := filepath.Join(at, "pushing"), filepath.Join(at, "release")
	hook := filepath.Join(s.bare, "hooks", "pre-receive")
	os.MkdirAll(filepath.Dir(hook), 0o755)
	os.WriteFile(hook, []byte("#!/bin/sh\ntouch '"+pushing+"'\nwhile [ ! -f '"+release+"' ]; do sleep 0.1; done\n"), 0o755)
	t.Cleanup(func() { os.WriteFile(release, nil, 0o600) })
	s.on(t, "work")
	head := s.merge(t)
	waitFor(t, "the push", func() bool { _, err := os.Stat(pushing); return err == nil })
	s.on(t, "team")
	os.WriteFile(release, nil, 0o600)
	waitFor(t, "the send to the new branch", func() bool { return s.at(t, "team") == head })
	waitFor(t, "both notes", func() bool {
		got := blocks(t, s.f, "T-1")
		return strings.Contains(got, "Sent to work at") && strings.Contains(got, "Sent to team at")
	})
}

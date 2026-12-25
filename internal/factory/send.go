package factory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"rigroll/internal/worktree"
)

// "Send merged work to": the checkout's branch is sent to a branch at the
// project's git address after each merge, and new commits there are taken in
// before a new task starts. Nothing is ever forced. Locks, in this order:
// netMu (one talk with the address at a time), gitMu (one change of the
// checkout's branch), f.mu.

// Send is the setting while it is on, with what still waits to go.
type Send struct {
	URL    string     `json:"url"`
	Local  string     `json:"local"`  // the checkout's branch that is sent
	Branch string     `json:"branch"` // the branch at the address
	Tasks  []SendTask `json:"tasks,omitempty"`
	Why    string     `json:"why,omitempty"` // why they wait
	// Key is that the team had a key of its own: without the file nothing
	// is sent with the owner's own git setup in its place.
	Key bool `json:"key,omitempty"`
}

// SendTask is a merged task that has not been sent: it is merged once the
// checkout's branch holds Tip, its own branch's last commit.
type SendTask struct {
	Task string `json:"task"`
	Tip  string `json:"tip"`
}

type sender struct {
	netMu, gitMu sync.Mutex
	wake         chan struct{}
	ctx          context.Context // ends when the team closes
}

var sendEvery = 5 * time.Minute // how often what waits is tried again

const (
	pushLimit  = 10 * time.Minute
	fetchLimit = 2 * time.Minute
)

func (f *Factory) initSend() {
	ctx, cancel := context.WithCancel(context.Background())
	f.send.ctx, f.send.wake = ctx, make(chan struct{}, 1)
	go func() { <-f.closed; cancel() }()
}

// sendLoop sends what waits: at the start, after a merge and every few minutes.
func (f *Factory) sendLoop() {
	defer f.engine.Done()
	for {
		f.sendNow()
		select {
		case <-f.closed:
			return
		case <-f.send.wake:
		case <-time.After(sendEvery):
		}
	}
}

func (f *Factory) kickSend() {
	select {
	case f.send.wake <- struct{}{}:
	default:
	}
}

// sendSetting is a copy of the setting, or nil when sending is off.
func (f *Factory) sendSetting() *Send {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.st.Send == nil {
		return nil
	}
	s := *f.st.Send
	s.Tasks = slices.Clone(s.Tasks)
	return &s
}

// stillSet says whether the setting is still the one s was read from. Call
// with f.mu held.
func (f *Factory) stillSet(s Send) bool {
	return f.st.Send != nil && f.st.Send.URL == s.URL && f.st.Send.Local == s.Local && f.st.Send.Branch == s.Branch
}

// talk is the one way to the git address: every fetch and push starts here.
// It says why there can be none. Call without f.mu held.
func (f *Factory) talk(s Send) (a worktree.Address, acc worktree.Access, err error) {
	if f.Held() {
		err = f.errHeld()
		return
	}
	if a, err = worktree.ParseAddress(s.URL); err != nil {
		return
	}
	// A restored team has no origin and no key: both are the owner's to give.
	if _, err = worktree.OriginAddress(f.Project); err != nil {
		return
	}
	acc = f.gitAccess(a)
	has := acc.TokenFile != "" || acc.KeyFile != ""
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case has && f.st.Send != nil && !f.st.Send.Key:
		f.st.Send.Key = true
		f.saveState()
	case !has && s.Key && a.SSH:
		err = errors.New("The team's deploy key is missing, so nothing is sent. Give a new key in Settings.")
	case !has && s.Key:
		err = errors.New("The team's access token is missing, so nothing is sent. Give a new key in Settings.")
	}
	return
}

// gitAccess is the team's stored key for a (hub/clone.go keeps it); without
// one the owner's own git setup is used.
func (f *Factory) gitAccess(a worktree.Address) (acc worktree.Access) {
	if f.opt.HubHome == "" {
		return
	}
	dir, err := filepath.Abs(filepath.Join(f.opt.HubHome, "keys", f.opt.ID))
	if err != nil {
		return
	}
	there := func(name string) string {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return ""
		}
		return filepath.Join(dir, name)
	}
	if !a.SSH {
		acc.TokenFile = there("token")
	} else if key := there("deploy-key"); key != "" {
		acc.KeyFile, acc.KnownHosts = key, filepath.Join(dir, "known_hosts")
	}
	return
}

// mergeTask merges a task's branch into the checkout. It is noted as work to
// send first, so a stop in between loses nothing. into is the branch the
// checkout is on.
func (f *Factory) mergeTask(id, branch string) (into string, err error) {
	f.send.gitMu.Lock()
	defer f.send.gitMu.Unlock()
	into, _ = worktree.Current(f.Project)
	f.mu.Lock()
	if s := f.st.Send; s != nil && s.Local == into {
		if tip, err := worktree.Head(f.Project, branch); err == nil {
			s.Tasks = append(slices.DeleteFunc(s.Tasks, func(t SendTask) bool { return t.Task == id }), SendTask{id, tip})
			f.saveState()
		}
	}
	f.mu.Unlock()
	if err = worktree.Merge(f.Project, branch); err != nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		if s := f.st.Send; s != nil {
			s.Tasks = slices.DeleteFunc(s.Tasks, func(t SendTask) bool { return t.Task == id })
			f.saveState()
		}
	}
	return into, err
}

// sentWords ends the line that says a task was merged into base. Call with
// f.mu held.
func (f *Factory) sentWords(base string) string {
	s := f.st.Send
	switch {
	case s == nil:
		return "Nothing was pushed."
	case s.Local != base:
		return fmt.Sprintf("It is not sent to the git address: only %s is, and this merge went into %s.", s.Local, base)
	}
	return fmt.Sprintf("Next it is sent to %s at %s.", s.Branch, s.URL)
}

// sendNote adds rig-roll's own line to a task. Call with f.mu held.
func (f *Factory) sendNote(id, text string) *Item {
	it := f.items[id]
	if it != nil {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
		f.saveItem(it)
	}
	return it
}

// push sends the checkout's branch, as it is, to the branch in s, and notes
// on the merged tasks that they went. netMu is held.
func (f *Factory) push(ctx context.Context, s Send) error {
	a, acc, err := f.talk(s)
	if err != nil {
		return err
	}
	// Under gitMu no merge is half way: a task not in the branch was not merged.
	f.send.gitMu.Lock()
	head, err := worktree.Head(f.Project, s.Local)
	var merged []SendTask
	var was *Send // the setting this push is for
	if err == nil {
		f.mu.Lock()
		was = f.st.Send
		if f.st.Send != nil && f.st.Send.Local == s.Local {
			f.st.Send.Tasks = slices.DeleteFunc(f.st.Send.Tasks, func(t SendTask) bool { return !worktree.Contains(f.Project, head, t.Tip) })
			merged = slices.Clone(f.st.Send.Tasks)
			f.saveState()
		}
		f.mu.Unlock()
	}
	f.send.gitMu.Unlock()
	if err != nil {
		return fmt.Errorf("The checkout has no branch %s any more.", s.Local)
	}
	err = worktree.Push(ctx, f.Project, a, acc, head, s.Branch)
	var re *worktree.RemoteError
	if errors.As(err, &re) && re.Kind == worktree.Rejected {
		// The branch there may hold all of it already.
		theirs, ferr := worktree.Fetch(ctx, f.Project, a, acc, s.Branch)
		if ferr != nil {
			return ferr
		}
		if theirs != "" && worktree.Contains(f.Project, theirs, head) {
			err = nil
		}
	}
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.st.Send == nil {
		return nil
	}
	// Set to another branch meanwhile: these still wait for that one.
	if f.st.Send == was {
		f.st.Send.Why = ""
		f.st.Send.Tasks = slices.DeleteFunc(f.st.Send.Tasks, func(t SendTask) bool { return slices.Contains(merged, t) })
	}
	for _, t := range merged {
		if it := f.sendNote(t.Task, fmt.Sprintf("Sent to %s at %s.", s.Branch, s.URL)); it != nil && strings.HasPrefix(it.Summary, "Merged into ") {
			it.Summary = fmt.Sprintf("Merged into %s and sent to %s at the git address.", s.Local, s.Branch)
			f.saveItem(it)
		}
	}
	f.saveState()
	f.changed()
	return nil
}

// whyNotSent is a failed push in plain words.
func whyNotSent(err error) string {
	var re *worktree.RemoteError
	if !errors.As(err, &re) {
		return sentence(err.Error())
	}
	switch re.Kind {
	case worktree.Unreachable:
		return "rig-roll cannot reach the git address. It tries again every few minutes. " + re.Error()
	case worktree.Rejected:
		return "The branch at the address has commits the checkout does not have."
	}
	return "The git address refused it. " + re.Error()
}

// sendNow sends what waits, when there is something to send or a card that
// may be settled by now.
func (f *Factory) sendNow() {
	f.send.netMu.Lock()
	defer f.send.netMu.Unlock()
	s := f.sendSetting()
	f.mu.Lock()
	_, card := f.sendCard()
	idle := s == nil || card != nil && card.doing || card == nil && len(s.Tasks) == 0
	f.mu.Unlock()
	if idle {
		return
	}
	ctx, cancel := context.WithTimeout(f.send.ctx, pushLimit)
	defer cancel()
	err := f.push(ctx, *s)
	if f.send.ctx.Err() != nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, card := f.sendCard(); !f.stillSet(*s) || card != nil && card.doing {
		return
	}
	if err == nil {
		f.dropSendCard("it was sent meanwhile")
		return
	}
	var re *worktree.RemoteError
	remote := errors.As(err, &re)
	why := whyNotSent(err)
	if f.st.Send.Why == "" && (!remote || re.Kind == worktree.Unreachable) {
		for _, t := range f.st.Send.Tasks {
			f.sendNote(t.Task, "Not sent yet. "+why)
		}
	}
	f.st.Send.Why = why
	f.saveState()
	switch {
	case !remote || re.Kind == worktree.Unreachable:
	case re.Kind == worktree.Rejected:
		f.askSend("diverged", *s, "")
	default:
		f.askSend("refused", *s, re.Said)
	}
	f.changed()
}

// sendCard is the open card about sending, if there is one. Call with f.mu
// held.
func (f *Factory) sendCard() (*Item, *Decision) {
	for _, it := range f.items {
		for _, d := range it.Decisions {
			if (d.Kind == "diverged" || d.Kind == "refused") && d.Answer == "" && !d.Withdrawn {
				return it, d
			}
		}
	}
	return nil, nil
}

// dropSendCard closes the card about sending, which needs no answer any
// more. Call with f.mu held.
func (f *Factory) dropSendCard(why string) {
	it, d := f.sendCard()
	if d == nil {
		return
	}
	d.Withdrawn, d.Used, d.By, d.Text, d.To = true, true, "rig-roll", why, ""
	f.setState(it, "done")
	it.Summary = "Closed: " + why + "."
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: it.Summary, At: now()})
	f.saveItem(it)
	f.changed()
}

// askSend raises the card about sending, unless it is open already. Call
// with f.mu held.
func (f *Factory) askSend(kind string, s Send, said string) {
	if _, d := f.sendCard(); d != nil {
		if d.Kind == kind || d.doing {
			return
		}
		f.dropSendCard("what stops the sending has changed")
	}
	off := "No turns sending off. The merged work stays in the checkout."
	other := "Other: write another branch name, and the work is sent there instead."
	d := &Decision{Kind: kind}
	if kind == "diverged" {
		d.Question = fmt.Sprintf("Both sides have new commits on %s. Merge theirs on this computer and send?", s.Branch)
		d.Evidence = []string{
			fmt.Sprintf("The branch %s at %s has commits that %s in the checkout does not have, and the checkout has commits that are not there. Nothing was changed on either side, and the team goes on working.", s.Branch, s.URL, s.Local),
			fmt.Sprintf("Yes merges their commits into %s in the checkout, with a merge commit, and sends the result. If they clash, or uncommitted changes are in the way, nothing changes and this card stays.", s.Local),
			off, other,
		}
	} else {
		d.Question = fmt.Sprintf("The git address did not take the merged work for %s. Try again?", s.Branch)
		d.Evidence = []string{
			fmt.Sprintf("rig-roll could not send %s to %s at %s. Nothing was changed there, and the team goes on working.", s.Local, s.Branch, s.URL),
			"Git said: " + said,
			"Yes tries again. If the key may not write, allow that at the server first, or give a new key.",
			off, other,
		}
	}
	id := f.nextID("C")
	f.saveState() // so that a crash now does not give the id out twice
	it := &Item{ID: id, Kind: "team", Member: f.def.Foreman, Title: "Sending to the git address", State: "open", Created: now()}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: d.Question, At: now()})
	f.items[id] = it
	f.raiseCard(it, d)
}

// settleWith is the answer that shows whether the Lead can settle a card of
// this kind: on new commits on both sides it may only say Yes.
func settleWith(kind string) string {
	if kind == "diverged" {
		return "yes"
	}
	return "no"
}

var tokenLike = regexp.MustCompile(`^(ghp_|gho_|ghs_|github_pat_|glpat-)|[A-Za-z0-9_]{32,}|PRIVATE KEY`)

// sendAnswer carries out an answer on the card about sending and says what
// came of it. An error means the card stays open. Called without f.mu held.
func (f *Factory) sendAnswer(kind, answer, text string) (string, error) {
	f.send.netMu.Lock()
	defer f.send.netMu.Unlock()
	s := f.sendSetting()
	if s == nil {
		return "Sending is off.", nil
	}
	switch answer {
	case "no":
		f.mu.Lock()
		defer f.mu.Unlock()
		f.sendOff()
		return "Sending is off. The merged work stays in the checkout.", nil
	case "other":
		if tokenLike.MatchString(text) {
			return "", errors.New("That looks like a key or a token. Write a branch name here; a new key goes in \"Give a new key\"")
		}
		if err := worktree.CheckBranchName(text); err != nil {
			return "", err
		}
	}
	ctx, cancel := context.WithTimeout(f.send.ctx, pushLimit)
	defer cancel()
	to := *s
	if answer == "other" {
		to.Branch = text
	}
	err := error(nil)
	if answer == "yes" && kind == "diverged" {
		err = f.takeTheirs(ctx, *s)
	}
	if err == nil {
		err = f.push(ctx, to)
	}
	if err != nil {
		f.kickSend() // what stops it may be something else by now
		return "", errors.New(whyNotSent(err))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stillSet(*s) {
		f.st.Send.Branch, f.st.Send.Why = to.Branch, ""
		f.saveState()
	}
	return fmt.Sprintf("Sent to %s at %s.", to.Branch, to.URL), nil
}

// takeTheirs merges the commits of the branch at the address into the
// checkout's branch. netMu is held.
func (f *Factory) takeTheirs(ctx context.Context, s Send) error {
	a, acc, err := f.talk(s)
	if err != nil {
		return err
	}
	theirs, err := worktree.Fetch(ctx, f.Project, a, acc, s.Branch)
	if err != nil || theirs == "" {
		return err
	}
	f.send.gitMu.Lock()
	defer f.send.gitMu.Unlock()
	if cur, _ := worktree.Current(f.Project); cur != s.Local {
		return fmt.Errorf("The checkout is on %s. Check out %s, then answer again", cur, s.Local)
	}
	if head, err := worktree.Head(f.Project, s.Local); err == nil && worktree.Contains(f.Project, head, theirs) {
		return nil
	}
	return worktree.MergeCommit(f.Project, theirs, s.Branch+" from the git address")
}

// takeIn brings new commits of the branch at the address into the checkout
// before task id starts, when that only moves it forward. When it cannot,
// the checkout stays as it is and the task says why. Called without f.mu held.
func (f *Factory) takeIn(id string) {
	if !f.git {
		return
	}
	f.send.netMu.Lock()
	defer f.send.netMu.Unlock()
	s := f.sendSetting()
	if s == nil {
		return
	}
	say := func(text string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.sendNote(id, text)
	}
	not := fmt.Sprintf("New commits on %s at the git address were not taken in, so the task starts from what the checkout has. ", s.Branch)
	a, acc, err := f.talk(*s)
	if err != nil {
		say(not + sentence(err.Error()))
		return
	}
	if cur, _ := worktree.Current(f.Project); cur != s.Local {
		say(not + fmt.Sprintf("The checkout is on %s, and only %s is sent and taken in.", cur, s.Local))
		return
	}
	ctx, cancel := context.WithTimeout(f.send.ctx, fetchLimit)
	defer cancel()
	theirs, err := worktree.Fetch(ctx, f.Project, a, acc, s.Branch)
	if f.send.ctx.Err() != nil {
		return
	}
	if err != nil {
		say(not + sentence(err.Error()))
		return
	}
	if theirs == "" {
		return
	}
	f.send.gitMu.Lock()
	head, err := worktree.Head(f.Project, s.Local)
	old := err == nil && worktree.Contains(f.Project, head, theirs)
	diverged := false
	if err == nil && !old {
		if err = worktree.Forward(f.Project, theirs); err != nil {
			diverged = !worktree.Contains(f.Project, theirs, head)
		}
	}
	f.send.gitMu.Unlock()
	switch {
	case old:
	case diverged:
		say(not + "Both sides have new commits.")
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.stillSet(*s) {
			f.askSend("diverged", *s, "")
		}
	case err != nil:
		say(not + sentence(err.Error()))
	default:
		say(fmt.Sprintf("Took in the new commits on %s at the git address before starting.", s.Branch))
	}
}

// takeInBeforeMove is takeIn for a move by hand that starts task id.
func (f *Factory) takeInBeforeMove(id, to string) {
	f.mu.Lock()
	it := f.items[id]
	to = f.laneNamed(to)
	starts := f.st.Send != nil && it != nil && it.Kind == "conversation" && !started(it) && it.Branch == "" &&
		(workLane(to) || to == LaneLead)
	f.mu.Unlock()
	if starts {
		f.takeIn(id)
	}
}

// sendOff turns sending off. Call with f.mu held.
func (f *Factory) sendOff() {
	if f.st.Send == nil {
		return
	}
	for _, t := range f.st.Send.Tasks {
		f.sendNote(t.Task, "Not sent: sending to the git address was turned off.")
	}
	f.st.Send = nil
	f.saveState()
	f.changed()
}

// SetSendTo turns "Send merged work to" on, to a branch at the project's git
// address, or off with "". Only the owner's word reaches it (web/actions.go).
// It says what is set now.
func (f *Factory) SetSendTo(branch string) (string, error) {
	branch = strings.TrimSpace(branch)
	var on *Send
	if branch != "" {
		if !f.git {
			return "", errors.New("The project folder is not a git repository, so there is nothing to send.")
		}
		if err := worktree.CheckBranchName(branch); err != nil {
			return "", err
		}
		a, err := worktree.OriginAddress(f.Project)
		if err != nil {
			return "", err
		}
		local, err := worktree.Current(f.Project)
		if err != nil || !worktree.BranchExists(f.Project, local) {
			return "", errors.New("The checkout is not on a branch, so there is nothing to send. Check one out first.")
		}
		acc := f.gitAccess(a)
		on = &Send{URL: a.URL, Local: local, Branch: branch, Key: acc.TokenFile != "" || acc.KeyFile != ""}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, d := f.sendCard(); d != nil && d.doing {
		return "", errors.New("The answer to the card about sending is being carried out. Try again when it is done.")
	}
	f.dropSendCard("the setting was changed")
	if on == nil {
		f.sendOff()
		return "Sending is off.", nil
	}
	if was := f.st.Send; was != nil && was.Local == on.Local {
		on.Tasks = was.Tasks
	}
	f.st.Send = on
	f.saveState()
	f.changed()
	f.kickSend()
	return fmt.Sprintf("Merged work on %s is sent to %s at %s.", on.Local, on.Branch, on.URL), nil
}

// SendView is the setting as the page shows it.
type SendView struct {
	Address string   `json:"address"`          // the git address
	Branch  string   `json:"branch"`           // "" while sending is off
	Local   string   `json:"local"`            // the checkout's branch
	Waiting []string `json:"waiting"`          // tasks not sent yet
	Why     string   `json:"why,omitempty"`    // why they wait
	Cannot  string   `json:"cannot,omitempty"` // why it cannot be turned on
	SSH     bool     `json:"ssh"`
}

// SendTo is the setting, and whether it can be turned on.
func (f *Factory) SendTo() SendView {
	v := SendView{Waiting: []string{}}
	if !f.git {
		v.Cannot = "The project folder is not a git repository."
		return v
	}
	a, err := worktree.OriginAddress(f.Project)
	v.Address, v.SSH = a.URL, a.SSH
	v.Local, _ = worktree.Current(f.Project)
	s := f.sendSetting()
	if s == nil {
		if err != nil {
			v.Cannot = err.Error()
		}
		return v
	}
	v.Address, v.Branch, v.Local, v.Why, v.SSH = s.URL, s.Branch, s.Local, s.Why, !strings.HasPrefix(s.URL, "https://")
	if _, _, err := f.talk(*s); err != nil {
		v.Why = sentence(err.Error())
	}
	for _, t := range s.Tasks {
		v.Waiting = append(v.Waiting, t.Task)
	}
	return v
}

// KeyKept notes that the team has a new key of its own, and tries again at
// once.
func (f *Factory) KeyKept() {
	f.mu.Lock()
	if f.st.Send != nil {
		f.st.Send.Key = true
		f.saveState()
	}
	f.mu.Unlock()
	f.kickSend()
}

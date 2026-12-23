package factory

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"rigroll/internal/worktree"
)

// The branches card (task-architecture design, §4.2 I8). A branch that was
// never merged holds work that is nowhere else, so a sweep never deletes it.
// Once it is a month since its task ended, a card asks the owner about all
// such branches together: Yes deletes them, No keeps them for another month,
// Other names the ones to keep. The Lead never answers it, in auto mode
// either.

// CardBranch is one branch on a branches card, as it was when it was asked
// about.
type CardBranch struct {
	Name    string `json:"name"`
	Tip     string `json:"tip"`
	Task    string `json:"task,omitempty"`
	Title   string `json:"title,omitempty"`
	Base    string `json:"base,omitempty"`
	At      string `json:"at"`              // its last commit
	Ended   string `json:"ended,omitempty"` // "T-9 was closed 40 days ago"
	Commits int    `json:"commits"`         // it has and its base does not
}

// line says what the owner needs to know of a branch, in one line.
func (b CardBranch) line() string {
	s := b.Task
	if b.Title != "" {
		s += " " + b.Title
	}
	n := "no commits of its own"
	if b.Commits > 0 {
		base := b.Base
		if base == "" {
			base = "your checkout"
		}
		n = fmt.Sprintf("%d %s that %s does not have", b.Commits, plural2(b.Commits, "commit", "commits"), base)
	}
	if t, err := time.Parse(time.RFC3339, b.At); err == nil {
		n += ", the last on " + day(t)
	}
	ended := b.Ended
	if ended != "" {
		ended = capital(strings.TrimPrefix(ended, b.Task+" ")) + ". "
	}
	return strings.TrimSpace(s) + ": " + n + ". " + ended + "Branch " + b.Name
}

// branchesCard is the open branches card, if there is one. Call with f.mu
// held.
func (f *Factory) branchesCard() (*Item, *Decision) {
	for _, it := range f.items {
		for _, d := range it.Decisions {
			if d.Kind == "branches" && d.Answer == "" && !d.Withdrawn {
				return it, d
			}
		}
	}
	return nil, nil
}

// askBranches raises the branches card, unless one is open: the next one
// then names what came due meanwhile. Call with f.mu held.
func (f *Factory) askBranches(due []CardBranch) {
	if _, d := f.branchesCard(); d != nil || len(due) == 0 {
		return
	}
	n := len(due)
	d := &Decision{Kind: "branches", Branches: due,
		Question: fmt.Sprintf("Delete %d %s that %s never merged?", n, plural2(n, "branch", "branches"), plural2(n, "was", "were"))}
	for _, b := range due {
		d.Evidence = append(d.Evidence, b.line())
	}
	d.Evidence = append(d.Evidence,
		"Yes deletes "+plural2(n, "it", "all of them")+" for good (git branch -D). The work on "+plural2(n, "it", "them")+" is then gone, and a stopped task among them can no longer go on.",
		"No keeps "+plural2(n, "it", "all of them")+"; you are asked again in 30 days.",
		"Other: write which to keep, for example \"keep "+due[0].Task+"\". The others are deleted.")
	id := f.nextID("C")
	f.saveState() // so that a crash now does not give the id out twice
	it := &Item{ID: id, Kind: "team", Member: f.def.Foreman, Title: "Branches that were never merged", State: "open", Created: now()}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: d.Question, At: now()})
	f.items[id] = it
	f.raiseCard(it, d)
}

var keepWordRE = regexp.MustCompile(`[^\s,;]+`)

// keepOf reads an Other on the branches card: which of its branches to keep.
// Since the rest is deleted for good, only "keep" and the names of tasks or
// branches on the card are taken; any other word is refused.
func keepOf(text string, on []CardBranch) (map[string]bool, error) {
	how := "Write keep and the tasks or branches to keep, for example: keep " + on[0].Task + ". The others are then deleted. Nothing was deleted, and the card stays open."
	words := keepWordRE.FindAllString(strings.TrimRight(strings.TrimSpace(text), "."), -1)
	if len(words) == 0 || !strings.EqualFold(words[0], "keep") {
		return nil, errors.New(how)
	}
	keep := map[string]bool{}
	for _, w := range words[1:] {
		if inList([]string{"and", "only"}, strings.ToLower(w)) {
			continue
		}
		found := false
		for _, b := range on {
			if strings.EqualFold(w, b.Task) || w == b.Name {
				keep[b.Name], found = true, true
			}
		}
		if !found {
			return nil, fmt.Errorf("%q is not a task or a branch on this card. %s", w, how)
		}
	}
	if len(keep) == 0 {
		return nil, errors.New(how)
	}
	return keep, nil
}

// branchesDo carries out the owner's answer on the branches card and says
// what came of it. A branch that is not as it was when the card was made (it
// moved, it is checked out, its task goes on) stays. An error means that
// nothing was done and the card stays open. Called without f.mu held.
func (f *Factory) branchesDo(card, answer, text string, on []CardBranch) (string, error) {
	f.tidyMu.Lock()
	defer f.tidyMu.Unlock()
	if len(on) == 0 {
		return "", errors.New("This card names no branch.")
	}
	keep := map[string]bool{}
	switch answer {
	case "no":
		for _, b := range on {
			keep[b.Name] = true
		}
	case "other":
		var err error
		if keep, err = keepOf(text, on); err != nil {
			return "", err
		}
	}
	a, err := f.setAside()
	if err != nil {
		return "", err
	}
	var gone, kept, stay []string
	until := tidyClock().Add(branchAge)
	for _, b := range on {
		f.mu.Lock()
		if f.isClosed() {
			f.mu.Unlock()
			return "", errors.New("This team is stopping. Answer again when it is back.")
		}
		if keep[b.Name] {
			if f.st.Tidy == nil {
				f.st.Tidy = &TidyState{}
			}
			if f.st.Tidy.Kept == nil {
				f.st.Tidy.Kept = map[string]string{}
			}
			f.st.Tidy.Kept[b.Name] = until.UTC().Format(time.RFC3339)
			kept = append(kept, b.Name)
			f.mu.Unlock()
			continue
		}
		why := f.stands(b.Task, a).open
		if why == "" {
			why = f.branchMoved(b)
		}
		if why == "" {
			why2 := "never merged; you said Yes on " + card
			if answer == "other" {
				why2 = "never merged; you did not name it to keep on " + card
			}
			if l := f.tidied(TidyEntry{Group: "branches", What: b.Name, Task: b.Task, Why: why2}, worktree.DeleteUnmerged(f.Project, b.Name, b.Tip)); l.Failed {
				why = strings.TrimPrefix(l.Result, "failed: ")
			}
		}
		if why == "" {
			gone = append(gone, b.Name)
		} else {
			stay = append(stay, b.Name+" ("+strings.TrimRight(why, ".")+")")
		}
		f.mu.Unlock()
	}
	var out []string
	if len(gone) > 0 {
		out = append(out, "Deleted "+strings.Join(gone, ", ")+".")
	}
	if len(kept) > 0 {
		out = append(out, "Kept until "+day(until)+": "+strings.Join(kept, ", ")+".")
	}
	if len(stay) > 0 {
		out = append(out, "Not deleted: "+strings.Join(stay, "; ")+".")
	}
	return strings.Join(out, " "), nil
}

// branchMoved says why a branch on the card is no longer the one the owner
// was asked about, or "". Call with f.mu held.
func (f *Factory) branchMoved(b CardBranch) string {
	all, err := worktree.Branches(f.Project)
	if err != nil {
		return err.Error()
	}
	for _, x := range all {
		if x.Name != b.Name {
			continue
		}
		switch {
		case x.Tip != b.Tip:
			return "it has other commits than when you were asked"
		case x.Out != "":
			return "it is checked out in " + x.Out
		}
		return ""
	}
	return "it was gone already"
}

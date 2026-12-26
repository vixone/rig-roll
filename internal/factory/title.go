package factory

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"rigroll/internal/store"
)

// A task's title: the Lead gives every task one at its size turn, in the
// form below, and anyone may change it later, even once the task started.
// titleConvention is the only text of the rule: the size and brief prompts,
// the Lead's prompt section on writing tasks and the check all use it.

// MaxTitle is the most characters a title of the Lead's may have.
const MaxTitle = 50

// titleAreas are the parts of rig-roll the owner looks at.
var titleAreas = []string{"Board", "Lanes", "Tasks", "Cards", "Chat", "Top bar", "Settings", "Scaling", "Lead", "Links", "Mocks", "Install", "Hub", "Docs"}

// titleConvention is the rule for a task's title, in one place.
var titleConvention = fmt.Sprintf("A task's title has the form \"Area: what is different when it is done\". Area is the part of the project the owner would look at, one of: %s; name a new area only when none fits. The whole title is at most %d characters, in plain words; task ids and build codes (such as L1 or B2) belong in the text, not the title. A task that only writes a design ends its title with \"(design)\".",
	strings.Join(titleAreas, ", "), MaxTitle)

// titleAsk is the part of the size and brief prompts that asks for a title.
func titleAsk(cur string) string {
	return fmt.Sprintf("Give the task a title the owner recognises at a glance. %s Its present title is %q. If it already follows the rule, give it back unchanged.", titleConvention, cur)
}

// titleStart is "Area: " at the start of a title: one or more words, the
// first capitalised, then a colon and a space.
var titleStart = regexp.MustCompile(`^\p{Lu}[\p{L}\p{N}'-]*(?: [\p{L}\p{N}'-]+){0,3}: \S`)

// checkTitle trims a title and says in plain words why it breaks the rule.
func checkTitle(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "", errors.New("The title cannot be empty.")
	case len([]rune(s)) > MaxTitle:
		return s, fmt.Errorf("The title %q has %d characters; at most %d are allowed.", s, len([]rune(s)), MaxTitle)
	case !titleStart.MatchString(s):
		return s, fmt.Errorf("The title %q does not start with an area and a colon, such as \"Tasks: \".", s)
	}
	return s, nil
}

var titleRow = regexp.MustCompile(`(?im)^[\s*#_]*TITLE[*_]*:[*_]*[ \t]*(.*)$`)

// parseTitle reads the last TITLE: line of a Lead's reply, or "".
func parseTitle(reply string) string {
	all := titleRow.FindAllStringSubmatch(reply, -1)
	if len(all) == 0 {
		return ""
	}
	t := strings.TrimSpace(all[len(all)-1][1])
	t = strings.TrimSpace(strings.Trim(t, "*_`"))
	if len(t) >= 2 && (t[0] == '"' && t[len(t)-1] == '"') {
		t = strings.TrimSpace(t[1 : len(t)-1])
	}
	return t
}

// titleRetry is the prompt that asks the Lead once more for a title that
// broke the rule.
func titleRetry(it *Item, why error) string {
	return fmt.Sprintf("# %s: %s\n\nrig-roll did not take the title you gave: %s\n\n%s\n\nAnswer with one line:\n\nTITLE: <title>", it.ID, it.Title, why.Error(), titleConvention)
}

// renameTask gives a task a new title, and with it its work items (open
// and finished: the lists show them all) and brief.md; everything else
// reads the title live. The caller holds f.mu.
func (f *Factory) renameTask(it *Item, title, who string) {
	old := it.Title
	if title == old {
		return
	}
	at := now()
	it.Edits = append(it.Edits, Edit{By: who, At: at, Title: old, Text: it.Run.Request})
	it.Title = title
	by := who
	if who != "you" {
		by = f.named("the Lead")
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("Title changed by %s at %s: it was %q.", by, time.Now().Format("15:04"), old), At: at})
	for _, wi := range f.items {
		if wi.Parent == it.ID && wi.Kind == "work" && strings.Contains(wi.Title, old) {
			wi.Title = strings.Replace(wi.Title, old, title, 1)
			f.saveItem(wi)
		}
	}
	p := f.briefPath(it.ID)
	if b, err := os.ReadFile(p); err == nil {
		head := fmt.Sprintf("# %s: %s, the brief\n", it.ID, old)
		if rest, ok := strings.CutPrefix(string(b), head); ok {
			store.WriteFile(p, []byte(fmt.Sprintf("# %s: %s, the brief\n", it.ID, title)+rest))
		}
	}
	f.saveItem(it)
}

// titleFromReply takes the title from the Lead's size or brief reply. With
// no TITLE: line the task keeps its title; a title that breaks the rule is
// asked for once more. The caller holds f.mu; it is let go while the Lead
// is asked. It says false when the task was stopped meanwhile.
func (f *Factory) titleFromReply(it *Item, reply string) bool {
	raw := parseTitle(reply)
	if raw == "" {
		return true
	}
	title, err := checkTitle(raw)
	if err != nil {
		prompt := titleRetry(it, err)
		f.mu.Unlock()
		again, _, aerr := f.leadTurn(it.ID, "size", prompt, nil, false)
		f.mu.Lock()
		if stoppedByHand(it) {
			return false
		}
		if aerr != nil {
			again = ""
		}
		if raw2 := parseTitle(again); raw2 == "" {
			err = errors.New("The Lead gave no TITLE: line.")
		} else {
			title, err = checkTitle(raw2)
		}
		if err != nil {
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("%s's title for %s was refused twice, so it keeps its title %q. %s", f.named("The Lead"), it.ID, it.Title, f.named(err.Error())), At: now()})
			return true
		}
	}
	f.renameTask(it, title, "the Lead")
	return true
}

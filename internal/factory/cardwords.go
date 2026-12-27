package factory

import (
	"cmp"
	"fmt"
	"strings"
	"unicode/utf8"

	"rigroll/internal/ofs"
)

// What a card says in short (8.11): one line that Yes and No both answer,
// why it is asked, and what Yes and No each bring about. The facts under
// them are its details. The cards rig-roll raises get their words here, except
// raiseCuts (slim.go) and askOwnerOn (watch.go), which write their own.

// The most characters of each part.
const (
	questionMost = 120
	whyMost      = 200
	answerMost   = 150
)

// CardWords are the four short parts of a card.
type CardWords struct{ Question, Why, Yes, No string }

// say puts the words on a card, each cut to its limit.
func (d *Decision) say(w CardWords) {
	d.Question, d.Why, d.Yes, d.No = cutWords(w.Question, questionMost), cutWords(w.Why, whyMost), cutWords(w.Yes, answerMost), cutWords(w.No, answerMost)
}

// words are the card's four parts.
func (d *Decision) words() CardWords { return CardWords{d.Question, d.Why, d.Yes, d.No} }

// partLines are a card's why, Yes and No in a Lead's turn on it; "" on a
// card without them.
func (d *Decision) partLines() string {
	var b strings.Builder
	for _, p := range [][2]string{{"Why", d.Why}, {"Yes", d.Yes}, {"No", d.No}} {
		if p[1] != "" {
			fmt.Fprintf(&b, "%s: %s\n", p[0], p[1])
		}
	}
	return b.String()
}

// cutWords puts a part on one line of at most n characters: one that is too
// long ends with the last sentence that fits, else after a word.
func cutWords(s string, n int) string {
	s = oneLine(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	asks := strings.HasSuffix(s, "?")
	head := string(r[:n+1])
	for i := len(head) - 2; i >= len(head)/2; i-- {
		if head[i+1] == ' ' && strings.IndexByte(".!?", head[i]) >= 0 {
			return head[:i+1]
		}
	}
	end := "…"
	if asks {
		end = "…?"
	}
	head = string(r[:n-utf8.RuneCountInString(end)+1])
	if i := strings.LastIndexByte(head, ' '); i >= len(head)/2 {
		head = head[:i]
	} else {
		head = string(r[:n-utf8.RuneCountInString(end)])
	}
	return strings.TrimRight(head, " ,;:.?") + end
}

// check refuses a member's card that lacks a part or has one too long, in
// one sentence that says what to change.
func (w CardWords) check() error {
	var bad []string
	for _, p := range []struct {
		name, text string
		most       int
	}{{"question", w.Question, questionMost}, {"why", w.Why, whyMost}, {"yes", w.Yes, answerMost}, {"no", w.No, answerMost}} {
		switch n := utf8.RuneCountInString(oneLine(p.text)); {
		case n == 0:
			bad = append(bad, "give "+p.name)
		case n > p.most:
			bad = append(bad, fmt.Sprintf("cut %s to %d characters (it has %d)", p.name, p.most, n))
		}
	}
	if bad == nil {
		return nil
	}
	return fmt.Errorf("No card was raised: %s, then ask again.", strings.Join(bad, ", "))
}

// cardName is a title or a name inside a card's sentence.
func cardName(s string) string { return ClipRunes(oneLine(s), 40) }

// shortName is a second name in one sentence.
func shortName(s string) string { return ClipRunes(oneLine(s), 30) }

// called names a task in a card's sentence: T-5 “title”.
func called(it *Item) string {
	if it.Title == "" {
		return it.ID
	}
	return it.ID + " “" + cardName(it.Title) + "”"
}

// stopsIt is what No does where it stops a task.
const stopsIt = "It stops; its branch is kept."

// --- the cards of a run ---

// spendWords asks to raise the daily spending limit of the team name.
func spendWords(name string, spent, limit float64) CardWords {
	return CardWords{
		Question: fmt.Sprintf("“%s” hit today's spending limit. Let it spend %s more?", cardName(name), Dollars(limit)),
		Why:      fmt.Sprintf("It spent %s today, and the limit is %s. Nothing new starts until you answer.", Dollars(spent), Dollars(limit)),
		Yes:      fmt.Sprintf("It goes on and may spend %s more today, which your model provider charges.", Dollars(limit)),
		No:       "The team stops: turns under way finish, and nothing new starts.",
	}
}

// visitWords asks to run a stage that has run its most times.
func (f *Factory) visitWords(it *Item, stage string) CardWords {
	return CardWords{
		Question: fmt.Sprintf("Run “%s” again on %s?", cardName(stage), called(it)),
		Why:      fmt.Sprintf("It has run %d times on this task without finishing it.", visitLimit),
		Yes:      "It runs again and the count starts over. That costs more model turns.",
		No:       f.named("The run ends and the Lead writes a report."),
	}
}

// A route card's question starts with one of these. sentback.go finds the
// card in a move's reason by them.
const (
	routeNext = "Go on with “"
	routeEnd  = "End the run of "
)

// routeWords asks which stage comes after one; why is what stopped rig-roll
// from choosing.
func routeWords(it *Item, from string, choices []string, why string) CardWords {
	done := "The stage “" + cardName(from) + "” is done. "
	if from == "start" {
		done = "The task is new. "
	}
	first := cardName(choices[0])
	w := CardWords{
		Question: fmt.Sprintf(routeNext+"%s” on %s?", shortName(choices[0]), called(it)),
		Why:      done + why,
		Yes:      "The run goes on with “" + first + "”.",
		No:       "The run ends here.",
	}
	if choices[0] == "end" {
		w.Question, w.Yes = fmt.Sprintf(routeEnd+"%s?", called(it)), "The run ends here."
		w.No = "The same: the run ends here."
	}
	if len(choices) > 1 {
		var other []string
		for _, c := range choices[1:] {
			other = append(other, cardName(c))
		}
		w.No += " Or write the stage you want: " + strings.Join(other, ", ") + "."
	}
	return w
}

// routeCard asks which stage comes after from.
func routeCard(it *Item, from string, edges []ofs.Edge, why string) *Decision {
	var choices, ev []string
	for _, e := range edges {
		choices = append(choices, e.Stage)
		line := e.Stage
		if e.When != "" {
			line += " when " + e.When
		}
		ev = append(ev, line)
	}
	d := &Decision{Kind: "route", Evidence: append(ev, why), Choices: choices}
	d.say(routeWords(it, from, choices, why))
	return d
}

// mergeWords says on a merge card what the task changes and how the check
// and the criteria stand, and the warnings of its evidence in Yes. A card of
// a merge git refused keeps its own words.
func (f *Factory) mergeWords(it *Item, base string, d *Decision) {
	if d.Failed {
		return
	}
	check := "The check was not run."
	switch c := d.Check; {
	case c == nil && it.Checking:
		check = "The check is running."
	case c == nil && f.st.Config.Check == "":
		check = "No check is set."
	case c == nil:
	case c.Error != "":
		check = "The check could not be run."
	case c.OK:
		check = "The check passed."
	default:
		check = "The check FAILED."
	}
	if met, judged := metCount(d.Criteria); judged {
		check += fmt.Sprintf(" %d of %d criteria are met.", met, len(d.Criteria))
	} else if len(d.Criteria) > 0 {
		check += " The criteria are not judged."
	}
	var warn []string
	var rewritten, unchecked, other bool
	for _, e := range d.Evidence {
		switch {
		case !strings.HasPrefix(e, "Warning: "):
		case strings.Contains(e, "branch's history"):
			rewritten = true
		case strings.Contains(e, "did not run with the newest"):
			unchecked = true
		default:
			other = true
		}
	}
	if rewritten {
		warn = append(warn, "history rewritten")
	}
	if unchecked {
		warn = append(warn, "newest base not checked")
	}
	if other {
		warn = append(warn, "see below")
	}
	does := "It goes into " + shortName(base) + "; rig-roll cannot undo that."
	if f.st.Send != nil {
		does = "It goes into " + shortName(base) + " and to your git address; no undo."
	}
	if warn != nil {
		does = "Warning: " + strings.Join(warn, ", ") + ". " + does
	}
	files := fmt.Sprintf("%d file%s", len(d.Files), plural2(len(d.Files), "", "s"))
	d.say(CardWords{
		Question: fmt.Sprintf("Merge %s into %s?", called(it), shortName(base)),
		Why:      fmt.Sprintf("%s changed: %s. %s", files, ClipRunes(oneLine(cmp.Or(it.Title, it.ID)), 80), check),
		Yes:      does,
		No:       "Nothing is merged; the task ends and its branch is kept.",
	})
}

// failedWords is the card of a merge git refused.
func failedWords(it *Item, base, said string) CardWords {
	return CardWords{
		Question: fmt.Sprintf("Git did not merge %s into %s. Try again?", called(it), shortName(base)),
		Why:      "Nothing was merged. Git said: " + said,
		Yes:      "rig-roll tries the merge again, so put right what git said first. A merge cannot be undone.",
		No:       "It stays unmerged and the task ends; the branch is kept.",
	}
}

// talkWords asks whether the members of a team go on talking about a task.
func talkWords(conv *Item) CardWords {
	return CardWords{
		Question: fmt.Sprintf("Let the team go on talking about %s?", called(conv)),
		Why:      fmt.Sprintf("They sent each other %d messages without a word from you.", talkLimit),
		Yes:      fmt.Sprintf("They may send %d more, which costs model turns.", talkLimit),
		No:       "Messages stay held until you write in this task.",
	}
}

// --- a goal's cards ---

func planWords(it *Item) CardWords {
	g := it.Goal
	spend, yes := fmt.Sprintf("a %s cap", Dollars(g.Cap)), fmt.Sprintf("Spending stops at %s until you raise the cap.", Dollars(g.Cap))
	if g.Cap == 0 {
		spend, yes = "no spending cap", "Nothing limits what they spend."
	}
	workers := fmt.Sprintf("%d worker%s", g.Workers, plural2(g.Workers, "", "s"))
	return CardWords{
		Question: fmt.Sprintf("Build %s in %s, %s, %s?", called(it), pieceCount(len(g.Pieces)), workers, spend),
		Why:      "The goal is split into " + pieceCount(len(g.Pieces)) + "; nothing starts before you say so.",
		Yes:      "They are built, at most " + workers + " at once. " + yes,
		No:       "Nothing is started.",
	}
}

// capWords asks to raise a goal's spending cap to next; 0 lifts it.
func capWords(it *Item, spent, was, next float64) CardWords {
	w := CardWords{
		Question: fmt.Sprintf("Raise the spending cap of %s to %s?", called(it), Dollars(next)),
		Why:      fmt.Sprintf("It has spent %s of its %s cap, so no new turn starts.", Dollars(spent), Dollars(was)),
		Yes:      fmt.Sprintf("The goal goes on and may spend up to %s, which your model provider charges.", Dollars(next)),
		No:       "The goal stops; all work is kept.",
	}
	if next == 0 {
		w.Question = fmt.Sprintf("Go on with %s with no spending cap?", called(it))
		w.Yes = "The goal goes on with no limit on what it spends; your model provider charges it."
	}
	return w
}

// goalWords asks how a goal's end that did not come clean goes on. why is
// what is left.
func (f *Factory) goalWords(it *Item, why string) CardWords {
	goOn, yes, _ := f.goalAfter(it)
	w := CardWords{
		Question: fmt.Sprintf("Goal %s is not all right. %s", called(it), goOn),
		Why:      why,
		Yes:      yes,
		No:       "The goal stops; its branch is kept.",
	}
	if it.Goal.Clashed != nil {
		w.Question = fmt.Sprintf("Goal %s still clashes. Try one more fix?", called(it))
		w.Yes = "A worker tries once more to take " + cardName(it.Run.Base) + " in. That costs more turns."
	}
	return w
}

// piecesWords asks whether a goal with much trouble goes on. again is the
// piece still in trouble after its turns, "" when many pieces were.
func (f *Factory) piecesWords(goal *Item, reached int, again string) CardWords {
	why := fmt.Sprintf(f.named("%d of its %d pieces needed the Lead, so the split may be bad."), reached, len(goal.Goal.Pieces))
	if again != "" {
		why = fmt.Sprintf(f.named("Piece %s is still in trouble after %d turns of the Lead."), cardName(again), pieceLimits.turns)
	}
	return CardWords{
		Question: fmt.Sprintf("Goal %s is paused in trouble. Go on?", called(goal)),
		Why:      why,
		Yes:      f.named("It goes on and the Lead settles the trouble, which costs more turns."),
		No:       "The goal stops; all work is kept.",
	}
}

// --- rig-roll's own moves to the owner ---

// handWords asks about a task that by moved to the owner.
func handWords(it *Item, by, at string) CardWords {
	why := CapitalFirst(cardName(by)) + " moved it to you by hand."
	if by == "you" {
		why = "You moved it to yourself by hand."
	}
	return CardWords{
		Question: fmt.Sprintf("Go on with %s at %s?", called(it), cardName(at)),
		Why:      why,
		Yes:      "The team goes on at " + cardName(at) + ".",
		No:       stopsIt,
	}
}

// folderWords asks to start a task again whose folder cannot be made.
func folderWords(it *Item, at, why string) CardWords {
	return CardWords{
		Question: fmt.Sprintf("Start %s again on a new branch from today's base?", called(it)),
		Why:      "Its folder or branch cannot be made at " + cardName(at) + ": " + why + ".",
		Yes:      "It starts over on a new branch; the old branch is kept.",
		No:       "It stays stopped.",
	}
}

// noPiecesWords asks to have a goal split again that got no pieces.
func (f *Factory) noPiecesWords(it *Item) CardWords {
	return CardWords{
		Question: fmt.Sprintf(f.named("Ask the Lead again to split goal %s?"), called(it)),
		Why:      f.named("The Lead filed no pieces, so there is no plan to show you."),
		Yes:      f.named("The Lead is asked again, which costs another turn."),
		No:       "The goal stops.",
	}
}

// unaskedWords asks about a task that waited on the owner with no card.
func unaskedWords(it *Item, at string) CardWords {
	why := "It waited on you, but nothing was asked."
	if it.LaneWhy == stageGone {
		why = "The stage it was in is no longer in the team."
	}
	return CardWords{
		Question: fmt.Sprintf("Go on with %s at %s?", called(it), cardName(at)),
		Why:      why,
		Yes:      "It goes on at " + cardName(at) + ".",
		No:       stopsIt,
	}
}

// --- what rig-roll found ---

// damagedWords tells of n saved files that could not be read.
func damagedWords(n int) CardWords {
	return CardWords{
		Question: fmt.Sprintf("%d saved %s could not be read and %s set aside. Close this card?", n, plural2(n, "file", "files"), plural2(n, "was", "were")),
		Why:      "rig-roll could not read them, so their tasks are not in the lists. Every other task is as before.",
		Yes:      "The card closes; the files stay in .rig-roll/items/damaged/.",
		No:       "The same: the card closes and the files stay there.",
	}
}

// branchesWords asks to delete n branches that were never merged.
func branchesWords(n int) CardWords {
	them := plural2(n, "it", "all of them")
	return CardWords{
		Question: fmt.Sprintf("Delete %d %s that %s never merged?", n, plural2(n, "branch", "branches"), plural2(n, "was", "were")),
		Why:      "Their tasks ended long ago, and their work was never merged.",
		Yes:      "git branch -D deletes " + them + " for good. The work is gone, and stopped tasks cannot go on.",
		No:       "rig-roll keeps " + them + " and asks again in " + daysWords(branchAge) + ".",
	}
}

// sendOff is what No does on the cards about sending.
const sendOff = "Sending is turned off; the merged work stays in your checkout."

func divergedWords(branch, local string) CardWords {
	return CardWords{
		Question: fmt.Sprintf("Merge the new commits of %s at the git address, and send?", cardName(branch)),
		Why:      "The git address and your " + cardName(local) + " both have new commits, so the team's work cannot be sent. Nothing changed.",
		Yes:      "rig-roll merges theirs into " + cardName(local) + " in your checkout and sends the result. If they clash, nothing changes.",
		No:       sendOff,
	}
}

func refusedWords(branch, said string) CardWords {
	return CardWords{
		Question: fmt.Sprintf("Try again to send the merged work to %s at the git address?", cardName(branch)),
		Why:      "The git address did not take it. Git said: " + said,
		Yes:      "rig-roll sends it again.",
		No:       sendOff,
	}
}

func scheduleWords(s *Schedule) CardWords {
	return CardWords{
		Question: fmt.Sprintf("Switch the schedule “%s” on again?", cardName(s.Text)),
		Why:      fmt.Sprintf("Schedule %s failed %d times in a row, so rig-roll switched it off.", s.ID, len(s.Failed)),
		Yes:      "It runs again at its times; each run costs model turns.",
		No:       "It stays off. You can switch it on in Settings, Schedules.",
	}
}

// foldWords asks to make the seat named name a copy of the one named into,
// which may run most copies then.
func foldWords(name, into string, most int) CardWords {
	name, into = cardName(name), cardName(into)
	return CardWords{
		Question: fmt.Sprintf("Make %s a second copy of %s?", name, into),
		Why:      fmt.Sprintf("%s is never given work, and does the same kind of work as %s.", name, into),
		Yes:      fmt.Sprintf("Its notes join %s's; its files go to .rig-roll/retired, none deleted. Up to %d copies may run.", into, most),
		No:       name + " stays, and you are not asked again.",
	}
}

// lookWords asks about old tasks of the Backlog, or, when there are none,
// tells of those that stood still.
func lookWords(old, still int) CardWords {
	if old == 0 {
		return CardWords{
			Question: fmt.Sprintf("%d %s stood still for long. Close this card?", still, plural2(still, "task has", "tasks have")),
			Why:      "No answer changes them; move a task by hand on the board if it needs it.",
			Yes:      "The card closes; no task changes.",
			No:       "The same: the card closes and no task changes.",
		}
	}
	w := CardWords{
		Question: fmt.Sprintf("Keep %d %s in the Backlog that %s there for over %s?", old, plural2(old, "task", "tasks"), plural2(old, "has been", "have been"), daysWords(backlogOld)),
		Why:      "Nothing has started " + plural2(old, "it", "them") + " in that time.",
		Yes:      plural2(old, "It stays", "They stay") + ", and you are asked again in " + daysWords(backlogOld) + ".",
		No:       "Nothing changes now; start or close on the board what you want. You are asked again in a week.",
	}
	if still > 0 {
		w.Yes += " Tasks that stood still do not change."
	}
	return w
}

// --- gates, links, approvals ---

// gateWords are the words of the Lead's reply to a gate, with rig-roll's own
// for what it left out. q is its question (parseGate).
func (f *Factory) gateWords(it *Item, stage, gate string, ends bool, reply, q string) CardWords {
	line := func(name, or string) string {
		for _, l := range strings.Split(reply, "\n") {
			if t, ok := strings.CutPrefix(strings.TrimLeft(strings.TrimSpace(l), "*"), name+":"); ok {
				if t = strings.TrimSpace(strings.Trim(t, "* ")); t != "" {
					return t
				}
			}
		}
		return or
	}
	no := f.named("The Lead chooses what comes next, knowing you said No.")
	if ends {
		no = "The run ends here, with a report."
	}
	return CardWords{
		Question: cmp.Or(strings.TrimSpace(q), fmt.Sprintf("Pass the gate “%s” on %s?", cardName(gate), called(it))),
		Why:      line("WHY", fmt.Sprintf("The stage “%s” of %s is done, and a gate comes before the run goes on.", cardName(stage), called(it))),
		Yes:      line("YES", "The run goes on."),
		No:       line("NO", no),
	}
}

// partsWords asks to build a plan as n tasks side by side.
func partsWords(it *Item, n int) CardWords {
	return CardWords{
		Question: fmt.Sprintf("Build %s as %d tasks side by side?", called(it), n),
		Why:      "Its plan splits into parts that can be built at the same time.",
		Yes:      fmt.Sprintf("%d tasks are filed; running them at once can cost more.", n),
		No:       "It is built as one task.",
	}
}

// LinkWords asks to pass the result of task on to the Lead of the team to,
// over a link with the instruction prompt. from is set for work from a
// server; web says the report may hold text from the web.
func LinkWords(from, task, title, to, prompt string, web bool) CardWords {
	w := CardWords{
		Question: fmt.Sprintf("Send the result of %s to %s's Lead?", called(&Item{ID: task, Title: title}), shortName(to)),
		Why:      "Your link passes it on. Your instruction: " + prompt,
		Yes:      "Their team gets it at once; that cannot be taken back.",
		No:       "It stays here.",
	}
	if web {
		w.Yes = "The report may hold web text. " + w.Yes
	}
	if from != "" {
		w.Why = "It is work from " + cardName(from) + ". " + w.Why
	}
	return w
}

// HandWords asks to hand a task over to the team to. kept says the task is not
// for merging.
func HandWords(task, title, to, prompt string, kept bool) CardWords {
	to = cardName(to)
	back := "for review, check and one merge card."
	if kept {
		back = "and stays on its branch; nothing is merged."
	}
	return CardWords{
		Question: fmt.Sprintf("Hand %s to %s's Lead?", called(&Item{ID: task, Title: title}), to),
		Why:      "Your link hands it over. Your instruction: " + prompt,
		Yes:      to + " builds it; the work comes back here " + back,
		No:       "It stays here.",
	}
}

// approveWords asks to let the Lead do what it asked for; yes says what
// then happens and how it is taken back.
func (f *Factory) approveWords(question, reason, yes string) CardWords {
	return CardWords{
		Question: f.named("The Lead asks: ") + strings.TrimRight(question, ".?") + "?",
		Why:      f.named("The Lead's reason: ") + strings.TrimRight(reason, ".") + ".",
		Yes:      yes,
		No:       f.named("Nothing is done, and the Lead is told."),
	}
}

// --- a retro's proposals ---

// retroWords are the words of a proposal's card: the Lead's, with rig-roll's
// own where it left one out. A risk stands first in Yes, so no cut takes it.
func (f *Factory) retroWords(p retroProposal) CardWords {
	c := p.Change
	name := func(n string) string { return cardName(f.memberName(n)) }
	q := CapitalFirst(changeWords(c, name)) + "?"
	if c.kind() == "rule" {
		q = fmt.Sprintf("Give %s the rule “%s”?", name(c.Member), ClipRunes(oneLine(c.Text), 50))
	}
	yes := map[string]string{
		"task":      "A task for this goes in the Backlog; building it costs model turns and ends on a merge card.",
		"team_size": "The seat may run that many copies; more copies cost more at once.",
		"model":     "It works on that model from its next session; the price may differ.",
		"check":     "rig-roll runs this command on your computer from now on.",
		"rule":      "It is added to that member's prompt, in every session.",
	}[c.kind()]
	if c.kind() == "task" {
		// The change itself, not the filing: the title without its area.
		title := c.Title
		if _, after, ok := strings.Cut(title, ": "); ok && after != "" {
			title = after
		}
		q = "Make this change: " + strings.TrimRight(title, ".?!") + "?"
	}
	yes = cmp.Or(p.Yes, yes)
	if p.Risk != "" {
		yes = sentence(p.Risk) + " " + yes
	}
	return CardWords{
		Question: cmp.Or(p.Question, q),
		Why:      cmp.Or(p.Why, "A retro found: "+p.Shows),
		Yes:      yes,
		No:       cmp.Or(p.No, "Nothing changes, and your No goes into the decisions log."),
	}
}

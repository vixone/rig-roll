package factory

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// The retro (T-149, slice F4 of the flow design, §7). After every
// Config.RetroEvery merged tasks, and on "Retro now", the Lead gets one turn
// of kind retro with the Flow figures and proposes at most three changes.
// Each is a card only the owner answers, in auto mode too: Yes carries the
// change out, No goes into the decisions log with the owner's reason, and
// later retros are given those refusals. Each retro is one entry of kind
// retro in the decisions log, written by rig-roll.

// defaultRetroEvery is how many merged tasks a retro comes after.
const defaultRetroEvery = 20

// retroMost is how many proposals a retro may make.
const retroMost = 3

// retroNo starts the log entry of a proposal the owner refused; the next
// retros find the refusals by it.
const retroNo = "No to a retro proposal: "

func (c Config) retroEvery() int {
	if c.RetroEvery == nil {
		return defaultRetroEvery
	}
	return *c.RetroEvery
}

// retro is what is kept between retros, in state.json.
type retro struct {
	// Mark is how many tasks were merged when the last retro was asked for;
	// it is saved together with the Lead's turn, so a restart asks for no
	// second one.
	Mark int `json:"mark"`
	// N is the number of the last retro that ended.
	N int `json:"n"`
	// At is up to when the last retro with a readable answer looked, and
	// Prev where its own period began; "" is the beginning.
	At   string `json:"at,omitempty"`
	Prev string `json:"prev,omitempty"`
	// Last are the proposals of that retro.
	Last []retroProposal `json:"last,omitempty"`
	// Clean is the notes clean-up under way (cleanup.go).
	Clean *noteClean `json:"clean,omitempty"`
	// Look is the look at junk code for the retro under way, LookAt up to
	// when the last one used looked, and Junk its figure (retrolook.go).
	Look      *junkLook `json:"look,omitempty"`
	LookAt    string    `json:"lookAt,omitempty"`
	Junk      string    `json:"junk,omitempty"`
	slimState           // the prompt cuts (slim.go)
}

// retroProposal is one change the Lead proposes.
type retroProposal struct {
	Shows  string      `json:"shows"`
	Change retroChange `json:"change"`
	Figure string      `json:"figure"`
	// The words of its card (cardwords.go), in the Lead's words: each may
	// be left out. Risk is what a Yes does that cannot be undone or is
	// risky.
	Question string `json:"question,omitempty"`
	Why      string `json:"why,omitempty"`
	Yes      string `json:"yes,omitempty"`
	No       string `json:"no,omitempty"`
	Risk     string `json:"risk,omitempty"`
	// Card is the card it became; rig-roll sets it.
	Card string `json:"card,omitempty"`
}

// retroChange is the change itself: a task, a setting or a rule.
type retroChange struct {
	Type    string `json:"type"`              // task | setting | rule
	Setting string `json:"setting,omitempty"` // team_size | model | check
	Title   string `json:"title,omitempty"`   // task
	Text    string `json:"text,omitempty"`    // task, rule
	Role    string `json:"role,omitempty"`    // team_size, model
	Lowest  *int   `json:"lowest,omitempty"`  // team_size
	Highest *int   `json:"highest,omitempty"` // team_size
	Model   string `json:"model,omitempty"`   // model
	Command string `json:"command,omitempty"` // check
	Member  string `json:"member,omitempty"`  // rule
}

// kind is the change as a card's Action.
func (c retroChange) kind() string {
	if c.Type == "setting" {
		return c.Setting
	}
	return c.Type
}

// mergedCount is how many tasks were ever merged. Call with f.mu held.
func (f *Factory) mergedCount() int {
	n := 0
	for _, it := range f.items {
		if it.Kind == "conversation" && it.Result != nil && it.Result.Merged {
			n++
		}
	}
	for _, id := range f.st.MergedOld {
		if f.items[id] == nil {
			n++
		}
	}
	return n
}

// initRetro starts the count at what is merged already, so a team from
// before retros gets its first one after the next RetroEvery merges. Call
// with f.mu held, or before the factory runs.
func (f *Factory) initRetro() {
	if f.st.Retro == nil {
		f.st.Retro = &retro{Mark: f.mergedCount()}
	}
	// A task file set aside as damaged takes its merge out of the count.
	f.st.Retro.Mark = min(f.st.Retro.Mark, f.mergedCount())
}

// retroPending says whether a retro waits for the Lead or runs. Call with
// f.mu held.
func (f *Factory) retroPending() bool {
	for _, t := range f.st.LeadQueue {
		if t.Kind == "retro" {
			return true
		}
	}
	return false
}

// retroDue asks for a retro when enough tasks were merged since the last.
func (f *Factory) retroDue() {
	f.mu.Lock()
	every := f.st.Config.retroEvery()
	due := !f.shut && every > 0 && f.st.Retro != nil && f.mergedCount()-f.st.Retro.Mark >= every
	f.mu.Unlock()
	if due {
		f.startRetro(every)
	}
}

// RetroNow asks for a retro at once, whatever the setting; it still waits
// behind the owner's messages and the tasks' turns.
func (f *Factory) RetroNow() (string, error) {
	n, err := f.startRetro(0)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Retro %d waits for %s, behind your messages and the tasks' turns.", n, f.Named("the Lead")), nil
}

// startRetro queues the Lead's turn. every above 0 asks again, under the
// lock, whether so many tasks were merged since the last one.
func (f *Factory) startRetro(every int) (int, error) {
	f.retroMu.Lock()
	defer f.retroMu.Unlock()
	f.mu.Lock()
	f.initRetro()
	merged, r := f.mergedCount(), *f.st.Retro
	var err error
	switch {
	case f.shut || f.isClosed():
		err = errClosed
	case f.member(f.def.Foreman) == nil:
		err = errors.New("This team has no Lead, so nobody can hold a retro.")
	case f.retroPending():
		err = errors.New(f.named("A retro is with the Lead already. Its proposals come to you as cards."))
	case every > 0 && merged-r.Mark < every:
		err = errors.New("Not enough tasks were merged since the last retro.")
	}
	f.mu.Unlock()
	if err != nil {
		return 0, err
	}
	at := now()
	notes, listed := f.notesList()
	prompts, sums := f.slimList(r, at)
	prompt := f.retroPrompt(r, at, notes+prompts)
	f.mu.Lock()
	if f.shut || f.isClosed() {
		f.mu.Unlock()
		return 0, errClosed
	}
	// retroMu keeps a second one out meanwhile.
	f.st.Retro.Mark = merged
	f.st.LeadQueue = append(f.st.LeadQueue, &leadTurn{ID: f.nextID("L"), Kind: "retro", Prompt: prompt, At: at, NotesListed: listed, PromptSums: sums})
	lead := f.def.Foreman
	f.newLook(at)
	f.saveState()
	f.mu.Unlock()
	f.emit(Event{Kind: "note", Member: lead, Text: fmt.Sprintf("Retro %d waits for %s. Its proposals come to you as cards.", r.N+1, f.Named("the Lead"))})
	f.changed()
	f.kickLead()
	return r.N + 1, nil
}

// --- what the Lead gets ---

// retroPrompt is the turn of the retro after r, looking up to at, with the
// members' notes.
func (f *Factory) retroPrompt(r retro, at, notes string) string {
	lanes, moves, tasks := f.flowInputs()
	end := atTime(at)
	var b strings.Builder
	fmt.Fprintf(&b, "Retro %d. Look back at how the team worked and propose at most three changes that would help most, each with the figure behind it. The owner answers each on a card; nothing changes without their Yes. In this turn change nothing yourself: no tasks, no settings, no notes. The notes and the prompts are cleaned up from your answer.\n\n", r.N+1)

	since := retroFrom(r.At)
	if r.At == "" {
		b.WriteString("## The figures, over all time (this is the first retro)\n\n")
	} else {
		fmt.Fprintf(&b, "## The figures since the last retro (%s)\n\n", r.At)
	}
	b.WriteString(flowText(f.flowSpent(flowBetween(lanes, since, end, moves, tasks), since, end), true))
	if r.At != "" {
		fmt.Fprintf(&b, "\n## The same figures for the period before (%s to %s)\n\n", cmp.Or(r.Prev, "the beginning"), r.At)
		b.WriteString(flowText(f.flowSpent(flowBetween(lanes, retroFrom(r.Prev), atTime(r.At), moves, tasks), retroFrom(r.Prev), atTime(r.At)), false))
	}

	b.WriteString("\n## Tasks sent back more than once\n\n")
	if often := sentBackOften(lanes, moves, tasks, since, end); len(often) == 0 {
		b.WriteString("None in this period.\n")
	} else {
		for _, l := range often {
			b.WriteString("- " + l + "\n")
		}
	}

	b.WriteString("\n## What the last retro proposed\n\n")
	b.WriteString(f.retroLast(r))
	b.WriteString("\n## What the owner refused in earlier retros\n\n")
	b.WriteString(f.retroRefusals())
	b.WriteString("\n## The team now\n\n")
	b.WriteString(f.retroTeam())
	b.WriteString("\n## The rules each member has now\n\nThe owner's. Propose no rule that is here already.\n\n")
	b.WriteString(f.retroRules())
	b.WriteString(f.cleanWords() + strings.TrimRight(notes, "\n") + "\n")

	b.WriteString("\n## Your answer\n\n" +
		"A few lines of your own if you like, then one block in exactly this form, which rig-roll reads:\n\n" +
		"```json\n" +
		`{"proposals": [{"shows": "what the figures show, in one or two sentences", "change": {"type": "task", "title": "...", "text": "the whole request"}, "figure": "the figure that should move, and to what",` + "\n" +
		`   "question": "...", "why": "...", "yes": "...", "no": "...", "risk": ""}],` + "\n" +
		` "last": "for each proposal of the last retro: did its figure move, from what to what",` + "\n" +
		` "notes": {"builder": {"remove": ["N-3", "N-7"], "add": ["one new note that sums up what is worth keeping from them"]}},` + "\n" +
		` "prompts": {"builder": {"cut": [{"section": "rules", "old": "the line now", "new": "", "why": "..."}], "off": [{"skill": "a name", "why": "..."}], "back": ["K-3-1"]}}}` + "\n" +
		"```\n\n" +
		"question, why, yes, no and risk are the owner's card, which he reads on his phone, knowing nothing of the figures or the task. Write them in plain words; rig-roll cuts what is longer.\n" +
		fmt.Sprintf("- question (at most %d characters): one line that Yes and No answer. For a task, ask for the change itself, such as “Take the study out of hub's history?”, never for filing a task.\n", questionMost) +
		fmt.Sprintf("- why (%d): why he is asked. yes (%d): what happens then, with cost. no (%d): what happens then.\n", whyMost, answerMost, answerMost) +
		"- risk: what a Yes allows that cannot be undone or is risky, in a short sentence, or \"\".\n\n" +
		"change is one of:\n" +
		`- {"type": "task", "title": "...", "text": "..."}: a task for the Backlog. ` + titleConvention + "\n" +
		`- {"type": "setting", "setting": "team_size", "role": "builder", "lowest": 1, "highest": 3}: how many copies a seat may run.` + "\n" +
		`- {"type": "setting", "setting": "model", "role": "builder", "model": "provider/id"}: a seat's model.` + "\n" +
		`- {"type": "setting", "setting": "check", "command": "..."}: the check command, whole.` + "\n" +
		`- {"type": "rule", "member": "builder", "text": "..."}: one line for the Rules of that member's prompt, which is in every session in full.` + "\n\n" +
		"Use the seat names above. Propose only what a figure here supports, and nothing the owner refused, unless the figures have changed since: then say so in shows. Fewer than three is fine, and so is none: \"proposals\": []. A fourth is dropped." + cleanForm + f.Named(slimForm))
	return b.String()
}

// retroFrom is where a period that follows at begins: the second after it,
// since at itself belongs to the period before (times are whole seconds).
// "" is the beginning.
func retroFrom(at string) time.Time {
	t := atTime(at)
	if t.IsZero() {
		return t
	}
	return t.Add(time.Second)
}

// flowText is a period's Flow figures as lines. live adds where the tasks
// stand now, which says nothing about a period that is over.
func flowText(p FlowPage, live bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "- Tasks merged: %d (of %d that ended). Spend, the Lead included: $%.2f.\n", p.Merged, p.Ended, p.Spend)
	if p.Merged > 0 {
		fmt.Fprintf(&b, "- Request to merge, median: %s. Spend per merged task: $%.2f.\n", flowDur(p.ToMerge), p.PerMerged)
	}
	if p.Ended > 0 {
		fmt.Fprintf(&b, "- Share of the lane time that was work (the stages' own lanes): %.0f %%.\n", p.WorkShare*100)
	}
	for _, s := range p.SentBack {
		fmt.Fprintf(&b, "- %s: %d times", s.Name, s.Count)
		if s.Worst != "" {
			fmt.Fprintf(&b, " (%s most, %d)", s.Worst, s.Times)
		}
		b.WriteString(".\n")
	}
	fmt.Fprintf(&b, "- Tasks whose last check failed: %d.\n", p.CheckFailed)
	b.WriteString("- Time per lane (median and 9 in 10 of the stays that ended; total of all stays):\n")
	some := false
	for _, l := range p.Lanes {
		if l.Total == 0 && l.Stays == 0 && !(live && l.Now > 0) {
			continue
		}
		some = true
		fmt.Fprintf(&b, "  - %s: %d stays, median %s, 9 in 10 under %s, total %s", l.Name, l.Stays, flowDur(l.Median), flowDur(l.Under90), flowDur(l.Total))
		if live && l.Now > 0 {
			fmt.Fprintf(&b, "; %d there now, the oldest %s for %s", l.Now, l.Oldest, flowDur(l.OldestS))
		}
		b.WriteString(".\n")
	}
	if !some {
		b.WriteString("  - No lane has any time.\n")
	}
	return b.String()
}

// flowDur says a number of seconds in short: 40 s, 16 min, 2 h 5 min.
func flowDur(s float64) string {
	switch n := int(math.Round(s)); {
	case n < 60:
		return fmt.Sprintf("%d s", n)
	case n < 3600:
		return fmt.Sprintf("%d min", n/60)
	case n%3600 < 60:
		return fmt.Sprintf("%d h", n/3600)
	default:
		return fmt.Sprintf("%d h %d min", n/3600, n%3600/60)
	}
}

// sentBackOften names the tasks sent back in the period whose send-backs,
// over all their time up to the period's end, are more than one, with how many
// of each kind.
func sentBackOften(lanes []teamLane, moves []MoveLine, tasks []flowTask, since, end time.Time) []string {
	count, clashes, inside := map[string]int{}, map[string]int{}, map[string]bool{}
	for _, b := range sendBacks(lanes, moves) {
		t := atTime(b.at)
		if t.IsZero() || t.After(end) {
			continue
		}
		count[b.task]++
		if b.clash {
			clashes[b.task]++
		}
		if !t.Before(since) {
			inside[b.task] = true
		}
	}
	title := map[string]string{}
	for _, t := range tasks {
		title[t.id] = t.title
	}
	var ids []string
	for id, n := range count {
		if n > 1 && inside[id] {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		if count[ids[i]] != count[ids[j]] {
			return count[ids[i]] > count[ids[j]]
		}
		return idNum(ids[i]) < idNum(ids[j])
	})
	var out []string
	for _, id := range ids {
		out = append(out, fmt.Sprintf("%s %q: %d times (%d by the review's verdict, %d for a clash)", id, title[id], count[id], count[id]-clashes[id], clashes[id]))
	}
	return out
}

// retroLast is the last retro's proposals, each with its figure and what
// the owner said.
func (f *Factory) retroLast(r retro) string {
	if r.At == "" {
		return "Nothing yet: this is the first retro.\n"
	}
	if len(r.Last) == 0 {
		return "It proposed nothing.\n"
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var b strings.Builder
	for _, p := range r.Last {
		said := "the owner has not answered it yet"
		if _, d := f.findDecision(p.Card); d != nil {
			switch d.Answer {
			case "yes":
				said = "the owner said Yes on " + d.AnsweredAt + ". " + d.Result
			case "no":
				said = "the owner said No"
				if d.Text != "" {
					said += ": " + oneLine(d.Text)
				}
			}
		}
		fmt.Fprintf(&b, "- %s. The figures showed: %s Should move: %s Answer: %s\n", CapitalFirst(changeWords(p.Change, f.memberName)), sentence(oneLine(p.Shows)), sentence(oneLine(p.Figure)), sentence(said))
	}
	return b.String()
}

// retroRefusals is what the owner said No to, newest first.
func (f *Factory) retroRefusals() string {
	const most = 50
	p, err := f.logSearch(LogQuery{Words: strings.TrimSpace(retroNo), Kind: "decision"})
	if err != nil {
		return err.Error() + "\n"
	}
	var b strings.Builder
	n := 0
	for _, e := range p.Entries {
		if !strings.HasPrefix(e.Title, retroNo) || e.ReplacedBy != "" {
			continue
		}
		if n++; n > most {
			break
		}
		fmt.Fprintf(&b, "- %s (%s): %s\n", strings.TrimPrefix(e.Title, retroNo), e.ID, ClipRunes(oneLine(e.Why), 600))
	}
	if n == 0 {
		return "Nothing.\n"
	}
	return b.String()
}

// retroTeam is what the settings a proposal may change are now.
func (f *Factory) retroTeam() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var b strings.Builder
	for _, r := range f.roles {
		size := fmt.Sprintf("lowest %d, highest %d", r.Lowest, r.Highest)
		if r.Name == f.def.Foreman {
			size = "always one"
		}
		fmt.Fprintf(&b, "- %s (%s): %s, model %s.\n", r.Name, f.memberName(r.Name), size, f.roleModel(r.Name))
	}
	fmt.Fprintf(&b, "- The check command: %s\n", cmp.Or(f.st.Config.Check, "none"))
	return b.String()
}

// retroRules is every member's Rules section.
func (f *Factory) retroRules() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var b strings.Builder
	for _, r := range f.roles {
		rules := cmp.Or(ParseSections(f.def.Workers[r.Name].Prompt)["rules"], "None.")
		fmt.Fprintf(&b, "%s (%s):\n%s\n\n", r.Name, f.memberName(r.Name), rules)
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// roleModel is the model set for a seat. Call with f.mu held.
func (f *Factory) roleModel(role string) string {
	if ms := f.st.Members[role]; ms != nil && ms.Model != nil {
		return ms.Model.String()
	}
	return "Pi's own default"
}

// --- what the Lead gives ---

// retroAnswer is the block the Lead's reply ends with.
type retroAnswer struct {
	Proposals []retroProposal `json:"proposals"`
	Last      string          `json:"last"`
	Junk      string          `json:"junk"` // what follows from the look
	Notes     json.RawMessage `json:"notes"`
	Prompts   json.RawMessage `json:"prompts"` // the slimming (slim.go)
	// notesErr and promptsErr are set when that part spoiled the block.
	notesErr, promptsErr error
}

// parts says whether there is anything beside the proposals to carry out.
func (a retroAnswer) parts() bool {
	return a.Notes != nil || a.notesErr != nil || a.Prompts != nil || a.promptsErr != nil
}

// parseRetro reads the last ```json block of a reply that has proposals in
// it. An empty list is a valid answer; no list is not. With an error it still
// gives the notes and prompts it could read.
func parseRetro(reply string) (retroAnswer, error) {
	var out retroAnswer
	err := errors.New("it has no json block")
	const mark = "```json"
	for rest := reply; ; {
		i := strings.Index(rest, mark)
		if i < 0 {
			break
		}
		rest = rest[i+len(mark):]
		var a retroAnswer
		// The decoder stops at the end of the object, so a code fence
		// inside a task's text does not end the block.
		if e := json.NewDecoder(strings.NewReader(rest)).Decode(&a); e != nil {
			s := salvageRetro(rest)
			if s.Proposals != nil && s.parts() {
				out, err = s, nil
				continue
			}
			if out.Proposals == nil {
				err = fmt.Errorf("its json block does not parse: %w", e)
				if s.parts() {
					out = s
				}
			}
			continue
		}
		if a.Proposals == nil {
			if out.Proposals == nil {
				err = errors.New("its json block has no list of proposals")
				if a.parts() {
					out = a
				}
			}
			continue
		}
		out, err = a, nil
	}
	return out, err
}

// checkProposal tidies a proposal and says what is wrong with it. Call with
// f.mu held.
func (f *Factory) checkProposal(p *retroProposal) error {
	c := &p.Change
	p.Card = ""
	for _, s := range []*string{&p.Question, &p.Why, &p.Yes, &p.No, &p.Risk, &p.Shows, &p.Figure, &c.Type, &c.Setting, &c.Title, &c.Text, &c.Role, &c.Model, &c.Command, &c.Member} {
		*s = strings.TrimSpace(*s)
	}
	switch {
	case p.Shows == "":
		return errors.New("it does not say what the figures show")
	case p.Figure == "":
		return errors.New("it does not name the figure that should move")
	}
	seat := func(name string) error {
		if f.role(name) == nil {
			return fmt.Errorf("the team has no seat %q", name)
		}
		return nil
	}
	if c.Type != "setting" {
		c.Setting = ""
	}
	switch c.kind() {
	case "task":
		c.Title = oneLine(c.Title)
		if c.Title == "" || c.Text == "" {
			return errors.New("a task needs a title and a text")
		}
	case "team_size":
		if err := seat(c.Role); err != nil {
			return err
		}
		if c.Role == f.def.Foreman {
			return errors.New(f.named("the Lead always runs as exactly one"))
		}
		if c.Lowest == nil || c.Highest == nil {
			return errors.New("a team size needs lowest and highest")
		}
		if err := boundsErr(f.memberName(c.Role), *c.Lowest, *c.Highest); err != nil {
			return err
		}
	case "model":
		if err := seat(c.Role); err != nil {
			return err
		}
		if prov, id, ok := strings.Cut(c.Model, "/"); !ok || prov == "" || id == "" || c.Model != oneLine(c.Model) {
			return errors.New("a model is named as provider/id")
		}
	case "check":
		if c.Command == "" {
			return errors.New("the check command is empty")
		}
	case "rule":
		if err := seat(c.Member); err != nil {
			return err
		}
		if c.Text == "" {
			return errors.New("a rule needs a text")
		}
		c.Text = ClipRunes(c.Text, 4000) // cut, so the turn is not thrown away
	default:
		return fmt.Errorf("its change is not a task, a setting (team_size, model, check) or a rule: %q", strings.TrimSpace(c.Type+" "+c.Setting))
	}
	return nil
}

// changeWords says a change in one line, as what Yes does.
func changeWords(c retroChange, name func(string) string) string {
	switch c.kind() {
	case "task":
		return fmt.Sprintf("file the task “%s” in the Backlog", c.Title)
	case "team_size":
		return fmt.Sprintf("let %s run %d to %d copies", name(c.Role), *c.Lowest, *c.Highest)
	case "model":
		return fmt.Sprintf("run %s on %s", name(c.Role), c.Model)
	case "check":
		return "change the check command to “" + ClipRunes(oneLine(c.Command), 80) + "”"
	case "rule":
		return fmt.Sprintf("give %s the rule “%s”", name(c.Member), ClipRunes(oneLine(c.Text), 80))
	}
	return c.Type
}

// changeFull is the change on the card: everything Yes puts in place, and
// what is there now. Call with f.mu held.
func (f *Factory) changeFull(c retroChange) string {
	switch c.kind() {
	case "task":
		return fmt.Sprintf("a task in the Backlog. In auto mode %s may start it once the line is empty.\nTitle: %s\nText: %s", f.named("the Lead"), c.Title, c.Text)
	case "team_size":
		s := fmt.Sprintf("%s runs at least %d and at most %d copies", f.memberName(c.Role), *c.Lowest, *c.Highest)
		if r := f.role(c.Role); r != nil {
			s += fmt.Sprintf(" (now %d and %d)", r.Lowest, r.Highest)
		}
		return s + "."
	case "model":
		return fmt.Sprintf("%s runs on %s (now %s).", f.memberName(c.Role), c.Model, f.roleModel(c.Role))
	case "check":
		return fmt.Sprintf("the check command, which rig-roll runs on this computer, becomes:\n%s\nNow: %s", c.Command, cmp.Or(f.st.Config.Check, "none"))
	case "rule":
		return fmt.Sprintf("a rule for %s, added to the Rules on its Prompt page and in every session in full:\n%s", f.memberName(c.Member), c.Text)
	}
	return c.Type
}

// retroEnded takes the Lead's reply to a retro turn: it raises the cards
// and gives back what is left to do without the lock (the log entry and the
// activity). Call with f.notesMu and f.mu held, the turn out of the queue.
func (f *Factory) retroEnded(t *leadTurn, res leadResult) func() {
	f.initRetro()
	r := f.st.Retro
	n, lead := r.N+1, f.def.Foreman
	say := func(kind, text string) {
		f.emit(Event{Kind: kind, Member: lead, Text: text})
		f.changed()
	}
	again := " Press Retro now on the Analytics page to try again."
	if res.err != nil || res.aborted {
		why := "its turn was stopped"
		if res.err != nil {
			why = strings.TrimRight(res.err.Error(), ".")
		}
		return func() { say("error", fmt.Sprintf("Retro %d did not end: %s.%s", n, why, again)) }
	}
	r.N = n
	ans, err := parseRetro(res.reply)
	var good []retroProposal
	var notes []string
	if err == nil {
		list := ans.Proposals
		if extra := len(list) - retroMost; extra > 0 {
			list = list[:retroMost]
			notes = append(notes, fmt.Sprintf("%d more %s dropped: a retro makes at most three proposals.", extra, plural2(extra, "was", "were")))
		}
		var bad []string
		for i := range list {
			if e := f.checkProposal(&list[i]); e != nil {
				bad = append(bad, fmt.Sprintf("proposal %d: %s", i+1, strings.TrimRight(e.Error(), ".")))
				continue
			}
			good = append(good, list[i])
		}
		if len(bad) > 0 && len(good) == 0 {
			err = errors.New(strings.Join(bad, "; "))
		} else if len(bad) > 0 {
			notes = append(notes, "Could not be read, so no card: "+strings.Join(bad, "; ")+".")
		}
	}
	clean := f.planClean(n, t, ans)
	prompts, cuts := f.planSlim(n, t, ans, err == nil)
	// The clean-up also carries the retro's entry when only prompts are cut.
	if clean == nil && (prompts != "" || r.Slim != nil) {
		clean = &noteClean{N: n}
	}
	r.Clean = clean
	junk := f.junkEnded(ans.Junk, err == nil)
	enter := func(title, why string) func() {
		if clean == nil {
			return func() { f.retroLog(title, why) }
		}
		clean.Title, clean.Why = title, why
		return f.cleanUp
	}
	if err != nil {
		// At, Prev and Last stay: the next retro looks at this period again.
		why := strings.TrimRight(err.Error(), ".")
		lead := f.named("the Lead")
		made, waits := "no card", ""
		if cuts != "" {
			made, waits = "no proposal card", " The prompt cuts wait on you ("+cuts+")."
		}
		body := junk + "\nIt made " + made + ": " + why + "."
		if prompts != "" {
			body += "\n" + prompts
		}
		log := enter(fmt.Sprintf("Retro %d: %s's answer could not be read", n, lead), strings.TrimPrefix(body, "\n"))
		return func() {
			log()
			say("error", fmt.Sprintf("Retro %d: %s's answer could not be read, so it made %s: %s.%s%s", n, lead, made, why, again, waits))
		}
	}
	var titles, body, cards []string
	for i := range good {
		p := &good[i]
		words := changeWords(p.Change, f.memberName)
		id := f.nextID("C")
		it := &Item{ID: id, Kind: "team", Member: lead, Title: fmt.Sprintf("Retro %d: %s", n, words), State: "open", Created: now()}
		args, _ := json.Marshal(p)
		d := &Decision{Kind: "retro", Action: p.Change.kind(), Args: string(args),
			Evidence: []string{"What the figures show: " + p.Shows, "The change: " + f.changeFull(p.Change), "Should move: " + p.Figure}}
		d.say(f.retroWords(*p))
		f.items[id] = it
		it.Blocks = append(it.Blocks, Block{Who: lead, To: "you", Text: fmt.Sprintf("Retro %d, proposal %d of %d.", n, i+1, len(good)), At: now()})
		f.raiseCard(it, d)
		p.Card = d.ID
		cards = append(cards, d.ID)
		titles = append(titles, words)
		body = append(body, fmt.Sprintf("%d. %s (card %s). The figures showed: %s Should move: %s", i+1, CapitalFirst(words), d.ID, sentence(ClipRunes(oneLine(p.Shows), 400)), sentence(ClipRunes(oneLine(p.Figure), 200))))
	}
	had := len(r.Last) > 0
	r.Prev, r.At, r.Last = r.At, t.At, good
	title := fmt.Sprintf("Retro %d: no proposal", n)
	said := fmt.Sprintf("Retro %d: %s proposes no change.", n, f.named("the Lead"))
	if len(good) > 0 {
		title = fmt.Sprintf("Retro %d: %s", n, strings.Join(titles, "; "))
		said = fmt.Sprintf("Retro %d: %d %s on you (%s).", n, len(good), plural2(len(good), "proposal waits", "proposals wait"), strings.Join(cards, ", "))
	}
	last := "There was no earlier proposal."
	switch {
	case strings.TrimSpace(ans.Last) != "":
		last = ClipRunes(strings.TrimSpace(ans.Last), 1200)
	case had:
		last = f.named("The Lead did not say whether their figures moved.")
	}
	if len(body) == 0 {
		body = []string{f.named("The Lead proposed no change.")}
	}
	body = append(append(body, notes...), "The last retro's proposals: "+last)
	if prompts != "" {
		body = append(body, prompts)
	}
	if cuts != "" {
		said += " The prompt cuts wait on you (" + cuts + ")."
	}
	if junk != "" {
		body = append([]string{junk}, body...) // first: a long entry is cut at its end
	}
	log := enter(title, strings.Join(body, "\n"))
	return func() {
		log()
		say("note", strings.Join(append([]string{said}, notes...), " "))
	}
}

// retroLog writes a retro's entry in the decisions log.
func (f *Factory) retroLog(title, why string) {
	if _, err := f.logAdd("rig-roll", LogIn{Kind: "retro", Title: ClipRunes(oneLine(title), logTitleMax), Why: ClipRunes(why, logWhyMax), retro: true}); err != nil {
		f.emit(Event{Kind: "error", Member: f.Lead(), Text: "The retro is not in the decisions log: " + err.Error()})
	}
}

// --- what the owner answers ---

// retroDo acts on the owner's answer to a proposal, before the answer is
// recorded: Yes carries the change out, No writes the refusal to the
// decisions log. It gives back what was done. Call without f.mu.
func (f *Factory) retroDo(card, args, answer, reason string) (string, error) {
	var slim slimPlan
	if json.Unmarshal([]byte(args), &slim) == nil && len(slim.Cuts) > 0 {
		return f.slimDo(card, slim, answer, reason)
	}
	var p retroProposal
	if err := json.Unmarshal([]byte(args), &p); err != nil {
		return "", errors.New("The proposal on this card could not be read.")
	}
	c := p.Change
	if answer != "yes" {
		why := "The owner gave no reason."
		if reason != "" {
			why = "The owner's reason: " + ClipRunes(reason, 1500)
		}
		if full := cmp.Or(c.Text, c.Command); full != "" {
			why += "\nThe change in full: " + ClipRunes(full, 1200)
		}
		why += "\nThe figures showed: " + ClipRunes(p.Shows, 600) + "\nShould move: " + ClipRunes(p.Figure, 300) + "\nCard: " + card
		e, err := f.logAdd("owner", LogIn{Kind: "decision", Title: ClipRunes(retroNo+oneLine(changeWords(c, f.MemberName)), logTitleMax), Why: ClipRunes(why, logWhyMax)})
		if err != nil {
			return "", err
		}
		return "Nothing was changed. The No is in the decisions log (" + e.ID + "), and later retros are told of it.", nil
	}
	switch c.kind() {
	case "task":
		return f.CreateTaskIn(f.Lead(), c.Title, c.Text, "", LaneBacklog)
	case "team_size":
		if err := f.setBounds(c.Role, *c.Lowest, *c.Highest, "you (Yes on "+card+", a retro proposal)"); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s runs %d to %d copies now.", f.MemberName(c.Role), *c.Lowest, *c.Highest), nil
	case "model":
		if err := f.PatchMember(c.Role, MemberPatch{Model: &c.Model}); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s runs on %s now.", f.MemberName(c.Role), c.Model), nil
	case "check":
		if err := f.PatchConfig(ConfigPatch{Check: &c.Command}); err != nil {
			return "", err
		}
		return "The check command is changed.", nil
	case "rule":
		if f.RoleOf(c.Member) == "" {
			return "", fmt.Errorf("The team has no member %q any more.", c.Member)
		}
		if err := f.addRule(c.Member, c.Text); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s has the rule now, under Rules on its Prompt page.", f.MemberName(c.Member)), nil
	}
	return "", errors.New("The proposal on this card could not be read.")
}

// retroCard refuses the Lead what would take a proposal's card, or the one
// about unmerged branches, from the owner's sight without an answer. Call with f.mu held.
func retroCard(it *Item) error {
	for _, d := range it.Decisions {
		if d.Kind == "branches" && d.open() {
			return fmt.Errorf("%s holds the card about unmerged branches (%s) that only the owner answers; it closes when they do.", it.ID, d.ID)
		}
		if d.Kind == "retro" && d.open() {
			return fmt.Errorf("%s holds a retro proposal (%s) that only the owner answers; it closes when they do.", it.ID, d.ID)
		}
	}
	return nil
}

// --- words ---

// oneLine puts a text on one line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// ClipRunes shortens a text to n characters, the mark of the cut included.
// Text for people or agents is shortened with it or with ClipLine.
func ClipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// CapitalFirst is s with its first letter in upper case.
func CapitalFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// sentence ends a text with a full stop.
func sentence(s string) string {
	if s = strings.TrimSpace(s); s == "" || strings.ContainsAny(s[len(s)-1:], ".!?") {
		return s
	}
	return s + "."
}

package factory

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"rigroll/internal/ofs"
)

// Parts of a plan (design 5.1). A planning stage may end its hand-over in a
// PARTS: block. When two or more of them can be built at the same time, the
// Lead has one turn with the plan before the build starts. On a split the
// task keeps one part, and rig-roll files each other part as a task of its
// own, which goes straight to the build.

// Split is what a task keeps of the split of its plan.
type Split struct {
	One   bool   `json:"one,omitempty"`   // it is built as one task after all
	Shown bool   `json:"shown,omitempty"` // a card showed the owner the split
	OK    bool   `json:"ok,omitempty"`    // the owner said Yes to it
	Filed bool   `json:"filed,omitempty"` // the other parts are tasks
	Keep  string `json:"keep,omitempty"`  // the key of the part this task builds
	Parts []Part `json:"parts,omitempty"`
}

// Part is one part of a split plan.
type Part struct {
	Key      string   `json:"key"`
	Title    string   `json:"title"`
	Files    []string `json:"files"`
	Needs    []string `json:"needs,omitempty"`
	Criteria []string `json:"criteria,omitempty"`
	Task     string   `json:"task,omitempty"` // set once it is filed
}

// SplitFrom is what the task of a part was filed with. Criteria and Plan are
// empty once the request was changed: the part is planned again.
type SplitFrom struct {
	Task     string   `json:"task"`
	Key      string   `json:"key"`
	Criteria []string `json:"criteria"`
	Plan     string   `json:"plan"`
	From     string   `json:"from,omitempty"`  // who wrote the plan
	Stage    string   `json:"stage,omitempty"` // in which stage
	Answers  []string `json:"answers,omitempty"`
}

// partsGate is the card that shows a split when no gate card did.
const partsGate = "parts"

func (s *Split) clone() *Split {
	if s == nil {
		return nil
	}
	c := *s
	c.Parts = slices.Clone(s.Parts)
	return &c
}

func (s *Split) part(key string) *Part {
	for i := range s.Parts {
		if s.Parts[i].Key == key {
			return &s.Parts[i]
		}
	}
	return nil
}

// planStage says whether a stage hands a task's plan straight to the build,
// of which nothing is done yet. Call with f.mu held.
func (f *Factory) planStage(it *Item, s *ofs.Stage) bool {
	st := f.implementStage()
	if st == nil || s == nil || s == st || len(s.To) != 1 || s.To[0].When != "" || s.To[0].Stage != st.Name {
		return false
	}
	return !slices.ContainsFunc(it.Run.Log, func(l StageRun) bool { return l.Stage == st.Name })
}

// buildsSideBySide says whether the builder can run two copies or more.
// Call with f.mu held, in a team with a build stage.
func (f *Factory) buildsSideBySide() bool {
	r := f.role(f.implementStage().Worker)
	if r == nil || r.Name == f.def.Foreman {
		return false
	}
	if p := f.st.Pins[r.Name]; p != nil {
		return p.N > 1
	}
	if f.st.Config.NoScale {
		return len(r.copies) > 1
	}
	return r.Highest > 1
}

// canSplit says whether the plan of this stage could still be split. Call
// with f.mu held.
func (f *Factory) canSplit(it *Item, s *ofs.Stage) bool {
	// A goal has its own pieces, a research team builds nothing, and a task
	// handed over goes back as one branch.
	return f.git && f.leadLike() && !f.def.Report && !f.def.Goals && !handedIn(it) &&
		it.PartOf == "" && it.Goal == nil && it.Split == nil && it.SplitFrom == nil &&
		it.Run.Conflict == nil && f.planStage(it, s) && f.buildsSideBySide()
}

// partsDue is what the Lead is to be asked about after this stage: the
// plan's parts, or why those it names cannot be built side by side. Both
// are empty when there is nothing to ask. Call with f.mu held.
func (f *Factory) partsDue(it *Item, s *ofs.Stage) ([]Part, string) {
	if !f.canSplit(it, s) {
		return nil, ""
	}
	return planParts(it.Run.Handover)
}

var (
	partsHead = regexp.MustCompile("(?m)^[\\s*#_>`-]*PARTS[*_]*:(.*)$")
	partKey   = regexp.MustCompile(`(?i)^(?:part\s+)?([a-z0-9_.-]{1,12})$`)
)

// planParts reads the last PARTS: block of a plan. It gives nothing for
// "PARTS: none" or a plan without the block, and says why for a block that
// cannot be split.
func planParts(plan string) ([]Part, string) {
	all := partsHead.FindAllStringSubmatchIndex(plan, -1)
	if len(all) == 0 {
		return nil, ""
	}
	last := all[len(all)-1]
	var pieces []Piece
	seen := map[string]bool{}
	bad := ""
	for _, line := range strings.Split(plan[last[1]:], "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") || line == "" && len(pieces) == 0 && bad == "" {
			continue
		}
		if !strings.Contains(line, "|") {
			break
		}
		fields := strings.Split(strings.Trim(line, "|"), "|")
		for i := range fields {
			fields[i] = strings.Trim(fields[i], " *`")
		}
		if len(fields) != 4 {
			bad = "A row does not have its four fields: " + line
			continue
		}
		m := partKey.FindStringSubmatch(strings.TrimLeft(fields[0], "- *"))
		files, hasFiles := cutLabel(fields[2], "files:")
		needs, hasNeeds := cutLabel(fields[3], "needs:")
		if m == nil || fields[1] == "" || !hasFiles || !hasNeeds {
			bad = "A row is not in the form asked: " + line
			continue
		}
		p := Piece{Key: strings.ToUpper(m[1]), Title: fields[1]}
		if seen[p.Key] {
			bad = "Two parts are named " + p.Key + "."
		}
		seen[p.Key] = true
		var err error
		if p.Files, err = cleanFiles(p.Key, strings.Split(strings.ReplaceAll(files, "`", ""), ",")); err != nil {
			bad = partWords(err)
		}
		for _, n := range strings.FieldsFunc(strings.ToUpper(needs), func(r rune) bool { return r == ',' || r == ' ' }) {
			if n = strings.Trim(n, "`*."); n != "" && n != "-" && n != "NONE" && n != "PART" && n != "AND" && n != "–" {
				p.Needs = append(p.Needs, n)
			}
		}
		pieces = append(pieces, p)
	}
	if bad != "" {
		return nil, bad
	}
	if len(pieces) < 2 {
		return nil, ""
	}
	if err := checkNeeds(pieces, nil); err != nil {
		return nil, partWords(err)
	}
	if !slices.ContainsFunc(pieces, func(a Piece) bool {
		return slices.ContainsFunc(pieces, func(b Piece) bool {
			return a.Key != b.Key && !waitsFor(pieces, a, b.Key) && !waitsFor(pieces, b, a.Key)
		})
	}) {
		return nil, "Each part waits for another, so none are built at the same time."
	}
	var out []Part
	for _, p := range pieces {
		out = append(out, Part{Key: p.Key, Title: p.Title, Files: p.Files, Needs: p.Needs})
	}
	return out, ""
}

func cutLabel(s, label string) (string, bool) {
	if len(s) < len(label) || !strings.EqualFold(s[:len(label)], label) {
		return "", false
	}
	return strings.TrimSpace(s[len(label):]), true
}

// waitsFor says whether p waits for the part key, itself or through others.
// The needs go in no circle (checkNeeds).
func waitsFor(all []Piece, p Piece, key string) bool {
	return slices.ContainsFunc(p.Needs, func(n string) bool {
		i := slices.IndexFunc(all, func(x Piece) bool { return x.Key == n })
		return n == key || i >= 0 && waitsFor(all, all[i], key)
	})
}

// partWords says a goal's refusal of pieces about parts.
func partWords(err error) string {
	return strings.NewReplacer("Pieces", "Parts", "Piece", "Part", "pieces", "parts").Replace(err.Error())
}

// ownCriteria are a task's criteria without the team's standing ones, which
// every part gets anyway. Call with f.mu held.
func (f *Factory) ownCriteria(it *Item) []string {
	standing := f.standingCriteria()
	var out []string
	for _, c := range it.Run.Criteria {
		if !slices.Contains(standing, c.Text) {
			out = append(out, c.Text)
		}
	}
	return out
}

func (f *Factory) partsPrompt(it *Item, parts []Part, criteria []string) string {
	var rows, form, crit strings.Builder
	for _, p := range parts {
		needs := strings.Join(p.Needs, ", ")
		if needs == "" {
			needs = "-"
		}
		fmt.Fprintf(&rows, "%s | %s | files: %s | needs: %s\n", p.Key, p.Title, strings.Join(p.Files, ", "), needs)
		fmt.Fprintf(&form, "PART %s covers: <numbers of the task's criteria>\n1. <criterion for part %s alone>\n", p.Key, p.Key)
	}
	for i, c := range criteria {
		fmt.Fprintf(&crit, "%d. %s\n", i+1, c)
	}
	if len(criteria) == 0 {
		crit.WriteString("The task has none of its own. Leave \"covers:\" empty.\n")
	}
	return fmt.Sprintf(`# %s: %s

The plan of this task names parts that can be built side by side. Decide before the build starts whether to split it. On a split this task keeps one part, and each other part becomes a task of its own that goes straight to the build, at once unless it needs another part.

rig-roll files those tasks from your answer: do not use task_create for them, whatever your own prompt says.

The plan, as it was handed over:

%s

The parts it names:

%s
The criteria of the whole task:

%s
Say no when the parts are small, under about 20 minutes of work each: every part has its own review, check and merge. You take all the parts or none.

Answer with the one line SPLIT: no, or else in exactly this form. Every criterion of the task is covered by at least one part, and each part has 1 to 5 criteria of its own that someone can check in that part alone.

SPLIT: yes
%s`, it.ID, it.Title, strings.TrimSpace(it.Run.Handover), rows.String(), crit.String(), form.String())
}

var (
	splitAnswer = regexp.MustCompile(`(?im)^[\s*#_]*SPLIT[*_]*:[\s*_]*(yes|no)\b`)
	coversRow   = regexp.MustCompile(`(?i)^[\s*#_-]*PART\s+([a-z0-9_.-]+?)[*_]*\s+covers\b[*_\s]*:(.*)$`)
	numberRE    = regexp.MustCompile(`\d+`)
)

// readSplit reads the Lead's answer, writing each part's criteria into
// parts. A non-empty why says why the answer cannot be used.
func readSplit(reply string, parts []Part, criteria int) (yes bool, why string) {
	all := splitAnswer.FindAllStringSubmatchIndex(reply, -1)
	if len(all) == 0 {
		return false, "it has no line SPLIT: yes or SPLIT: no"
	}
	last := all[len(all)-1]
	if strings.EqualFold(reply[last[2]:last[3]], "no") {
		return false, ""
	}
	got := map[string][]string{}
	covered := map[int]bool{}
	key := ""
	for _, line := range strings.Split(reply[last[1]:], "\n") {
		line = strings.TrimSpace(line)
		if m := coversRow.FindStringSubmatch(line); m != nil {
			key = strings.ToUpper(m[1])
			if !slices.ContainsFunc(parts, func(p Part) bool { return p.Key == key }) {
				return false, "the plan has no part " + key
			}
			for _, s := range numberRE.FindAllString(m[2], -1) {
				n, _ := strconv.Atoi(s)
				covered[n] = true
			}
			continue
		}
		m := criterionRow.FindStringSubmatch(line)
		if m == nil {
			if len(got[key]) > 0 {
				key = "" // the part's list has ended
			}
			continue
		}
		if c := strings.TrimSpace(strings.Trim(strings.TrimSpace(m[1]), "*_")); key != "" && c != "" {
			got[key] = append(got[key], c)
		}
	}
	for i, p := range parts {
		switch n := len(got[p.Key]); {
		case n == 0:
			return false, "part " + p.Key + " has no criteria"
		case n > MaxCriteria:
			return false, fmt.Sprintf("part %s has more than %d criteria", p.Key, MaxCriteria)
		}
		parts[i].Criteria = got[p.Key]
	}
	for n := 1; n <= criteria; n++ {
		if !covered[n] {
			return false, fmt.Sprintf("criterion %d of the task is covered by no part", n)
		}
	}
	return true, ""
}

// partsStep asks the Lead whether to split the plan, and keeps the answer.
// Call with f.mu held; it unlocks.
func (f *Factory) partsStep(it *Item, parts []Part, bad string) (bool, error) {
	say := func(text string) {
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
	}
	if bad != "" {
		it.Split = &Split{One: true}
		say("The parts at the end of the plan cannot be built side by side, so it is built as one task. " + bad)
		f.saveItem(it)
		f.mu.Unlock()
		return true, nil
	}
	f.seatCard(it)
	criteria := f.ownCriteria(it)
	prompt := f.partsPrompt(it, parts, criteria)
	gen, changes := it.Gen, len(it.Run.Changes)
	it.Summary = "The Lead is deciding whether to split the plan."
	f.saveItem(it)
	f.mu.Unlock()
	f.changed()
	var yes, aborted bool
	var why, reply string
	var err error
	for try, ask := 0, prompt; try < 2; try++ {
		reply, aborted, err = f.leadTurn(it.ID, "parts", ask, nil, try > 0)
		if err != nil || aborted {
			break
		}
		if yes, why = readSplit(reply, parts, len(criteria)); why == "" {
			break
		}
		ask = prompt + "\n\nYour answer could not be used: " + why + ". Write it again in exactly the form asked."
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if stoppedByHand(it) || f.moved(it, gen, "Lead answer (parts)") {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if aborted {
		f.park(it, LaneStopped, "")
		it.Summary = "Stopped while the Lead looked at the parts of the plan. Press Continue to go on."
		f.saveItem(it)
		return false, nil
	}
	if len(it.Run.Changes) != changes {
		return true, nil // it split the old criteria: asked again
	}
	switch {
	case why != "":
		it.Split = &Split{One: true}
		say("The Lead's answer on the split could not be used (" + why + "), so the plan is built as one task.")
	case !yes:
		it.Split = &Split{One: true}
		say("The Lead kept the plan as one task.")
	default:
		keep := slices.IndexFunc(parts, func(p Part) bool { return len(p.Needs) == 0 })
		parts[keep].Task = it.ID
		it.Split = &Split{Keep: parts[keep].Key, Parts: parts}
	}
	f.saveItem(it)
	return true, nil
}

// splitShown adds a proposed split to a gate card's lines, before the line on
// the answer's form. Call with f.mu held, for the card being raised.
func (f *Factory) splitShown(it *Item, ev []string) []string {
	s := it.Split
	if s == nil || s.One || s.Filed {
		return ev
	}
	s.Shown = true
	at := len(ev)
	if at > 0 && strings.HasPrefix(ev[at-1], "The answer should be: ") {
		at--
	}
	return slices.Insert(ev, at, append(s.lines(), "Yes keeps the split. Your own words build it as one task. No builds nothing.")...)
}

// lines say a proposed split in plain words.
func (s *Split) lines() []string {
	out := []string{}
	for _, p := range s.Parts {
		line := fmt.Sprintf("Part %s, %s: ", p.Key, p.Title)
		switch {
		case p.Key == s.Keep:
			line += "stays in this task"
		case len(p.Needs) > 0:
			line += "a task of its own, after part " + strings.Join(p.Needs, " and ")
		default:
			line += "a task of its own, started at once"
		}
		out = append(out, line+".")
	}
	return out
}

// splitGated takes the owner's answer on a gate card that showed the split.
func splitGated(it *Item, d *Decision) {
	if s := it.Split; s != nil && s.Shown && !s.Filed && !s.One {
		s.OK, s.One = d.Answer == "yes", d.Answer != "yes"
	}
}

// splitDue says whether a split still waits to be filed after this stage.
// Call with f.mu held.
func (f *Factory) splitDue(it *Item, s *ofs.Stage) bool {
	return it.Split != nil && !it.Split.One && !it.Split.Filed && f.planStage(it, s)
}

// splitSettled says whether a split may now be filed or dropped. In ask
// mode the owner says Yes first; where no gate card showed the split, one
// of its own asks. Call with f.mu held.
func (f *Factory) splitSettled(it *Item) bool {
	s := it.Split
	if d := lastGate(it, partsGate); d != nil && d.Answer != "" && !d.Used {
		d.Used = true
		s.OK, s.One = d.Answer == "yes", d.Answer != "yes"
		if d.Answer == "other" {
			it.Run.Answers = append(it.Run.Answers, "On the split: the owner answered: "+d.Text)
		}
		return true
	}
	if s.OK || f.st.Config.Auto {
		return true
	}
	f.raise(it, &Decision{Kind: "gate", Gate: partsGate,
		Question: fmt.Sprintf("Build this plan as %d tasks side by side?", len(s.Parts)),
		Evidence: append(s.lines(), "Yes files the parts. No, or your own words, builds it as one task.")})
	return false
}

// fileParts makes each part a task of its own and leaves this one its part.
// It can run again over its own half-done work: a part that has its task is
// not filed twice. Call with f.mu held.
func (f *Factory) fileParts(it *Item) {
	r, s := it.Run, it.Split
	ids := map[string]string{s.Keep: it.ID}
	for _, x := range f.items {
		if x.SplitFrom != nil && x.SplitFrom.Task == it.ID {
			ids[x.SplitFrom.Key] = x.ID
		}
	}
	var file func(key string) string
	file = func(key string) string {
		if ids[key] != "" {
			return ids[key]
		}
		p := s.part(key)
		var needs []string
		for _, n := range p.Needs {
			needs = append(needs, file(n))
		}
		text := fmt.Sprintf("Part %s of %s, %s.\n\nBuild part %s of the plan of %s, and only that part: the other parts are built by their own tasks.\n\nFiles this part owns: %s.\n\nThe whole request:\n\n%s",
			p.Key, it.ID, p.Title, p.Key, it.ID, strings.Join(p.Files, ", "), strings.TrimSpace(r.Request))
		ids[key] = f.openTask(LaneWaiting, text, p.Title, f.def.Foreman, r.Images, nil, func(x *Item) {
			x.SplitFrom = &SplitFrom{Task: it.ID, Key: p.Key, Criteria: p.Criteria, Plan: r.Handover, From: r.From, Stage: r.Stage, Answers: slices.Clone(r.Answers)}
		}, needs...)
		return ids[key]
	}
	var others, said []string
	for i := range s.Parts {
		p := &s.Parts[i]
		p.Task = file(p.Key)
		if p.Key != s.Keep {
			others = append(others, p.Task)
			said = append(said, fmt.Sprintf("%s (part %s, %s)", p.Task, p.Key, p.Title))
		}
	}
	s.Filed = true
	keep := s.part(s.Keep)
	assumptions := f.assumptions(it.ID)
	if len(r.Changes) == 0 { // else the Lead's newer list stays (criteria.go)
		r.Criteria = nil
		for _, text := range append(f.standingCriteria(), keep.Criteria...) {
			r.Criteria = append(r.Criteria, Criterion{Text: text})
		}
	}
	f.writeBrief(it, assumptions)
	// What waited for the whole task waits for all its parts. Saved before
	// this task says Filed, so a restart does it again.
	for _, x := range f.items {
		if x == it || !isTask(x) || !inList(x.Needs, it.ID) || x.SplitFrom != nil && x.SplitFrom.Task == it.ID ||
			x.Lane == LaneDone || !unstarted(x) && x.Lane != LaneBlocked {
			continue
		}
		needs := slices.Clone(x.Needs)
		for _, id := range others {
			if !inList(needs, id) {
				needs = append(needs, id)
			}
		}
		f.setNeeds(x, needs, "lead")
		f.saveItem(x)
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", At: now(), Text: fmt.Sprintf("Split into %s. This task keeps part %s, %s, and its criteria now cover that part only.", strings.Join(said, " and "), keep.Key, keep.Title)})
	f.saveItem(it)
	f.saveState()
	f.wakeEngine()
}

// startPart sends the task of a part straight to the build, with the plan as
// its first hand-over: the part was planned already. It says false when the
// team has no build stage. Call with f.mu held, once its branch is made.
func (f *Factory) startPart(it *Item) bool {
	st := f.implementStage()
	if st == nil {
		return false
	}
	r, from := it.Run, it.SplitFrom
	f.setBrief(it, "")
	r.Handover, r.From, r.Answers = from.Plan, from.From, slices.Clone(from.Answers)
	f.keepHandover(it, from.Stage, from.From, from.Plan)
	f.advance(it, "work", st.Name)
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", At: now(), Text: fmt.Sprintf("Started %s, part %s of the plan of %s. %s builds it (%s).%s", it.ID, from.Key, from.Task, f.memberName(st.Worker), st.Name, branchLine(it, f))})
	f.saveItem(it)
	return true
}

// dropSplit forgets a split that filed nothing, when the task starts again or
// gets a new hand-over. One with a part filed stays, so that it is finished;
// "built as one" stays unless the task starts over. Call with f.mu held.
func (f *Factory) dropSplit(it *Item) {
	s := it.Split
	if s == nil || s.Filed || it.Run.Step != "start" && s.One {
		return
	}
	for _, x := range f.items {
		if x.SplitFrom != nil && x.SplitFrom.Task == it.ID {
			return
		}
	}
	it.Split = nil
}

// replanPart drops what a part was filed with when its request is changed:
// it was made from the old words.
func replanPart(it *Item) {
	if it.SplitFrom != nil {
		c := *it.SplitFrom // snapshots share the old one
		c.Criteria, c.Plan, c.Answers = nil, "", nil
		it.SplitFrom = &c
	}
}

// partCriteria are the criteria of the one part a task builds, or nil.
func partCriteria(it *Item) []string {
	if it.SplitFrom != nil {
		return it.SplitFrom.Criteria
	}
	if s := it.Split; s != nil && s.Filed {
		return s.part(s.Keep).Criteria
	}
	return nil
}

// partLine tells who builds and judges a part that the rest of the plan is
// not this task's. Call with f.mu held.
func (f *Factory) partLine(it *Item) string {
	var s *Split
	var key, from string
	switch {
	case it.SplitFrom != nil:
		key, from = it.SplitFrom.Key, it.SplitFrom.Task
		if x := f.find(from); x != nil {
			s = x.Split
		}
	case it.Split != nil && it.Split.Filed:
		s, key = it.Split, it.Split.Keep
	default:
		return ""
	}
	rest := "other tasks, split from " + from
	if s != nil {
		var others []string
		for _, p := range s.Parts {
			if p.Key != key && p.Task != "" {
				others = append(others, fmt.Sprintf("part %s in %s", p.Key, p.Task))
			}
		}
		if len(others) > 0 {
			rest = strings.Join(others, ", ")
		}
	}
	if it.SplitFrom != nil && it.SplitFrom.Plan == "" {
		return fmt.Sprintf("This task is part %s of the plan of %s, and its request was changed since: follow the request. The rest of that plan is built by %s: do not do that work unless the request asks for it, and do not count it as missing here.", key, from, rest)
	}
	return fmt.Sprintf("Build and judge only part %s of the plan. The rest is built by %s: do not do that work, and do not count it as missing here.", key, rest)
}

// partsAsk asks the planning stage for the form rig-roll reads. Call with
// f.mu held.
func (f *Factory) partsAsk(it *Item, s *ofs.Stage) string {
	if !f.canSplit(it, s) {
		return ""
	}
	return `## Parts that can be built side by side

rig-roll reads the end of your hand-over. When two or more parts of the plan can be built at the same time by different builders, without touching the same file, write each part's steps under its own heading (Part A, Part B) and end your hand-over with this block, one row a part:

PARTS:
A | <title> | files: <file>, <file> | needs: -
B | <title> | files: <file> | needs: -

"needs" names the parts that must be merged before that one starts, or is "-". Otherwise, also when the parts are too small to be worth a task each, end with the one line PARTS: none

`
}

// withParts adds the parts of a split task to needs that name it newly, so
// that what waits for the whole task waits for all its parts. Call with
// f.mu held.
func (f *Factory) withParts(id string, needs []string) ([]string, error) {
	self := f.find(id)
	out := needs
	for _, n := range needs {
		x := f.find(n)
		if x == nil || x.Split == nil || !x.Split.Filed ||
			self != nil && (inList(self.Needs, n) || self.SplitFrom != nil && self.SplitFrom.Task == n) {
			continue
		}
		for _, p := range x.Split.Parts {
			if p.Task == id || inList(out, p.Task) || f.find(p.Task) == nil {
				continue
			}
			if err := f.needCircle(id, p.Task); err != nil {
				return nil, err
			}
			out = append(out, p.Task)
		}
	}
	return out, nil
}

// partsHold refuses new tasks while the Lead looks at a plan whose parts
// rig-roll files itself, so none is filed twice. Call with f.mu held.
func (f *Factory) partsHold() error {
	for _, t := range f.st.LeadQueue {
		if x := f.items[t.Task]; t.Running && (t.Kind == "parts" || t.Kind == "gate" && x != nil && x.Split != nil) {
			return errors.New("rig-roll files this plan's parts from your SPLIT answer, so do not create them. Create other tasks in a later turn.")
		}
	}
	return nil
}

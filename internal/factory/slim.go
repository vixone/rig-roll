package factory

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"rigroll/internal/ofs"
	"rigroll/internal/skills"
	"rigroll/internal/store"
)

// A retro keeps the members' prompts slim (design 8.10). Its turn shows what
// each seat's session starts with and how often its tools and skills were
// used; the Lead's answer names, per seat, lines to cut and tools and skills
// to switch off. A member's own sections, skills and tools change at once, as
// its notes do (cleanup.go): a copy first, the plan saved in state.json, no Pi
// started again. Rules, and anything of the Lead's, go on one card for the
// owner.

// promptCut is one change to a seat's prompt: lines of a section, or a tool
// or skill switched off (On: back on).
type promptCut struct {
	ID      string `json:"id"` // K-<retro>-<n>
	Role    string `json:"role"`
	Section string `json:"section,omitempty"` // its key
	Old     string `json:"old,omitempty"`     // the lines before
	New     string `json:"new,omitempty"`     // and after
	After   string `json:"after,omitempty"`   // the line Old stood after, "" at the top
	Tool    string `json:"tool,omitempty"`
	Skill   string `json:"skill,omitempty"`
	On      bool   `json:"on,omitempty"`
	Why     string `json:"why,omitempty"`
	Back    string `json:"back,omitempty"` // the cut this puts back
	Card    string `json:"card,omitempty"` // it waits for the owner's Yes there
	Done    bool   `json:"done,omitempty"`
	Failed  string `json:"failed,omitempty"` // why it was not made
}

// slimPlan is what is written at once, or on a Yes, kept until it is done.
type slimPlan struct {
	N     int               `json:"n"`
	Card  string            `json:"card,omitempty"`
	Dir   string            `json:"dir"` // the copies, from the state folder
	Files []slimFile        `json:"files,omitempty"`
	Cuts  []promptCut       `json:"cuts,omitempty"`
	Sizes map[string][2]int `json:"sizes,omitempty"` // by role: before, after
	Left  []string          `json:"left,omitempty"`  // what was left out
}

type slimFile struct {
	Role   string `json:"role"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// slimState is what the retro keeps about prompts (retro.go).
type slimState struct {
	Slim *slimPlan `json:"slim,omitempty"`
	// Cuts are the last retro's, and older ones whose card is still open;
	// Sizes every seat's size before them.
	Cuts  []promptCut    `json:"cuts,omitempty"`
	Sizes map[string]int `json:"sizes,omitempty"`
	// CardDone is the last card written, for a Yes that a restart kept from
	// being recorded, and CardSaid what to answer it when a write failed.
	CardDone string `json:"cardDone,omitempty"`
	CardSaid string `json:"cardSaid,omitempty"`
}

// cutsCard is the Action of the card, and its Args a slimPlan with the cuts.
const cutsCard = "cuts"

// --- sizes ---

// estTokens is a text's size in estimated tokens.
func estTokens(s string) int { return (utf8.RuneCountInString(s) + 3) / 4 }

type sized struct {
	name   string
	tokens int
	path   string // a skill's
}

// seatSize is what a seat's session starts with.
type seatSize struct {
	sec         map[string]string // its own sections, from disk
	fault       string            // why they could not be read
	rigroll     int
	skills      []sized
	tools       []sized
	toolsListed bool // its Pi has told its tools
}

func (s seatSize) total() int {
	n := s.rigroll
	for _, v := range s.sec {
		n += estTokens(v)
	}
	for _, l := range [][]sized{s.skills, s.tools} {
		for _, x := range l {
			n += x.tokens
		}
	}
	return n
}

// diskSections reads a member's prompt as it is in its file.
func (f *Factory) diskSections(role string) (body string, sec map[string]string, err error) {
	_, body, _, err = readPrompt(f.workerPath(role))
	if err != nil {
		return "", nil, err
	}
	body = strings.ReplaceAll(body, "\r\n", "\n")
	return body, ParseSections(body), nil
}

func skillSize(s memberSkill) int {
	about := ""
	if s.added != nil {
		about = s.added.Description
	} else {
		about = skills.About(s.path)
	}
	return estTokens(fmt.Sprintf("  <skill>\n    <name>%s</name>\n    <description>%s</description>\n    <location>%s</location>\n  </skill>\n", s.name, about, s.path))
}

func toolSize(t ToolInfo) int { return estTokens(t.Name + t.Description + t.Parameters) }

// seatSize measures a seat. Call with f.mu held.
func (f *Factory) seatSize(role string) seatSize {
	var out seatSize
	var err error
	if _, out.sec, err = f.diskSections(role); err != nil {
		out.fault = err.Error()
	}
	if m := f.member(role); m != nil {
		text := f.composePrompt(m, f.work)
		text, _, _ = strings.Cut(text, "\n## Your handover note from your previous session\n")
		own := strings.TrimSpace(f.def.Workers[role].Prompt)
		out.rigroll = estTokens(strings.Replace(text, own, "", 1))
	}
	off := f.toolsOff(role)
	for _, s := range f.skillsOf(role, f.work) {
		if !slices.Contains(off, "skill:"+s.name) && f.skillFault(s) == "" {
			out.skills = append(out.skills, sized{s.name, skillSize(s), s.path})
		}
	}
	if ms := f.st.Members[role]; ms != nil {
		out.toolsListed = len(ms.Tools) > 0
		drops := f.droppedAlone()
		for _, t := range ms.Tools {
			if t.Active && !slices.Contains(off, t.Name) && !slices.Contains(drops, t.Name) {
				out.tools = append(out.tools, sized{name: t.Name, tokens: toolSize(t)})
			}
		}
	}
	return out
}

// --- uses ---

type seatUses struct {
	tools map[string]int
	reads []string
	// oldSkills: a summary from before rig-roll noted what was read is in
	// the period.
	oldSkills bool
}

// promptUses is what each seat used from since to end. all is false when not
// every session could be read.
func (f *Factory) promptUses(since, end time.Time) (map[string]*seatUses, bool) {
	sessions, read, total := f.sessions(costWait)
	whose := f.owners()
	out := map[string]*seatUses{}
	in := func(t time.Time) bool { return !t.Before(since) && !t.After(end) }
	for _, s := range sessions {
		seat, _, _ := whose(s.ID)
		u := out[seat]
		if u == nil {
			u = &seatUses{tools: map[string]int{}}
			out[seat] = u
		}
		for _, r := range s.Results {
			if in(r.At) {
				u.tools[r.Tool]++
			}
		}
		for _, r := range s.Reads {
			if in(r.At) {
				u.reads = append(u.reads, r.Path)
			}
		}
		u.oldSkills = u.oldSkills || !s.SkillsCounted && !s.Last.Before(since)
	}
	return out, read == total
}

// skillRead says whether reading a file at read used the skill at path.
func (f *Factory) skillRead(path, read string) bool {
	if !strings.HasSuffix(path, ".md") {
		path = filepath.Join(path, "SKILL.md")
	}
	path, read = filepath.ToSlash(path), filepath.ToSlash(filepath.Clean(read))
	if path == read {
		return true
	}
	under := func(dir string) bool { return strings.HasPrefix(path, filepath.ToSlash(dir)+"/") }
	// A skill of the project is read in the folder the member works in.
	if under(f.work) || under(f.Project) && !under(f.dir) {
		parts := strings.Split(path, "/")
		return strings.HasSuffix("/"+read, "/"+strings.Join(parts[max(0, len(parts)-2):], "/"))
	}
	return false
}

// --- what the Lead gets ---

// slimList is the retro's part about the prompts, and the sum of each section
// shown, by role and key. The caller does not hold f.mu.
func (f *Factory) slimList(r retro, at string) (string, map[string]map[string]string) {
	since, end := retroFrom(r.At), atTime(at)
	uses, all := f.promptUses(since, end)
	lanes, moves, _ := f.flowInputs()
	sums := map[string]map[string]string{}

	f.mu.Lock()
	defer f.mu.Unlock()
	var b strings.Builder
	b.WriteString("\n## The prompts to keep slim\n\n")
	b.WriteString(f.named("A prompt is sent with every turn. Keep each as short as it can be without making the work worse. " +
		"Look for lines that are doubled, overridden by a later line, contradicting, out of date, or that change nothing the member does, and for skills and tools a member does not need. " +
		"Give each cut one line on why nothing is lost. Rare use alone is no reason: some things are for rare cases, and rig-roll itself uses some (the Lead's skill slop-check carries the retro's look at junk code). " +
		"The text rig-roll adds is not in these files: only a change to rig-roll shortens it, so a team whose project is rig-roll may propose one as a task. " +
		"Cutting nothing is a valid answer."))
	if slices.ContainsFunc(f.skillsOf(f.def.Foreman, f.work), func(s memberSkill) bool { return s.name == taskWriting }) {
		b.WriteString(" What a role prompt holds and leaves out: the skill " + taskWriting + ", role-prompts.md.")
	}
	when := "in all sessions so far"
	if r.At != "" {
		when = "since the last retro"
	}
	b.WriteString("\n\nSizes are estimated tokens; AGENTS.md and Pi's own prompt are not counted. Uses are " + when + ".\n")

	for _, ro := range f.roles {
		s := f.seatSize(ro.Name)
		u := uses[ro.Name]
		if u == nil {
			u = &seatUses{}
		}
		fmt.Fprintf(&b, "\n### %s (%s): about %s tokens\n\n", ro.Name, f.memberName(ro.Name), thousands(s.total()))
		var secs []string
		for _, sec := range Sections {
			if v := s.sec[sec.Key]; v != "" {
				secs = append(secs, fmt.Sprintf("%s (%s) %s", sec.Heading, sec.Key, thousands(estTokens(v))))
			}
		}
		if s.fault != "" {
			b.WriteString("- Its own sections could not be read, so none can be cut: " + oneLine(s.fault) + "\n")
		} else {
			fmt.Fprintf(&b, "- Sections: %s.\n", cmp.Or(strings.Join(secs, "; "), "none"))
			sums[ro.Name] = map[string]string{}
			for _, sec := range Sections {
				sums[ro.Name][sec.Key] = textSum(s.sec[sec.Key])
			}
		}
		fmt.Fprintf(&b, "- rig-roll's text: %s.\n", thousands(s.rigroll))
		var list []string
		for _, k := range s.skills {
			n := 0
			for _, p := range u.reads {
				if f.skillRead(k.path, p) {
					n++
				}
			}
			used := countWords(n)
			switch {
			case !all || u.oldSkills && n == 0:
				used = "uses not known"
			case u.oldSkills:
				used = "used at least " + thousands(n) + "×"
			}
			list = append(list, fmt.Sprintf("%s (%s, %s)", k.name, thousands(k.tokens), used))
		}
		fmt.Fprintf(&b, "- Skills: %s.\n", cmp.Or(strings.Join(list, "; "), "none"))
		list = nil
		for _, t := range s.tools {
			used := countWords(u.tools[t.name])
			if !all {
				used = "uses not known"
			}
			list = append(list, fmt.Sprintf("%s (%s, %s)", t.name, thousands(t.tokens), used))
		}
		none := "none"
		if !s.toolsListed {
			none = "not known before its first start"
		}
		fmt.Fprintf(&b, "- Tools: %s.\n", cmp.Or(strings.Join(list, "; "), none))
		for _, sec := range Sections {
			// The Rules stand above, with every member's.
			if v := s.sec[sec.Key]; v != "" && sec.Key != "rules" {
				fmt.Fprintf(&b, "\n#### %s: %s\n\n%s\n", ro.Name, sec.Heading, v)
			}
		}
	}

	b.WriteString("\n### What the last retro cut\n\n")
	b.WriteString(f.lastCuts(r))
	before, now := 0, 0
	for _, x := range sendBacks(lanes, moves) {
		switch t := atTime(x.at); {
		case t.IsZero() || t.After(end):
		case !t.Before(since):
			now++
		case r.At != "" && !t.Before(retroFrom(r.Prev)):
			before++
		}
	}
	if r.At != "" {
		fmt.Fprintf(&b, "\nTasks were sent back %d %s since the last retro, and %d %s in the period before.\n", now, plural2(now, "time", "times"), before, plural2(before, "time", "times"))
	}
	return b.String(), sums
}

func countWords(n int) string {
	if n == 0 {
		return "not used"
	}
	return "used " + thousands(n) + "×"
}

func textSum(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

// lastCuts is what the last retro cut and how it stands. Call with f.mu held.
func (f *Factory) lastCuts(r retro) string {
	if len(r.Cuts) == 0 {
		return "Nothing.\n"
	}
	var b strings.Builder
	for _, c := range r.Cuts {
		state := "not made"
		_, d := f.findDecision(c.Card)
		switch {
		case c.Done:
			state = "made"
		case c.Failed != "":
			state = "not made: " + c.Failed
		case d == nil:
		case d.open():
			state = "waits for the owner on " + d.ID
		case d.Answer == "no":
			state = "the owner said No"
		default:
			state = "not made: " + d.Result
		}
		fmt.Fprintf(&b, "- %s, %s: %s. %s Now: %s\n", c.ID, f.memberName(c.Role), c.words(200), sentence(CapitalFirst(oneLine(c.Why))), sentence(CapitalFirst(oneLine(state))))
	}
	var sizes []string
	for _, ro := range f.roles {
		if was, ok := r.Sizes[ro.Name]; ok {
			sizes = append(sizes, fmt.Sprintf("%s %s before its cuts, %s now", f.memberName(ro.Name), thousands(was), thousands(f.seatSize(ro.Name).total())))
		}
	}
	if len(sizes) > 0 {
		b.WriteString("Sizes: " + strings.Join(sizes, "; ") + ".\n")
	}
	b.WriteString("If the work got worse and a cut may be why, put it back: name its id under back, for that member. Only one that was made can be.\n")
	return b.String()
}

const slimForm = "\n\nprompts is the slimming, by the seat names above; leave it out when nothing is to change. " +
	"section is role, does, never, report, done, facts or rules. old is whole lines copied exactly from that section, found there once; new is shorter, or \"\" to take the lines out, and has no ## heading. " +
	"off names a tool or a skill. why is one line on why nothing is lost. back lists ids of the last retro's cuts to put back. " +
	"rig-roll makes the cuts to members' own sections, tools and skills at once, after saving a copy; cuts to Rules and everything of the Lead's own go on one card for the owner."

// --- what the Lead gives ---

// words is the cut in a few words, its texts clipped to n characters.
func (c promptCut) words(n int) string {
	sw := "switched off"
	if c.On {
		sw = "switched on"
	}
	switch {
	case c.Tool != "":
		return sw + " the tool " + c.Tool
	case c.Skill != "":
		return sw + " the skill " + c.Skill
	}
	heading := c.Section
	for _, s := range Sections {
		if s.Key == c.Section {
			heading = s.Heading
		}
	}
	quote := func(s string) string { return "“" + ClipRunes(oneLine(s), n) + "”" }
	switch {
	case c.Back != "" && c.Old == "":
		return "put back in " + heading + ": " + quote(c.New)
	case c.New == "":
		return "cut from " + heading + ": " + quote(c.Old)
	}
	return "in " + heading + " " + quote(c.Old) + " became " + quote(c.New)
}

// full is the cut on the card: everything a Yes changes.
func (c promptCut) full(name string) string {
	var b strings.Builder
	switch {
	case c.Tool != "" || c.Skill != "":
		fmt.Fprintf(&b, "%s: %s", name, strings.Replace(c.words(0), "switched", "switch", 1))
	default:
		heading := c.Section
		for _, s := range Sections {
			if s.Key == c.Section {
				heading = s.Heading
			}
		}
		fmt.Fprintf(&b, "%s, %s.\nOld lines:\n%s\nNew lines:\n%s", name, heading, cmp.Or(c.Old, "(none: lines are added)"), cmp.Or(c.New, "(none: the lines go)"))
		if c.Old == "" && c.After != "" {
			b.WriteString("\nThey go after the line:\n" + c.After)
		}
	}
	switch {
	case c.Back != "":
		b.WriteString("\nWhy: it puts back " + c.Back + ".")
	default:
		b.WriteString("\nWhy: " + c.Why)
	}
	return b.String()
}

func sameLine(a, b string) bool {
	return strings.TrimRight(a, " \t") == strings.TrimRight(b, " \t")
}

// findLines is where the lines of old stand in lines, and how often.
func findLines(lines []string, old string) (at, n int) {
	o := strings.Split(old, "\n")
	for i := 0; i+len(o) <= len(lines); i++ {
		if slices.EqualFunc(lines[i:i+len(o)], o, sameLine) {
			at, n = i, n+1
		}
	}
	return at, n
}

// edit makes a cut of lines in a section's text. A cut of the Lead's notes
// where it was, for putting it back.
func (c *promptCut) edit(text string) (string, error) {
	var lines []string
	if text != "" {
		lines = strings.Split(text, "\n")
	}
	var put []string
	if c.New != "" {
		put = strings.Split(c.New, "\n")
	}
	at, end := len(lines), len(lines)
	if c.Old != "" {
		i, n := findLines(lines, c.Old)
		if n != 1 {
			return "", fmt.Errorf("the lines “%s” are not in that section exactly once", ClipRunes(oneLine(c.Old), 80))
		}
		at, end = i, i+strings.Count(c.Old, "\n")+1
		if c.Back == "" {
			c.After = ""
			for j := i - 1; j >= 0 && c.After == ""; j-- {
				c.After = strings.TrimRight(lines[j], " \t")
			}
		}
		if put == nil && end < len(lines) && lines[end] == "" && (at == 0 || lines[at-1] == "") {
			end++ // not two blank lines where the text was
		}
	} else {
		if _, n := findLines(lines, c.New); n > 0 {
			return "", fmt.Errorf("the lines “%s” are there already", ClipRunes(oneLine(c.New), 80))
		}
		if c.After == "" {
			at, end = 0, 0
		} else if i, n := findLines(lines, c.After); n == 1 {
			at, end = i+1, i+1
		}
	}
	return strings.TrimSpace(strings.Join(slices.Concat(lines[:at], put, lines[end:]), "\n")), nil
}

// buildSlim works out what cuts change in what is there now. An error says
// which member's part cannot be made. It fills in each cut's After. Call with
// f.mu held.
func (f *Factory) buildSlim(n int, cuts []promptCut) (*slimPlan, error) {
	at := time.Now().UTC()
	p := &slimPlan{N: n, Dir: filepath.Join("backups", fmt.Sprintf("prompts-%s-%d", at.Format("20060102T150405Z"), n)), Cuts: slices.Clone(cuts), Sizes: map[string][2]int{}}
	texts := map[string]map[string]string{} // by role, what changes
	off := map[string][]string{}
	for i := range p.Cuts {
		c := &p.Cuts[i]
		name := f.memberName(c.Role)
		fail := func(err error) (*slimPlan, error) { return nil, fmt.Errorf("%s: %w", name, err) }
		if f.role(c.Role) == nil {
			return fail(errors.New("the team has no such member any more"))
		}
		size, ok := p.Sizes[c.Role]
		if !ok {
			t := f.seatSize(c.Role).total()
			size = [2]int{t, t}
			off[c.Role] = f.toolsOff(c.Role)
		}
		if c.Section != "" {
			body, sec, err := f.diskSections(c.Role)
			if err != nil {
				return fail(err)
			}
			if texts[c.Role] == nil {
				texts[c.Role] = map[string]string{}
				p.Files = append(p.Files, slimFile{Role: c.Role, Before: body})
			}
			was, ok := texts[c.Role][c.Section]
			if !ok {
				was = sec[c.Section]
			}
			now, err := c.edit(was)
			if err != nil {
				return fail(err)
			}
			texts[c.Role][c.Section] = now
			size[1] += estTokens(now) - estTokens(was)
		} else {
			key, tokens := c.Tool, 0
			if c.Skill != "" {
				key = "skill:" + c.Skill
				k := slices.IndexFunc(f.skillsOf(c.Role, f.work), func(s memberSkill) bool { return s.name == c.Skill })
				if k < 0 {
					return fail(fmt.Errorf("it has no skill %q", c.Skill))
				}
				tokens = skillSize(f.skillsOf(c.Role, f.work)[k])
			} else if ms := f.st.Members[c.Role]; ms != nil {
				k := slices.IndexFunc(ms.Tools, func(t ToolInfo) bool { return t.Name == c.Tool && t.Active })
				if k >= 0 {
					tokens = toolSize(ms.Tools[k])
				} else if !c.On {
					return fail(fmt.Errorf("it has no tool %q", c.Tool))
				}
			}
			is := slices.Contains(off[c.Role], key)
			switch {
			case c.On && !is:
				return fail(fmt.Errorf("%s is on already", cmp.Or(c.Tool, c.Skill)))
			case !c.On && is:
				return fail(fmt.Errorf("%s is off already", cmp.Or(c.Tool, c.Skill)))
			case c.On:
				off[c.Role] = without(off[c.Role], key)
				size[1] += tokens
			default:
				off[c.Role] = append(off[c.Role], key)
				size[1] -= tokens
			}
		}
		p.Sizes[c.Role] = size
	}
	for i := range p.Files {
		s := &p.Files[i]
		body, _, err := mergeSections(f.memberName(s.Role), s.Before, texts[s.Role])
		if err != nil {
			return nil, err
		}
		s.After = body
	}
	return p, nil
}

// memberCuts reads a member's part of the answer. sums are the sections the
// turn showed, last the cuts that may be put back.
func (f *Factory) memberCuts(role string, raw json.RawMessage, sums map[string]string, last []promptCut) ([]promptCut, error) {
	var in struct {
		Cut []struct {
			Section, Old, New, Why string
		} `json:"cut"`
		Off []struct {
			Tool, Skill, Why string
		} `json:"off"`
		Back []string `json:"back"`
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return nil, fmt.Errorf("it could not be read: %w", err)
	}
	var sec map[string]string
	unchanged := func(key string) error {
		if sec == nil {
			var err error
			if _, sec, err = f.diskSections(role); err != nil {
				return err
			}
		}
		if sums[key] != textSum(sec[key]) {
			return fmt.Errorf("its section %s changed since the turn was asked for, or could not be read then", key)
		}
		return nil
	}
	lines := func(s string) string { return strings.Trim(strings.ReplaceAll(s, "\r\n", "\n"), "\n") }
	var out []promptCut
	for _, x := range in.Cut {
		c := promptCut{Role: role, Section: sectionKey(x.Section), Old: lines(x.Old), New: lines(x.New), Why: oneLine(x.Why)}
		switch {
		case c.Section == "":
			return nil, fmt.Errorf("a prompt has no section %q", ClipRunes(x.Section, 40))
		case strings.TrimSpace(c.Old) == "" || c.Why == "":
			return nil, errors.New("a cut needs old and why")
		case utf8.RuneCountInString(strings.TrimSpace(c.New)) >= utf8.RuneCountInString(strings.TrimSpace(c.Old)):
			return nil, errors.New("new has to be shorter than old")
		case strings.HasPrefix(c.New, "## ") || strings.Contains(c.New, "\n## "):
			return nil, errors.New("new may not hold a ## heading")
		}
		if err := unchanged(c.Section); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	for _, x := range in.Off {
		c := promptCut{Role: role, Tool: strings.TrimSpace(x.Tool), Skill: strings.TrimSpace(x.Skill), Why: oneLine(x.Why)}
		if (c.Tool == "") == (c.Skill == "") || c.Why == "" {
			return nil, errors.New("off needs one tool or one skill, and why")
		}
		out = append(out, c)
	}
	var back []int // in last
	for _, id := range in.Back {
		id = strings.ToUpper(strings.TrimSpace(id))
		k := slices.IndexFunc(last, func(c promptCut) bool { return c.ID == id && c.Role == role && c.Done })
		if k < 0 {
			return nil, fmt.Errorf("%q is no cut of the last retro that was made for it", ClipRunes(id, 40))
		}
		back = append(back, k)
	}
	// Undone newest first, whatever order the answer lists them: each then
	// finds the line it stood after, and the lines keep their order.
	slices.Sort(back)
	slices.Reverse(back)
	for _, k := range back {
		c := last[k]
		b := promptCut{Role: role, Section: c.Section, Old: c.New, New: c.Old, After: c.After, Tool: c.Tool, Skill: c.Skill, On: !c.On && c.Section == "", Back: c.ID, Why: "put back " + c.ID}
		if b.Section != "" {
			if err := unchanged(b.Section); err != nil {
				return nil, err
			}
		}
		out = append(out, b)
	}
	return out, nil
}

// onCard says whether a cut waits for the owner: the Rules are his, and the
// Lead does not change its own prompt.
func (f *Factory) onCard(c promptCut) bool { return c.Role == f.def.Foreman || c.Section == "rules" }

// planSlim takes the prompts part of a retro's answer: it keeps what is to be
// written at once, raises the card, and gives the figures for the retro's
// entry and the line about the card. readable says the answer's proposals
// were read. Call with f.notesMu and f.mu held.
func (f *Factory) planSlim(n int, t *leadTurn, ans retroAnswer, readable bool) (figures, card string) {
	r := f.st.Retro
	part := len(ans.Prompts) > 0 && string(ans.Prompts) != "null"
	if !readable && !part && ans.promptsErr == nil {
		return "", ""
	}
	var left []string
	leave := func(form string, args ...any) {
		left = append(left, ClipRunes(oneLine(fmt.Sprintf(form, args...)), 500))
	}
	by := map[string]json.RawMessage{}
	err := ans.promptsErr
	if err == nil && part {
		err = json.Unmarshal(ans.Prompts, &by)
	}
	if err != nil {
		by = nil
		leave("the whole prompts part, because it could not be read: %v", err)
	}
	var once, wait []promptCut
	id := 0
	for _, ro := range f.roles {
		raw, ok := by[ro.Name]
		if !ok {
			continue
		}
		delete(by, ro.Name)
		cuts, err := f.memberCuts(ro.Name, raw, t.PromptSums[ro.Name], r.Cuts)
		if err == nil {
			var p *slimPlan
			if p, err = f.buildSlim(n, cuts); err == nil {
				cuts = p.Cuts
			}
		}
		if err != nil {
			leave("all of %s's part, so nothing of its prompt changed: %v", f.memberName(ro.Name), err)
			continue
		}
		for _, c := range cuts {
			id++
			c.ID = fmt.Sprintf("K-%d-%d", n, id)
			if f.onCard(c) {
				wait = append(wait, c)
			} else {
				once = append(once, c)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(by)) {
		leave("%q, because the team has no such member", ClipRunes(name, 80))
	}

	sizes := map[string]int{}
	for _, ro := range f.roles {
		sizes[ro.Name] = f.seatSize(ro.Name).total()
	}
	var plan *slimPlan
	if len(once) > 0 {
		if plan, err = f.buildSlim(n, once); err != nil {
			leave("every cut made at once: %v", err)
			plan, once = nil, nil
		}
	}
	if plan == nil && len(left) > 0 {
		plan = &slimPlan{N: n}
	}
	if plan != nil {
		plan.Left = left
		r.Slim = plan
	}
	if len(wait) > 0 {
		card = f.raiseCuts(n, wait)
		for i := range wait {
			wait[i].Card = card
		}
	}
	// A card that is still open keeps its cuts for the retro after its answer.
	keep := slices.DeleteFunc(slices.Clone(r.Cuts), func(c promptCut) bool {
		_, d := f.findDecision(c.Card)
		return d == nil || !d.open()
	})
	cut := slices.Concat(once, wait)
	r.Cuts, r.Sizes = append(keep, cut...), sizes

	var list []string
	for _, ro := range f.roles {
		after := "unchanged"
		if plan != nil {
			if s, ok := plan.Sizes[ro.Name]; ok {
				after = "→ " + thousands(s[1])
			}
		}
		list = append(list, fmt.Sprintf("%s %s %s", f.memberName(ro.Name), thousands(sizes[ro.Name]), after))
	}
	figures = "Prompts, in estimated tokens: " + strings.Join(list, "; ") + "."
	words := func(cuts []promptCut) string {
		var l []string
		for _, c := range cuts {
			l = append(l, f.memberName(c.Role)+": "+c.words(60))
		}
		return strings.Join(l, "; ")
	}
	if len(once) > 0 {
		figures += " Cut at once: " + words(once) + "."
	}
	if card != "" {
		figures += fmt.Sprintf(" On card %s for the owner: %s.", card, words(wait))
	}
	if len(cut) == 0 {
		figures += " Nothing was cut."
	}
	if len(left) > 0 {
		figures += "\nLeft out of the prompt cuts: " + ClipRunes(strings.Join(left, "; "), 600)
		f.st.NotesTold = append(f.st.NotesTold, fmt.Sprintf("Retro %d's prompt cuts left out:\n- %s", n, strings.Join(left, "\n- ")))
	}
	return figures, card
}

// raiseCuts puts the one card about prompts to the owner and gives its id.
// Call with f.mu held.
func (f *Factory) raiseCuts(n int, cuts []promptCut) string {
	var roles, names []string
	for _, c := range cuts {
		if !slices.Contains(roles, c.Role) {
			roles = append(roles, c.Role)
			what := "Rules"
			if c.Role == f.def.Foreman {
				what = "prompt"
			}
			names = append(names, cardName(f.memberName(c.Role))+"'s "+what)
		}
	}
	what := strings.Join(names, " and ")
	if len(names) > 2 { // the question has to fit its card
		what = fmt.Sprintf("the prompts of %d members", len(names))
	}
	verb := "Shorten"
	if slices.ContainsFunc(cuts, func(c promptCut) bool { return c.Back != "" }) {
		verb = "Change"
	}
	var evidence []string
	for _, c := range cuts {
		evidence = append(evidence, c.full(f.memberName(c.Role)))
	}
	args, _ := json.Marshal(slimPlan{N: n, Cuts: cuts})
	d := &Decision{Kind: "retro", Action: cutsCard, Args: string(args), Evidence: evidence}
	d.say(CardWords{
		Question: fmt.Sprintf("%s %s as the details show?", verb, what),
		Why:      fmt.Sprintf(f.named("A retro asks for %d %s of what each turn carries. Rules and the Lead's own prompt change only with your Yes."), len(cuts), plural2(len(cuts), "change", "changes")),
		Yes:      "Exactly what the details show changes, from each member's next fresh session. A copy is saved first.",
		No:       "Nothing changes, and later retros are told of your No.",
	})
	id := f.nextID("C")
	lead := f.def.Foreman
	it := &Item{ID: id, Kind: "team", Member: lead, Title: fmt.Sprintf("Retro %d: slimmer prompts", n), State: "open", Created: now()}
	f.items[id] = it
	it.Blocks = append(it.Blocks, Block{Who: lead, To: "you", Text: fmt.Sprintf("Retro %d, cuts to prompts that need your Yes.", n), At: now()})
	f.raiseCard(it, d)
	return d.ID
}

// --- writing ---

// copyPrompts keeps each member's prompt file and switches in the plan's
// folder. A copy that is there is from before a restart and stays.
func (f *Factory) copyPrompts(p *slimPlan) error {
	for role := range p.Sizes {
		f.mu.Lock()
		off, _ := json.Marshal(f.toolsOff(role))
		f.mu.Unlock()
		b, err := os.ReadFile(f.workerPath(role))
		if err != nil {
			return err
		}
		for name, data := range map[string][]byte{role + ".md": b, role + ".off.json": off} {
			to := filepath.Join(f.dir, p.Dir, name)
			if _, err := os.Stat(to); err == nil {
				continue
			}
			if err := store.WriteFile(to, data); err != nil {
				return err
			}
		}
	}
	return nil
}

// writeSlim puts a member's new prompt and switches in place. No Pi starts
// again for it: the member has them from its next fresh session.
func (f *Factory) writeSlim(p *slimPlan, role string) error {
	f.yamlMu.Lock()
	defer f.yamlMu.Unlock()
	for _, s := range p.Files {
		if s.Role != role {
			continue
		}
		path := f.workerPath(role)
		body, _, err := f.diskSections(role)
		if err != nil {
			return err
		}
		if body != s.After {
			if body != s.Before {
				return errors.New("its prompt changed meanwhile")
			}
			if err := writePrompt(path, s.After); err != nil {
				return err
			}
		}
		def, err := ofs.Load(DefDir(f.Project))
		if err != nil {
			return fmt.Errorf("its file is written, but the team's definition cannot be read: %w", err)
		}
		f.mu.Lock()
		if w := def.Workers[role]; w != nil && f.def.Workers[role] != nil {
			d := *f.def
			d.Workers = maps.Clone(d.Workers)
			d.Workers[role] = w
			f.def = &d
		}
		f.mu.Unlock()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	ms := f.st.Members[role]
	for _, c := range p.Cuts {
		if c.Role != role || c.Section != "" || ms == nil {
			continue
		}
		key := c.Tool
		if c.Skill != "" {
			key = "skill:" + c.Skill
		}
		off := without(f.toolsOff(role), key)
		if !c.On {
			off = append(off, key)
		}
		ms.ToolsOff = off
	}
	return nil
}

// applySlim carries out the plan that is saved, from wherever a restart left
// it, and gives what the owner is told. Call with f.notesMu held, f.mu not.
func (f *Factory) applySlim() (said string, ended bool) {
	f.mu.Lock()
	var p *slimPlan
	if f.st.Retro != nil {
		p = f.st.Retro.Slim
	}
	f.mu.Unlock()
	if p == nil {
		return "", true
	}
	cut := func(step string) bool { return cleanCut != nil && cleanCut(step) }
	roles := slices.Sorted(maps.Keys(p.Sizes))
	failed := map[string]string{}
	if cut("prompts copy") {
		return "", false
	}
	if err := f.copyPrompts(p); err != nil {
		for _, role := range roles {
			failed[role] = "the copy could not be saved first: " + err.Error()
		}
	}
	for _, role := range roles {
		if failed[role] != "" {
			continue
		}
		if cut("prompts write " + role) {
			return "", false
		}
		if err := f.writeSlim(p, role); err != nil {
			failed[role] = err.Error()
		}
	}

	var lines []string
	made := false
	f.mu.Lock()
	for _, role := range roles {
		name := f.memberName(role)
		if why := failed[role]; why != "" {
			lines = append(lines, fmt.Sprintf("%s: nothing changed, because %s", name, sentence(oneLine(why))))
			continue
		}
		made = true
		var l []string
		for _, c := range p.Cuts {
			if c.Role == role {
				l = append(l, c.words(60))
			}
		}
		lines = append(lines, fmt.Sprintf("%s: about %s → %s tokens: %s.", name, thousands(p.Sizes[role][0]), thousands(p.Sizes[role][1]), strings.Join(l, "; ")))
	}
	f.mu.Unlock()
	sort.Strings(lines)
	for _, l := range p.Left {
		lines = append(lines, "Left out: "+sentence(l))
	}
	said = fmt.Sprintf("Retro %d, the prompts.\n%s", p.N, strings.Join(lines, "\n"))
	if made {
		said += "\nTo put something back, paste the old text on the member's Prompt page, or switch it on in its Tools and skills. The copy from before is in .rig-roll/" + filepath.ToSlash(p.Dir) + "/."
	}
	if cut("prompts say") {
		return "", false
	}
	if p.Card != "" {
		if _, err := f.logAdd("owner", LogIn{Kind: "decision", Title: ClipRunes(fmt.Sprintf("Yes to the prompt cuts of retro %d", p.N), logTitleMax), Why: ClipRunes("Card "+p.Card+".\n"+said, logWhyMax)}); err != nil {
			f.emit(Event{Kind: "error", Member: f.Lead(), Text: "The cuts are not in the decisions log: " + err.Error()})
		}
	} else if !f.saidOnce(said) {
		kind := "note"
		if len(failed) > 0 || len(p.Left) > 0 {
			kind = "error"
		}
		f.emit(Event{Kind: kind, Member: f.Lead(), Text: said})
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.st.Retro
	for i := range r.Cuts {
		c := &r.Cuts[i]
		if k := slices.IndexFunc(p.Cuts, func(x promptCut) bool { return x.ID == c.ID }); k >= 0 {
			c.After, c.Done, c.Failed = p.Cuts[k].After, failed[c.Role] == "", failed[c.Role]
		}
	}
	if p.Card != "" {
		r.CardDone, r.CardSaid = p.Card, ""
		if len(failed) > 0 {
			r.CardSaid = said
		}
	} else if len(failed) > 0 && r.Clean != nil {
		r.Clean.Prompts = "Not made: " + ClipRunes(oneLine(strings.Join(lines, " ")), 600)
	}
	r.Slim = nil
	f.saveState()
	return said, true
}

// slimDo acts on the owner's answer to the card about prompts. Call without
// f.mu.
func (f *Factory) slimDo(card string, asked slimPlan, answer, reason string) (string, error) {
	const done = "Written as the card shows. Each member has it from its next fresh session."
	f.mu.Lock()
	written, said := f.st.Retro.CardDone == card, f.st.Retro.CardSaid
	f.mu.Unlock()
	if written {
		return cmp.Or(said, done), nil // a restart came between the writing and the record
	}
	if answer != "yes" {
		why := "The owner gave no reason."
		if reason != "" {
			why = "The owner's reason: " + ClipRunes(reason, 1500)
		}
		var names []string
		for _, c := range asked.Cuts {
			if n := f.MemberName(c.Role); !slices.Contains(names, n) {
				names = append(names, n)
			}
			why += "\n" + f.MemberName(c.Role) + ": " + c.words(200) + "."
		}
		why += "\nCard: " + card
		e, err := f.logAdd("owner", LogIn{Kind: "decision", Title: ClipRunes(fmt.Sprintf("%scut the prompt of %s (retro %d)", retroNo, strings.Join(names, " and "), asked.N), logTitleMax), Why: ClipRunes(why, logWhyMax)})
		if err != nil {
			return "", err
		}
		return "Nothing was changed. The No is in the decisions log (" + e.ID + "), and later retros are told of it.", nil
	}
	f.notesMu.Lock()
	defer f.notesMu.Unlock()
	f.mu.Lock()
	r := f.st.Retro
	if r.Slim == nil || r.Slim.Card != card {
		p, err := f.buildSlim(asked.N, asked.Cuts)
		if err != nil {
			f.mu.Unlock()
			return "Nothing was written, because what the card shows has changed since: " + sentence(err.Error()), nil
		}
		p.Card = card
		r.Slim = p
		f.saveState()
	}
	f.mu.Unlock()
	said, ended := f.applySlim()
	if !ended {
		return "", errors.New("The cuts were not written.")
	}
	f.changed()
	if strings.Contains(said, ": nothing changed, because ") {
		return said, nil
	}
	return done, nil
}

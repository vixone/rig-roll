package factory

import (
	"fmt"
	"slices"
	"strings"
)

// An agent alone in its team (design, "The templates") has no one to write
// to, review it or scale, so it gets no tool and no text about that. It goes
// by the number of seats, not by the template: a second seat brings all of it
// back at the Lead's next session, which every change of seats asks for.

// alone says whether the team is its Lead and no one else. Call with f.mu held.
func (f *Factory) alone() bool {
	return len(f.roles) == 1 && f.roles[0].Name == f.def.Foreman && !f.def.Report
}

// named is rig-roll's own words as a team of one reads them: the Lead goes
// by its name. Never give it the owner's or an agent's text. Call with f.mu held.
func (f *Factory) named(s string) string {
	if !f.alone() {
		return s
	}
	who := f.memberName(f.def.Foreman)
	install := " The owner installs it with Install on the Tools and skills page, under Extras."
	return strings.NewReplacer(
		askForExtra+"web).", install,
		askForExtra+"design).", install,
		`"The Lead may do`, `"The Lead may do`, // the heading in Settings
		"a late Lead answer", "a late answer from "+who,
		"no member of any team has worked", "nothing has worked in any team",
		"Members with web search", who+" with web search",
		"Members finish the turn they are in", who+" finishes the turn it is in",
		"Members do not push", "You do not push",
		"A member rewrote", who+" rewrote",
		"The member who asked", who,
		"Send the change to the member working on it, or stop it.", "Stop it if the change cannot wait.",
		", or team_notes for another member", "",
		"a member's notes", who+"'s notes",
		"the member's", who+"'s",
		"this member", who,
		"This member", who,
		"waiting on Lead:", "waiting on "+who+":",
		"the Lead", who,
		"The Lead", who,
	).Replace(s)
}

// Named is named for a caller without the lock.
func (f *Factory) Named(s string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.named(s)
}

// aloneDrops are the team and Lead tools an agent alone does not get. It
// keeps team_task and team_card: rig-roll's own turns ask for them.
var aloneDrops = []string{"message_member", "item_update", "card_answer", "scale_role", "seat_remove", "team_seat", "team_settings", "team_links", "team_notes", "team_read", "skill_propose", "extra_install", "team_new"}

// cardTool is the tool rig-roll's turns name for answering a card.
func (f *Factory) cardTool() string {
	if f.alone() {
		return "team_card"
	}
	return "card_answer"
}

// noOneElse is why a task cannot be sent back when no other seat worked on it.
func (f *Factory) noOneElse() string {
	if f.alone() {
		return "you did all of it yourself"
	}
	return "no other member worked on it"
}

// merger is who merged the target in when a clash was resolved, as the next
// turn reads it.
func (f *Factory) merger() string {
	if f.alone() {
		return "you"
	}
	return "the Builder"
}

// aloneLeadBlock is leadBlock for an agent alone.
const aloneLeadBlock = `## Your role as Lead

You own "done" for every task. When a task starts, rig-roll asks you for its acceptance criteria: 1 to 5 numbered things someone can check in the result. They are kept in the task's brief.md, which you work to. Always end that turn with the CRITERIA: block exactly as asked, one numbered line each; rig-roll reads it. The one exception: when the turn offers NOTHING TO DO and that is your answer, end with that line instead, with no CRITERIA: block.

At the end of a task each criterion is judged: rig-roll asks you to judge each from the hand-overs, the check and the diff, and to end with one line per criterion and a VERDICT line exactly as asked.

When the owner or a schedule asks to find the slop or to clean up the project or a part of it, or names only such a part ("only the tests", "only what changed this month"), start a clean-up of it at once as a task, with no question back, as clean-up.md in your slop-check skill says.

`

const aloneCanDo = "\n## What you can do\n\nThe owner sets the team up on the page: its settings, money and spending, seats, links to other teams, skills and extras; say so when asked for one of these. With the tools above you do the rest of what the owner can do with tasks and cards. When the owner asks for something, do it and say what you did. Every change needs a reason, and the owner reads it in the team's activity.\n\nMerges go through rig-roll's merge card, and Yes on a merge card is the owner's (you may say No or Other): never push to a remote or merge by hand. A card asking the owner to approve something you asked for is theirs alone: do not ask twice and do not answer it.\n"

// aloneText turns what rig-roll writes after the worker's own prompt for a
// Lead into the text for an agent alone. The worker's prompt and its
// handover note are not passed in. Call with f.mu held.
func (f *Factory) aloneText(m *Member, text string) string {
	_, webErr := f.findWebAccess()
	var out []string
	for _, p := range strings.Split(text, "\n\n") {
		switch {
		case strings.HasPrefix(p, "You are "):
			p = fmt.Sprintf("You are %s, the only agent of the factory %q, working on the project at %s. rig-roll runs you; the person who owns the project watches you and can write to you.", m.displayName(), f.Name, f.Project)
		case strings.HasPrefix(p, "The members:"), strings.HasPrefix(p, "When the Reviewer's verdict"):
			continue
		case strings.HasPrefix(p, "Members' questions"):
			p = CardSettleRule
		case webErr != nil && strings.HasPrefix(p, "web_search and fetch_content:"):
			continue
		case webErr != nil && strings.HasPrefix(p, "Right now web_search"):
			p = "Web search is not installed on this computer; the owner installs it on the Tools and skills page in Settings, under Extras. Say so when a question needs the web."
		}
		out = append(out, p)
	}
	pairs := []string{}
	if webErr != nil { // Pi gets none of these tools then
		pairs = append(pairs, ", "+strings.Join(WebToolNames, ", "), "")
	}
	drops := f.droppedAlone()
	text = strings.Join(out, "\n\n")
	if f.st.Linked {
		text = teamToolLine(text)
	}
	s := strings.NewReplacer(append(pairs,
		"the next member, or the Lead, gets exactly that message", "rig-roll keeps exactly that message",
		"; another member of the team makes the changes", "",
		": another member of the team makes the changes", "",
		" the Lead can ask for it with extra_install (extra design).", " Say so when a mock is asked for.",
		"; the Lead can ask for it with extra_install (extra design).", ".",
		"a member's Tools and skills page", "the Tools and skills page",
		"Tell the owner and the team which", "Tell the owner which",
		"(card_answer)", "(team_card)",
		"As the Lead, rig-roll", "rig-roll",
		"and every member has them on PATH", "and they stay on PATH",
		"so a copy in your home folder does not take", "so what is in your home folder does not take",
		"## Working with the team\n\nrig-roll gives you tools for teamwork:", "## Your tools from rig-roll\n",
		"A task that has started keeps its text: message the member working on it instead.", "A task that has started keeps its text.",
		"stops a member's stage", "stops a stage",
		"It waits until every member is idle", "It waits until you are idle",
		"ask the Lead or the owner", "ask the owner",
		"; take in what members marked under \"For the decisions log:\" in their hand-overs.", ".",
	)...).Replace(text)
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		if rest, ok := strings.CutPrefix(l, "- "); ok {
			name := rest[:max(strings.IndexAny(rest, ":,"), 0)]
			if name == "team_seat" { // one line for the grouped tools
				l = "- team_task, team_card: what the owner can do to a task or a card on the page, each with an action field and a reason the owner reads: close, reopen, continue or recheck any task; answer or pass on any card."
			} else if slices.Contains(drops, name) {
				continue
			}
		}
		lines = append(lines, l)
	}
	s = strings.Join(lines, "\n")
	if i := strings.Index(s, "\n## What you can do\n"); i >= 0 {
		s = s[:i] + aloneCanDo
	}
	return s
}

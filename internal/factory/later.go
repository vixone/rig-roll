package factory

import (
	"fmt"
	"slices"
	"strings"
)

// A tool's definition is sent with every request of a member that has it,
// used or not. The Lead's rarely used ones are declared only once it loads
// them: Pi's tool_search for those of rig-roll's extension
// (rigroll-tools.ts), web_enable for pi-web-access's.

// leadLaterTools: in 85 Lead sessions of three days each of these was called
// in 9 % or fewer.
var leadLaterTools = []string{"team_settings", "team_seat", "team_schedule", "team_links", "team_new", "team_pause", "skill_propose", "scale_role", "seat_remove", "hub_rebuild", "extra_install", "junk_list", "item_update", "git_view", "card_answer", "task_stop", "design"}

// laterTools are those of leadLaterTools this member has: none for another
// member, the Lead's second session, or with tool_search switched off. One
// switched off is not among them, and Pi does not register it, so nothing
// can load it. Call with f.mu held.
func (f *Factory) laterTools(m *Member) []string {
	if !f.opt.TeamTools || m.aside || m.Name != f.def.Foreman {
		return nil
	}
	off := f.toolsOff(m.Name)
	if slices.Contains(off, "tool_search") {
		return nil
	}
	has := slices.Concat(teamToolNames, leadToolNames, f.junkTools(), extraToolNames(extOf(f.def.Workers[m.Name]).extras))
	if f.rebuilds(m) {
		has = append(has, "hub_rebuild", "team_new")
	}
	gone := slices.Concat(off, extraToolNames(packagesOff(off)), f.droppedAlone())
	return slices.DeleteFunc(slices.Clone(leadLaterTools), func(t string) bool {
		return !slices.Contains(has, t) || slices.Contains(gone, t)
	})
}

// webLater says whether the member's web tools wait for web_enable. With one
// of them switched off they all stay loaded, since web_enable turns on all or
// none. Call with f.mu held.
func (f *Factory) webLater(m *Member) bool {
	if m.aside || m.Name != f.def.Foreman || f.webExtension(m) == "" {
		return false
	}
	off := f.toolsOff(m.Name)
	return !slices.Contains(off, "extra:web") && !slices.ContainsFunc(webToolNames, func(t string) bool { return slices.Contains(off, t) })
}

// laterSection names in the member's prompt every tool it can load, and how.
// Call with f.mu held.
func (f *Factory) laterSection(m *Member) string {
	names, web := f.laterTools(m), f.webLater(m)
	if len(names) == 0 && !web {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## Tools that load when needed\n\nThese tools are yours, but your session starts without them. Each counts as a tool you have: never answer \"I can't\" because one is not loaded yet, load it. One that is in your tool list already you just call.\n\n")
	if len(names) > 0 {
		fmt.Fprintf(&b, "- Load with tool_search: the tool's whole name as query, and limit set to the number of tools you name in it, 1 for one (without limit it loads up to 8, also ones you did not ask for). A query with several names can miss one, so name one a call: %s.\n", strings.Join(names, ", "))
	}
	if web {
		var tools []string
		for _, t := range webToolNames {
			if t != "web_enable" {
				tools = append(tools, t)
			}
		}
		fmt.Fprintf(&b, "- Load with web_enable, all at once: %s.\n", strings.Join(tools, ", "))
	}
	return b.String()
}

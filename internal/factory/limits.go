package factory

import (
	"path/filepath"
	"slices"
	"strings"

	"rigroll/internal/ofs"
)

// teamToolNames are the tools rig-roll's extension gives every member.
var teamToolNames = []string{"message_member", "ask_owner", "note_add", "note_list", "note_search", "note_remove", "send_file", "item_update", "log_search"}

// leadToolNames are the Lead's own tools, on top of teamToolNames: the line
// of tasks, and what the owner can do on the page (internal/web/actions.go).
// The hub refuses them to every other member, and the extension registers
// them for the Lead alone (RIGROLL_LEAD): a tool's definition is in every
// request of a member that has it, used or not. In the team's first 175
// Builder conversations these were about 60 % of the tool definitions and
// were never called.
var leadToolNames = []string{"task_create", "task_edit", "task_move", "task_list", "card_answer", "task_stop", "scale_role", "seat_remove", "team_seat", "team_task", "team_card", "team_settings", "team_pause", "team_links", "team_notes", "team_schedule", "team_read", "log_add", "skill_propose", "extra_install", "wake_me"}

// ReadOnlyTools is the allowlist of a member that reads and reports.
var ReadOnlyTools = []string{"read", "grep", "find", "ls"}

// ExtraTools are the tools a worker's spec can ask for by name in
// x-rig-roll.extras; no member gets them unless its spec does. The names
// on the right are the tools rig-roll's extension then registers.
var ExtraTools = map[string][]string{
	"browser": {"testhub", "browser"}, // a test copy of rig-roll and a browser on it
	"checks":  {"run_checks"},         // go test and go vet in the member's folder
	"git":     {"git_view"},           // git log, diff and status, read only
	"design":  {"design"},             // the owner's impeccable skill, for mocks the owner picks from
	"writing": {},                     // rig-roll's own task-writing skill, no tool (skills.go)
	"web":     webToolNames,           // the owner's pi-web-access package (webextras.go)
	"shell":   {"bash"},               // Pi's bash, for looking things up and checks (shellRule)
}

// webToolNames are the tools pi-web-access registers that the extra "web"
// gives: search, source check, page fetch, stored results, and the loader
// that turns them on when Pi starts them inactive. The loader turns on all
// of the package's tools or none: one left out of a member's --tools makes
// it fail with "Cannot enable unavailable tools", so every one is listed
// A name a version of the package lacks does no harm in --tools.
var webToolNames = []string{"web_search", "source_check", "fetch_content", "get_search_content", "web_enable"}

// extraOrder is the order extras are listed in, for stable arguments.
var extraOrder = []string{"browser", "checks", "git", "design", "writing", "web", "shell"}

// workerExt is a worker's x-rig-roll settings in its worker.md.
type workerExt struct {
	tools  []string // Pi's --tools allowlist; nil means all of Pi's tools
	tier   string   // strong | review: which of the hub's model choices it gets
	extras []string // known ExtraTools keys the spec asks for, in extraOrder
}

// extraToolNames are the tool names of a list of extras.
func extraToolNames(extras []string) []string {
	var out []string
	for _, e := range extras {
		out = append(out, ExtraTools[e]...)
	}
	return out
}

// hasExtraTool says whether a worker's spec gives it a tool from ExtraTools.
func (e workerExt) hasExtraTool(tool string) bool {
	return slices.Contains(extraToolNames(e.extras), tool)
}

func extOf(w *ofs.Worker) workerExt {
	var e workerExt
	if w == nil {
		return e
	}
	raw, _ := w.Front["x-rig-roll"].(map[string]any)
	if list, ok := raw["tools"].([]any); ok {
		e.tools = []string{}
		for _, t := range list {
			if s, ok := t.(string); ok && strings.TrimSpace(s) != "" {
				e.tools = append(e.tools, strings.TrimSpace(s))
			}
		}
	}
	e.tier, _ = raw["tier"].(string)
	if list, ok := raw["extras"].([]any); ok {
		asked := map[string]bool{}
		for _, t := range list {
			if s, ok := t.(string); ok {
				asked[strings.TrimSpace(s)] = true
			}
		}
		for _, k := range extraOrder {
			if asked[k] {
				e.extras = append(e.extras, k)
			}
		}
	}
	return e
}

// shellRule is the one sentence on what the extra "shell" is for. The
// Lead's prompt gets it through extrasText; its worker files ask for the
// extra and hold no copy of the sentence. %s is the member's scratch folder.
const shellRule = "Your shell (bash) is for looking things up, fetching what the repository does not hold, and running checks: git clone, curl, go test, git log in a task's worktree, reading a log. Work in your scratch folder %s: clone and download there, never into a checkout or a worktree. Changes to the project's files, commits, merges and pushes go through a task as before: another member of the team makes the changes."

// scratchOf is the folder a member with the extra "shell" clones and
// downloads into: .rig-roll/lead-scratch for the Lead, outside every
// checkout and worktree. Its Pi still runs in its own folder (memberDir),
// since Pi finds a session again only from the folder it was made in.
func (f *Factory) scratchOf(m *Member) string {
	name := m.Name
	if name == f.def.Foreman {
		name = "lead"
	}
	return filepath.Join(f.dir, name+"-scratch")
}

// writes says whether a tool list lets a member change files.
func writes(tools []string) bool {
	if tools == nil {
		return true
	}
	for _, t := range tools {
		if t == "bash" || t == "edit" || t == "write" {
			return true
		}
	}
	return false
}

// Seat is what a worker's spec gives it: Pi's tool list (nil: all of its
// tools) and the extras.
func Seat(w *ofs.Worker) (tools, extras []string) {
	e := extOf(w)
	return e.tools, e.extras
}

package factory

import (
	"strings"

	"rigroll/internal/ofs"
)

// TeamToolNames are the tools rig-roll's extension gives every member.
var TeamToolNames = []string{"message_member", "ask_owner", "note_add", "note_list", "note_remove", "send_file", "item_update", "task_create", "task_edit", "task_move", "task_list", "card_answer", "task_stop", "scale_role", "seat_remove"}

// LeadToolNames are the Lead's grouped tools, on top of TeamToolNames: what
// the owner can do on the page (internal/web/actions.go).
var LeadToolNames = []string{"team_seat", "team_task", "team_card", "team_settings", "team_links", "team_notes", "team_read"}

// ReadOnlyTools is the allowlist of a member that reads and reports.
var ReadOnlyTools = []string{"read", "grep", "find", "ls"}

// workerExt is a worker's x-rig-roll settings in its worker.md.
type workerExt struct {
	Tools []string // Pi's --tools allowlist; nil means all of Pi's tools
	Tier  string   // strong | review: which of the hub's model choices it gets
}

func extOf(w *ofs.Worker) workerExt {
	var e workerExt
	if w == nil {
		return e
	}
	raw, _ := w.Front["x-rig-roll"].(map[string]any)
	if list, ok := raw["tools"].([]any); ok {
		e.Tools = []string{}
		for _, t := range list {
			if s, ok := t.(string); ok && strings.TrimSpace(s) != "" {
				e.Tools = append(e.Tools, strings.TrimSpace(s))
			}
		}
	}
	e.Tier, _ = raw["tier"].(string)
	return e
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

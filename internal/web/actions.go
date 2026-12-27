package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/platform"
)

// Agentic access parity: anything the owner can do to a team on the page,
// the Lead can do with a tool.
//
// actions is the one table of what can be done to a team. Every page route
// that changes something (every non-GET route in web.go) stands in it,
// either with the Lead tool that does the same, or with Why it has none;
// every tool in rigroll-tools.ts stands in it too. TestEveryPageActionHasALeadTool
// fails on a new route or tool that is not in the table, so the Lead keeps
// up with the page by itself.
//
// Most actions the Lead does at once, with a reason the owner reads in the
// team's activity. A few need the owner's approval (Ask): when the Lead
// calls one, rig-roll puts it to the owner on an approve card, and does it
// only on their Yes. Auto mode never answers those cards and neither does
// the Lead. The owner can let the Lead do each of them without asking, one
// setting each, under "The Lead may do without asking" in Settings
// (Config.LeadFree). The ones that ask, and why:
//
//   - The daily limit and the slow-down point (settings.money), and spend
//     cards: the money is the owner's hold on the team.
//   - Auto mode on or off (settings.auto): it decides what the owner is
//     asked at all.
//   - Updating the team from its source folder (settings.def_update): it
//     changes what each member can do.
//   - Installing a package of others on this computer (extra.install),
//     always: it is code from others that runs on this computer.
//   - Removing the whole team (team.delete), and links to other teams
//     (hub.links) and their cards: they reach past this team.
//   - Making a team or a crew (hub.teams, teamnew.go), for the same reason,
//     but not in a turn the owner's own message started: his words are the
//     Yes. Only the team on rig-roll's own checkout can.
//   - Yes on a merge card (card.merge): a merge changes the owner's
//     checkout. This is a setting only; the Lead's team_card answer checks
//     it.
//   - Giving a member a skill from the internet (skill.propose), always: it
//     is text from strangers that the member acts on.
//   - Where merged work is sent (settings.send_to), always: it leaves this
//     computer (send.go).
//   - The list of what the Lead may do without asking (settings.lead_free),
//     always.
//
// Merges keep going through rig-roll's merge card, which auto mode already
// answers; rig-roll sends the merged work itself, and pushing and merging by
// hand have no action at all.
// Rebuilds stay as hub_rebuild is. The guards that protect the team from
// a mistaken Lead refuse in plain words: the Lead cannot stop, scale or
// fresh-start itself; nothing that breaks a running stage happens without
// anyway; and a seat a stage of the blueprint needs cannot be fixed at 0.
type action struct {
	Name  string // e.g. "seat.fresh"; unique
	Route string // the page's route for the same thing, "" when the page has none
	Tool  string // the Lead's tool, or a member tool for every member
	Verb  string // the tool's action field; "" for a tool of its own
	// Now names the tool that does a grouped tool's old action: the group no
	// longer offers it, but a call by a team with an older prompt still runs.
	Now string
	Say string // what it does, in the owner's words
	// Ask is why it needs the owner's approval by default; empty means the
	// Lead does it at once. Key is its setting in Config.LeadFree (Name
	// when empty). Always asks even when set free.
	Ask    string
	Key    string
	Always bool
	// makesTeams marks team_new's rows (teamnew.go).
	makesTeams bool
	// Why is why a page route has no Lead tool.
	Why string
	// Undo says how to undo it, for the activity line. Back says it on the
	// owner's approve card, in his words; without it the card says rig-roll
	// cannot undo the action.
	Undo, Back string
	// Read: the tool only reads, so it needs no reason and leaves no line.
	Read bool
	// self, when set, refuses the Lead naming itself as the member to act
	// on: "You are the Lead: you cannot <self>."
	self string
	// run does it; nil for a tool agent() handles itself. did is the
	// activity line after "The Lead ", without the reason.
	run func(c *actCtx) (string, error)
	did func(c *actCtx) string
	// want is what the Lead asks for on the owner's approve card, in the
	// present tense ("update the team's definition from factory/"); every
	// action that can ask has one. did stays the past-tense activity line.
	want func(c *actCtx) string
	// before runs before the owner is asked. It gives lines for the approve
	// card and the call the card keeps in place of the Lead's own.
	before func(c *actCtx) (evidence []string, args string, err error)
}

func (a *action) key() string {
	if a.Key != "" {
		return a.Key
	}
	return a.Name
}

// actArgs is every field a Lead's action may carry.
type actArgs struct {
	factory.ConfigPatch
	Action, Reason, Why                     string
	Member, Role, Copy                      string
	ID, Card, Answer, Text, Title, Add      string
	Where, Ref, About, Wait, Instructions   string
	Model, Thinking, DisplayName            *string
	HandoverTokens                          *int // team_seat set
	WhenFull                                *string
	Extra                                   string
	ToolsOff, Needs                         *[]string
	NoMerge                                 *bool           // task create, edit, hand
	Extensions                              json.RawMessage // team_seat set: refused
	Sections                                map[string]string
	Order                                   []string
	Count                                   json.RawMessage
	Anyway, Confirm, Prompts                bool
	Lowest, Highest                         *int
	After, Stage, Worker, Prompt, Dir, What string
	From, To, When, Link, Into, Lane        string
	Template, Folder, Git, Branch           string // team_new (teamnew.go)
	Team                                    string
	IDs                                     []string
	Ask                                     *bool
	Workers                                 *int     // team_card answer, on a plan card
	Cap                                     *float64 // and on a plan or cap card
	Limit                                   int
	Period                                  string
	Address, Path, Commit, Hash             string
	Changes                                 bool // team_seat add_member
	SendTo                                  *string
	// team_schedule (schedules.go).
	Kind, At, Cron, Zone string
	Every, Pause         *int
	Enabled, Send        *bool
	Until                string // team_pause
}

// actCtx is one call of an action.
type actCtx struct {
	s *Server
	f *factory.Factory
	a *actArgs
	// parent is the caller's own team when f is its crew (crewacts.go).
	parent *factory.Factory
	// approved: the owner said Yes on its approve card.
	approved bool
	// back: the check asked for did not run; the task went back to its Builder.
	back bool
	// prompt is the headings of the prompt sections a change of a member's
	// settings changed.
	prompt []string
}

// handed are the tasks a hand-over names: ids, or the one id.
func (c *actCtx) handed() []string {
	ids := c.a.IDs
	if len(ids) == 0 && strings.TrimSpace(c.a.ID) != "" {
		ids = []string{c.a.ID}
	}
	return ids
}

// target is the member the action names: member, role or copy.
func (c *actCtx) target() string {
	for _, v := range []string{c.a.Member, c.a.Role, c.a.Copy} {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func (c *actCtx) name() string { return c.f.MemberName(c.target()) }

func (c *actCtx) reason() string {
	r := strings.TrimSpace(c.a.Reason)
	if r == "" {
		r = strings.TrimSpace(c.a.Why)
	}
	return r
}

// needTarget refuses an action without a member that exists.
func (c *actCtx) needTarget() error {
	t := c.target()
	if t == "" {
		return errors.New("Name the member (member, for example builder).")
	}
	if c.f.RoleOf(t) == "" {
		return fmt.Errorf("This team has no member called %q.", t)
	}
	return nil
}

// notWhileWorking is the guard that keeps the Lead from breaking a running
// stage without saying so.
func (c *actCtx) notWhileWorking() error {
	cp, task := c.f.WorkingOn(c.target())
	if cp == "" || c.a.Anyway {
		return nil
	}
	on := ""
	if task != "" {
		on = " on " + task
	}
	return fmt.Errorf("%s is working%s now, and stopping it would cut that work short. Send it again with anyway true only if you mean it, and tell the owner why.", cp, on)
}

var actions []*action

func init() {
	actions = []*action{
		// --- tools every member has ---
		{Name: "member.message", Tool: "message_member", Route: "POST /api/f/{id}/say", Say: "send a member a message"},
		{Name: "member.ask", Tool: "ask_owner", Say: "ask the owner on a card"},
		{Name: "member.note_add", Tool: "note_add", Say: "keep a note"},
		{Name: "member.note_list", Tool: "note_list", Say: "list your notes"},
		{Name: "member.note_search", Tool: "note_search", Read: true, Say: "find notes of yours by their words"},
		{Name: "member.note_remove", Tool: "note_remove", Say: "remove one of your notes"},
		{Name: "member.send_file", Tool: "send_file", Say: "show the owner a file"},
		{Name: "member.wake_me", Tool: "wake_me", Say: "be called back when a command ends (the Lead)"},
		{Name: "member.item_update", Tool: "item_update", Say: "change an item's summary"},
		{Name: "member.tools", Tool: "tools", Say: "tell rig-roll which tools a Pi has"},
		{Name: "member.hold", Tool: "hold", Read: true, Say: "ask whether a restart holds the next step"},
		{Name: "member.limit_seen", Tool: "limit_seen", Say: "tell rig-roll how much of its model's usage limit is used"},
		// The decisions log: every member searches it, the Lead adds.
		{Name: "log.search", Tool: "log_search", Read: true, Say: "search the team's decisions log"},
		{Name: "log.add", Tool: "log_add", Say: "add a decision or a finding to the team's decisions log"},

		// --- extra tools, only for roles whose spec asks (x-rig-roll extras) ---
		{Name: "member.testhub", Tool: "testhub", Say: "start or stop a test copy of rig-roll"},
		{Name: "member.browser", Tool: "browser", Say: "click through the test copy's page"},
		{Name: "member.git_view", Tool: "git_view", Say: "read git's log, diff and status"},
		{Name: "member.run_checks", Tool: "run_checks", Say: "run go vet and go test"},
		{Name: "member.junk_list", Tool: "junk_list", Say: "keep a clean-up's list of junk code"},
		{Name: "member.design", Tool: "design", Say: "make mock pages with impeccable and show them to the owner in a new browser tab"},

		// --- the Lead's older tools, kept as they are ---
		{Name: "task.create_old", Tool: "task_create", Say: "start a new task"},
		{Name: "task.edit_old", Tool: "task_edit", Route: "POST /api/f/{id}/items/{item}/edit", Say: "edit an unstarted task (words, needs) or a started one's title"},
		{Name: "task.stop_old", Tool: "task_stop", Say: "stop a task"},
		{Name: "task.move_old", Tool: "task_move", Route: "POST /api/f/{id}/items/{item}/move", Say: "move a task in line"},
		// The owner's board moves a task to another lane by hand; the Lead's
		// side is task_move with a lane (lanes.go moveByHand).
		{Name: "task.lane", Tool: "task_move", Route: "POST /api/f/{id}/items/{item}/lane", Say: "move a task to another lane by hand"},
		{Name: "task.list_old", Tool: "task_list", Read: true, Say: "see the line of tasks, or find one in the archive"},
		{Name: "seat.scale_old", Tool: "scale_role", Say: "fix a member at a number of copies within its lowest and highest"},
		// T-55's Remove this seat; seat_remove checks the guards itself
		// (not the Lead, not a seat a stage names, no copy at work).
		{Name: "seat.remove", Tool: "seat_remove", Route: "DELETE /api/f/{id}/roles/{role}", Say: "remove a seat from the team",
			// Only for a crew: without team, SeatRemoveTool does it (team.go).
			run: func(c *actCtx) (string, error) { return c.f.RemoveSeat("parent", c.target(), c.reason()) },
			did: func(c *actCtx) string { return "removed the seat " + c.target() }},
		{Name: "card.answer_old", Tool: "card_answer", Say: "answer a member's question held for the Lead"},
		{Name: "hub.rebuild", Tool: "hub_rebuild", Route: "POST /api/app/rebuild", Say: "rebuild and restart rig-roll"},
		{Name: "hub.rebuild_cancel", Tool: "hub_rebuild", Route: "POST /api/app/rebuild/cancel", Say: "cancel a rebuild set for later"},
		{Name: "page.rebuild_now", Route: "POST /api/app/rebuild/now", Why: "Cutting running commands to restart at once is the owner's choice; a Lead's own call would be one of them."},

		// Only in a team whose blueprint asks for goals (factory/goal.go).
		{Name: "goal.split", Tool: "goal_split", Say: "split a goal into its pieces"},
		{Name: "goal.change", Tool: "goal_change", Say: "settle a goal's pieces in trouble"},

		// --- the pause (pause.go) ---
		{Name: "team.pause", Tool: "team_pause", Verb: "pause", Route: "POST /api/f/{id}/pause", Say: "pause all work, only on the owner's word",
			run: func(c *actCtx) (string, error) { return c.s.Hub.PauseTeam(c.f.ID, "the Lead", c.a.Until) },
			did: func(c *actCtx) string { return "paused the work" }, Undo: "Resume goes on"},
		{Name: "team.resume", Tool: "team_pause", Verb: "resume", Route: "POST /api/f/{id}/resume", Say: "resume, only on the owner's word",
			run: func(c *actCtx) (string, error) { return c.s.Hub.ResumeTeam(c.f.ID) },
			did: func(c *actCtx) string { return "resumed the work" }},

		// --- seats ---
		{Name: "seat.set", Tool: "team_seat", Verb: "set", Route: "PATCH /api/f/{id}/members/{m}",
			Say: "set a member's model, thinking, fresh start or compaction, name, tools off, prompt sections",
			run: func(c *actCtx) (string, error) {
				if err := c.needTarget(); err != nil {
					return "", err
				}
				if c.parent == nil && c.f.RoleOf(c.target()) == c.f.Lead() && (c.a.ToolsOff != nil || len(c.a.Sections) > 0) {
					return "", errors.New("You are the Lead: you cannot change your own tools or prompt; the owner can, on your tab.")
				}
				if c.a.Extensions != nil {
					return "", errors.New("Only the owner switches an extension on, on the member's Tools and skills page. You can switch one off: toolsOff ext:<id>. Nothing was changed.")
				}
				p := factory.MemberPatch{DisplayName: c.a.DisplayName, Model: c.a.Model, Thinking: c.a.Thinking, HandoverAt: c.a.HandoverTokens, WhenFull: c.a.WhenFull, ToolsOff: c.a.ToolsOff, Sections: c.a.Sections}
				if len(patched(c)) == 0 {
					return "", errors.New("Say what to change: model, thinking, handoverTokens, whenFull, displayName, toolsOff or sections.")
				}
				role := c.f.RoleOf(c.target())
				if len(c.a.Sections) > 0 {
					var err error
					if c.prompt, err = c.f.PromptChange(role, c.a.Sections); err != nil {
						return "", err
					}
					if slices.Contains(c.prompt, factory.RulesHeading) {
						return "", errors.New("The Rules in a member's prompt are the owner's: only the owner changes them, on the member's Prompt page or with Yes on a retro's card. Nothing was changed.")
					}
				}
				if err := c.f.PatchMember(role, p); err != nil {
					return "", err
				}
				return "Changed " + c.name() + "'s settings.", nil
			},
			did: func(c *actCtx) string {
				return "changed " + c.name() + "'s settings (" + strings.Join(patched(c), ", ") + ")"
			}},
		{Name: "seat.order", Tool: "team_seat", Verb: "order", Route: "PUT /api/f/{id}/members-order", Say: "reorder the members' tabs",
			run: func(c *actCtx) (string, error) {
				if err := c.f.SetOrder(c.a.Order); err != nil {
					return "", err
				}
				return "The tabs are in the new order.", nil
			},
			did: func(c *actCtx) string { return "changed the order of the tabs" }},
		{Name: "seat.stop", Tool: "team_seat", Verb: "stop", Route: "POST /api/f/{id}/stop", self: "stop yourself", Say: "stop a member's turn",
			run: func(c *actCtx) (string, error) {
				if err := c.needTarget(); err != nil {
					return "", err
				}
				if err := c.notWhileWorking(); err != nil {
					return "", err
				}
				if err := c.f.StopBy(c.target(), "the Lead"); err != nil {
					return "", err
				}
				return "Stopped " + c.name() + "'s turn. A stage it was on pauses there.", nil
			},
			did: func(c *actCtx) string { return "stopped " + c.name() + "'s turn" }, Undo: "Continue on the task goes on from there"},
		{Name: "seat.fresh", Tool: "team_seat", Verb: "fresh", Route: "POST /api/f/{id}/members/{m}/fresh", self: "start yourself fresh from here; the owner can, on your tab", Say: "start a member's session fresh",
			run: func(c *actCtx) (string, error) {
				if err := c.needTarget(); err != nil {
					return "", err
				}
				if err := c.f.FreshStartBy(c.target(), c.reason()); err != nil {
					return "", err
				}
				return c.name() + " writes a handover note and starts a fresh session, after the step under way if it is working; its work then goes on. You are told if that fails.", nil
			},
			did: func(c *actCtx) string { return "started " + c.name() + " fresh" }},
		{Name: "seat.compact", Tool: "team_seat", Verb: "compact", Route: "POST /api/f/{id}/members/{m}/compact", self: "compact yourself from here; the owner can, on your tab", Say: "compact a member's context",
			run: func(c *actCtx) (string, error) {
				if err := c.needTarget(); err != nil {
					return "", err
				}
				if err := c.f.CompactBy(c.target(), c.a.Instructions); err != nil {
					return "", err
				}
				if c.f.Asked(c.target()) == "compact" {
					return c.name() + " is compacted after the step under way; its work then goes on.", nil
				}
				return "Compacted " + c.name() + "'s context.", nil
			},
			did: func(c *actCtx) string { return "compacted " + c.name() + "'s context" }},
		{Name: "seat.scale", Tool: "team_seat", Verb: "scale", Route: "PUT /api/f/{id}/roles/{role}/scale", self: "scale yourself: the Lead always runs as exactly one",
			Say: "fix a member's copies (anyway goes past lowest and highest), or back to automatic",
			run: func(c *actCtx) (string, error) {
				if err := c.needTarget(); err != nil {
					return "", err
				}
				n, err := countOf(c.a.Count)
				if err != nil {
					return "", err
				}
				return c.f.SetPin(c.f.RoleOf(c.target()), n, "lead", c.reason(), c.a.Anyway)
			},
			did: func(c *actCtx) string {
				if n, _ := countOf(c.a.Count); n != nil {
					return fmt.Sprintf("fixed %s at %d copies", c.name(), *n)
				}
				return "gave " + c.name() + " back to automatic"
			}, Undo: "Automatic on its tab gives it back"},
		{Name: "seat.bounds", Tool: "team_seat", Verb: "bounds", Route: "PUT /api/f/{id}/roles/{role}/scale", self: "scale yourself: the Lead always runs as exactly one",
			Say: "set a member's lowest and highest copies",
			run: func(c *actCtx) (string, error) {
				if err := c.needTarget(); err != nil {
					return "", err
				}
				if c.a.Lowest == nil || c.a.Highest == nil {
					return "", errors.New("Give both lowest and highest.")
				}
				if err := c.f.SetBoundsBy(c.f.RoleOf(c.target()), *c.a.Lowest, *c.a.Highest, "the Lead: "+c.reason()); err != nil {
					return "", err
				}
				return fmt.Sprintf("%s now runs between %d and %d copies.", c.name(), *c.a.Lowest, *c.a.Highest), nil
			},
			did: func(c *actCtx) string {
				if c.a.Lowest == nil || c.a.Highest == nil {
					return "changed " + c.name() + "'s lowest and highest"
				}
				return fmt.Sprintf("set %s's lowest to %d and highest to %d", c.name(), *c.a.Lowest, *c.a.Highest)
			}, Undo: "Settings, Members sets them back"},
		{Name: "seat.put_back", Tool: "team_seat", Verb: "put_back", Say: "put a removed seat back, only when the owner asks",
			run: func(c *actCtx) (string, error) {
				if c.target() == "" {
					return "", errors.New("Name the removed seat (member): its folder, as team_read lists it under removed.")
				}
				return c.f.PutBackSeat(c.target(), c.reason())
			},
			did:  func(c *actCtx) string { return "put " + c.f.MemberName(factory.RetiredName(c.target())) + " back" },
			Undo: "Remove this seat in Settings, Members"},
		{Name: "seat.send_now", Tool: "team_seat", Verb: "send_now", Route: "POST /api/f/{id}/waiting/{wait}/now", Say: "give a waiting message out now",
			run: func(c *actCtx) (string, error) {
				if err := c.f.SendNow(c.a.Wait, c.a.Copy); err != nil {
					return "", err
				}
				return "Sent " + c.a.Wait + " to " + c.f.MemberName(c.a.Copy) + ".", nil
			},
			did: func(c *actCtx) string { return "sent " + c.a.Wait + " to " + c.f.MemberName(c.a.Copy) + " at once" }},
		{Name: "seat.add_member", Tool: "team_seat", Verb: "add_member", Route: "POST /api/f/{id}/roles", Say: "add a member to the team, only when the owner asks",
			run: func(c *actCtx) (string, error) {
				id, err := c.f.AddMember(factory.NewMember{Name: c.a.Member, Template: strings.TrimSpace(c.a.Template), Job: c.a.Prompt, After: strings.TrimSpace(c.a.After), Changes: c.a.Changes})
				if err != nil {
					return "", fmt.Errorf("%w %s", err, memberHelp(c.f))
				}
				return "Added " + c.f.MemberName(id) + " (" + id + ") with a stage of its own. The owner can change its model and prompt in Settings.", nil
			},
			did:  func(c *actCtx) string { return "added the member " + c.a.Member },
			Undo: "Remove in its menu in Settings, Members"},
		{Name: "seat.add_stage", Tool: "team_seat", Verb: "add_stage", Route: "POST /api/f/{id}/stages", Say: "add a stage to the blueprint",
			run: func(c *actCtx) (string, error) {
				if err := c.f.AddStage(c.a.After, c.a.Stage, c.a.Worker, c.a.Prompt); err != nil {
					return "", err
				}
				return "Added the stage " + c.a.Stage + " after " + c.a.After + ".", nil
			},
			did: func(c *actCtx) string {
				return "added the stage " + c.a.Stage + " after " + c.a.After + " to the blueprint"
			}},

		{Name: "seat.remove_stage", Tool: "team_seat", Verb: "remove_stage", Route: "DELETE /api/f/{id}/stages/{stage}", Say: "remove a stage from the blueprint",
			run: func(c *actCtx) (string, error) {
				if err := c.f.RemoveStage(c.a.Stage); err != nil {
					return "", err
				}
				return "Removed the stage " + c.a.Stage + ". What led to it goes where it went.", nil
			},
			did:  func(c *actCtx) string { return "removed the stage " + c.a.Stage + " from the blueprint" },
			Undo: "Add a stage in Settings"},

		// --- tasks ---
		{Name: "task.create", Tool: "team_task", Verb: "create", Now: "task_create", Say: "start a new task",
			run: func(c *actCtx) (string, error) {
				return c.f.CreateTaskMarked(c.f.Lead(), c.a.Title, c.a.Text, c.a.About, c.a.Lane, c.a.NoMerge != nil && *c.a.NoMerge, deref(c.a.Needs)...)
			},
			did: func(c *actCtx) string {
				if strings.EqualFold(strings.TrimSpace(c.a.Lane), factory.LaneBacklog) {
					return "put a task in the Backlog: " + firstOf(c.a.Title, c.a.Text)
				}
				return "started a new task: " + firstOf(c.a.Title, c.a.Text)
			}},
		{Name: "task.edit", Tool: "team_task", Verb: "edit", Now: "task_edit", Route: "POST /api/f/{id}/items/{item}/edit", Say: "edit an unstarted task (words, needs) or a started one's title",
			run: func(c *actCtx) (string, error) {
				return c.f.EditTaskWith(c.f.Lead(), c.a.ID, factory.TaskEdit{Title: c.a.Title, Text: c.a.Text, Add: c.a.Add, Needs: c.a.Needs, NoMerge: c.a.NoMerge})
			},
			did: func(c *actCtx) string { return "edited " + c.a.ID }},
		{Name: "task.close", Tool: "team_task", Verb: "close", Route: "POST /api/f/{id}/items/{item}/state", Say: "close any task or item; a running task stops",
			run: func(c *actCtx) (string, error) {
				if err := c.f.SetItemStateBy(strings.TrimSpace(c.a.ID), "done", c.f.Named("the Lead"), c.reason()); err != nil {
					return "", err
				}
				return "Closed " + c.a.ID + ". Nothing was merged; its branch is kept.", nil
			},
			did: func(c *actCtx) string { return "closed " + c.a.ID }, Undo: "A stopped task goes back with Reopen; a closed one stays done"},
		{Name: "task.reopen", Tool: "team_task", Verb: "reopen", Route: "POST /api/f/{id}/items/{item}/state", Say: "reopen a task, back in line",
			run: func(c *actCtx) (string, error) {
				if err := c.f.SetItemStateBy(strings.TrimSpace(c.a.ID), "open", c.f.Named("the Lead"), c.reason()); err != nil {
					return "", err
				}
				return "Reopened " + c.a.ID + ".", nil
			},
			did: func(c *actCtx) string { return "reopened " + c.a.ID }},
		{Name: "task.stop", Tool: "team_task", Verb: "stop", Now: "task_stop", Say: "stop a running or queued task",
			run: func(c *actCtx) (string, error) { return c.f.StopTask(c.f.Lead(), c.a.ID, c.reason()) },
			did: func(c *actCtx) string { return "stopped " + c.a.ID }, Undo: "Reopen on the task goes on from where it stopped"},
		{Name: "task.continue", Tool: "team_task", Verb: "continue", Route: "POST /api/f/{id}/items/{item}/continue", Say: "go on with a task that stopped",
			run: func(c *actCtx) (string, error) {
				if err := c.f.ContinueBy("lead", strings.TrimSpace(c.a.ID)); err != nil {
					return "", err
				}
				return c.a.ID + " goes on.", nil
			},
			did: func(c *actCtx) string { return "let " + c.a.ID + " go on" }},
		{Name: "task.move", Tool: "team_task", Verb: "move", Now: "task_move", Route: "POST /api/f/{id}/items/{item}/move", Say: "move a task in line",
			run: func(c *actCtx) (string, error) { return c.f.MoveTask(c.f.Lead(), c.a.ID, c.a.Where, c.a.Ref) },
			did: func(c *actCtx) string {
				return "moved " + c.a.ID + " " + strings.TrimSpace(c.a.Where+" "+c.a.Ref) + " in line"
			}},
		{Name: "task.recheck", Tool: "team_task", Verb: "recheck", Route: "POST /api/f/{id}/items/{item}/check", Say: "run a task branch's check again",
			run: func(c *actCtx) (string, error) {
				var err error
				if c.back, err = c.f.Recheck(strings.TrimSpace(c.a.ID)); err != nil {
					return "", err
				}
				if c.back {
					return "No check ran: the branch " + c.a.ID + " merges into moved on and clashes with it. " + c.a.ID + " went back to its Builder, and its merge card is closed.", nil
				}
				return "The check runs again on " + c.a.ID + ".", nil
			},
			did: func(c *actCtx) string {
				if c.back {
					return "asked for the check again on " + c.a.ID + ", which clashes with newer work and went back to its Builder"
				}
				return "ran the check again on " + c.a.ID
			}},

		{Name: "task.hand", Tool: "team_task", Verb: "hand", Say: "hand tasks or a goal to a linked team the owner asked for",
			run: func(c *actCtx) (string, error) {
				var mark []bool
				if c.a.NoMerge != nil {
					mark = []bool{*c.a.NoMerge}
				}
				return c.s.Hub.Hand(c.f.ID, c.a.Team, c.handed(), c.a.Title, c.a.Text, mark...)
			},
			did: func(c *actCtx) string {
				return "handed " + firstOf(strings.Join(c.handed(), ", "), c.a.Title, c.a.Text) + " to " + c.a.Team
			}, Undo: "Take it back on the task brings it here again"},
		{Name: "task.take_back", Tool: "team_task", Verb: "take_back", Say: "take back a task another team has",
			run: func(c *actCtx) (string, error) {
				return c.f.MoveLane(c.f.Lead(), strings.TrimSpace(c.a.ID), factory.LaneWaiting, factory.HandMove{Seen: factory.LaneHanded})
			},
			did: func(c *actCtx) string { return "took back " + c.a.ID }},

		// --- cards ---
		{Name: "card.answer", Tool: "team_card", Verb: "answer", Route: "POST /api/f/{id}/decisions/{d}", Say: "answer any member's open card",
			run: func(c *actCtx) (string, error) {
				return c.f.LeadAnswer(c.a.Card, c.a.Answer, c.a.Text, c.a.Confirm, factory.PlanAnswer{Workers: c.a.Workers, Cap: c.a.Cap})
			},
			did: func(c *actCtx) string { return "answered " + c.a.Card + ": " + firstOf(c.a.Text, c.a.Answer) }},
		{Name: "card.pass", Tool: "team_card", Verb: "pass", Say: "pass a card on to the owner",
			run: func(c *actCtx) (string, error) { return c.f.LeadPass(c.a.Card, c.reason()) },
			did: func(c *actCtx) string { return "passed " + c.a.Card + " on to you" }},

		// --- the team's settings ---
		{Name: "settings.set", Tool: "team_settings", Verb: "set", Route: "PATCH /api/f/{id}/config",
			Say: "change settings: name, team cap, idle wait, check, small route, retro rhythm, tasks at once, Scaling if asked",
			run: func(c *actCtx) (string, error) {
				p := c.a.ConfigPatch
				if p.SpendLimit != nil || p.SlowAtPercent != nil || p.PauseAtPercent != nil {
					return "", errors.New("The daily limit, the slow-down point and the pause at the account limit are changed with action money.")
				}
				if p.Auto != nil {
					return "", errors.New("Auto mode is switched with action auto.")
				}
				if p.LeadFree != nil {
					return "", errors.New("What you may do without asking is changed with action lead_free.")
				}
				p.ByLead = true
				return c.s.patchConfigFor(c.f, p)
			},
			did: func(c *actCtx) string {
				return "changed the team's settings (" + strings.Join(configFields(c.a.ConfigPatch), ", ") + ")"
			}},
		{Name: "team.retro", Tool: "team_settings", Verb: "retro", Route: "POST /api/f/{id}/retro", Say: "ask for a retro now",
			run: func(c *actCtx) (string, error) {
				if _, err := c.f.RetroNow(); err != nil {
					return "", err
				}
				return "The retro comes to you as a turn of its own, after the owner's messages and the tasks' turns.", nil
			},
			did: func(c *actCtx) string { return "asked for a retro" }},
		{Name: factory.ActMoney, Tool: "team_settings", Verb: "money", Route: "PATCH /api/f/{id}/config",
			Say: "change the daily limit, the slow-down point and the pause at the account limit", Ask: "The money is your hold on the team.", Back: "You can set it back in Settings, Members, under Limits.",
			run: func(c *actCtx) (string, error) {
				if c.a.SpendLimit == nil && c.a.SlowAtPercent == nil && c.a.PauseAtPercent == nil {
					return "", errors.New("Give spendLimit (USD a day, 0 for none), slowAtPercent or pauseAtPercent (0 for off).")
				}
				return c.s.patchConfigFor(c.f, factory.ConfigPatch{SpendLimit: c.a.SpendLimit, SlowAtPercent: c.a.SlowAtPercent, PauseAtPercent: c.a.PauseAtPercent})
			},
			did:  func(c *actCtx) string { return "changed " + moneyWords(c) },
			want: func(c *actCtx) string { return "change " + moneyWords(c) }},
		{Name: "settings.auto", Tool: "team_settings", Verb: "auto", Route: "PATCH /api/f/{id}/config",
			Say: "switch auto mode on or off", Ask: "Auto mode decides what you are asked at all.", Back: "You can switch it back in Settings.",
			run: func(c *actCtx) (string, error) {
				if c.a.Auto == nil {
					return "", errors.New("Give auto, true or false.")
				}
				return c.s.patchConfigFor(c.f, factory.ConfigPatch{Auto: c.a.Auto})
			},
			did:  func(c *actCtx) string { return "switched " + autoWords(c) },
			want: func(c *actCtx) string { return "switch " + autoWords(c) }},
		sendToAction,
		{Name: "settings.lead_free", Tool: "team_settings", Verb: "lead_free", Route: "PATCH /api/f/{id}/config", Always: true,
			Say: "change what the Lead may do unasked", Ask: "It is your choice what the Lead does without you.", Back: "You can take it back in Settings.",
			run: func(c *actCtx) (string, error) {
				for k := range c.a.LeadFree {
					if a := askByKey(k); a == nil || a.Always {
						return "", fmt.Errorf("%q is not something the Lead can be let do without asking.", k)
					}
				}
				return c.s.patchConfigFor(c.f, factory.ConfigPatch{LeadFree: c.a.LeadFree})
			},
			did:  func(c *actCtx) string { return "changed what it may do without asking" },
			want: func(c *actCtx) string { return "change what the Lead may do unasked" }},
		{Name: "settings.model_fallback", Tool: "team_settings", Verb: "model_fallback", Route: "PATCH /api/f/{id}/config",
			Say: "set a limited Anthropic model's (Fable) fallback: model, fallback, percent to switch at, on",
			run: func(c *actCtx) (string, error) {
				if c.a.ModelFallback == nil || strings.TrimSpace(c.a.ModelFallback.Model) == "" {
					return "", errors.New("Give modelFallback with model (provider/id), and fallback, percent or on.")
				}
				return c.s.patchConfigFor(c.f, factory.ConfigPatch{ModelFallback: c.a.ModelFallback})
			},
			did: func(c *actCtx) string {
				return "changed the model fallback (" + strings.Join(configFields(c.a.ConfigPatch), ", ") + ")"
			}},
		{Name: "settings.export", Tool: "team_settings", Verb: "export", Route: "POST /api/f/{id}/export", Say: "export the team to a folder",
			run: func(c *actCtx) (string, error) {
				if err := exportTo(c.f, c.a.Dir); err != nil {
					return "", err
				}
				return "Exported the team to " + c.a.Dir + ".", nil
			},
			did: func(c *actCtx) string { return "exported the team to " + c.a.Dir }},
		{Name: "settings.def_preview", Tool: "team_settings", Verb: "definition_preview", Route: "POST /api/f/{id}/definition/preview", Read: true,
			Say: "show what an update from the team's source folder would change",
			run: func(c *actCtx) (string, error) {
				text, _, err := c.f.DefinitionPreview(c.a.Dir, c.a.Prompts)
				return text, err
			}},
		{Name: "settings.def_update", Tool: "team_settings", Verb: "definition_update", Route: "POST /api/f/{id}/definition/update",
			Say: "update the team from its source folder", Ask: "It changes what each member can do.", Back: "To undo: Undo the last update in Settings, Definition.",
			Undo: "team_settings action definition_undo, or Undo the last update in Settings, Definition",
			run:  func(c *actCtx) (string, error) { return c.f.DefinitionUpdate(c.a.Dir, c.a.Prompts) },
			did:  func(c *actCtx) string { return "updated " + definitionWords(c) },
			want: func(c *actCtx) string { return "update " + definitionWords(c) }},
		{Name: "settings.def_undo", Tool: "team_settings", Verb: "definition_undo", Route: "POST /api/f/{id}/definition/undo",
			Say: "undo the last definition update", Undo: "update the team's definition again",
			run: func(c *actCtx) (string, error) { return c.f.DefinitionUndo() },
			did: func(c *actCtx) string { return "undid the last update of the team's definition" }},
		{Name: "team.tidy_preview", Tool: "team_settings", Verb: "tidy_preview", Read: true, Say: "show what the next tidy-up removes and keeps",
			run: func(c *actCtx) (string, error) {
				p, err := c.f.TidyPlan()
				if err != nil {
					return "", err
				}
				return tidyPreviewText(p), nil
			}},
		{Name: "team.tidy", Tool: "team_settings", Verb: "tidy", Route: "POST /api/f/{id}/tidy", Say: "remove what ended tasks left behind, now",
			run: func(c *actCtx) (string, error) {
				lines, err := c.f.TidyNow()
				if err != nil {
					return "", err
				}
				return tidyDoneText(lines), nil
			},
			did: func(c *actCtx) string { return "tidied up what ended tasks left behind" }},
		{Name: "team.delete", Tool: "team_settings", Verb: "delete_team", Route: "DELETE /api/f/{id}",
			Say: "remove the team from rig-roll (its files stay)", Ask: "It ends the team, the Lead included.", Back: "The team's files stay in the project, so you can add it again.",
			run: func(c *actCtx) (string, error) {
				id := c.f.ID
				go c.s.Hub.Remove(id)
				return "The team is being removed from rig-roll. Its files stay in the project.", nil
			},
			did:  func(c *actCtx) string { return "removed the team from rig-roll" },
			want: func(c *actCtx) string { return "remove the team from rig-roll (its files stay)" }},

		// --- links to other teams ---
		{Name: "hub.links.add", Key: factory.ActLinks, Tool: "team_links", Verb: "add", Route: "POST /api/links",
			Say: "add, change and remove links to other teams, and answer their cards", Ask: "It reaches past this team.", Back: "You can remove the link again.",
			run: func(c *actCtx) (string, error) {
				from := firstOf(c.a.From, c.f.ID)
				ask := c.a.Ask == nil || *c.a.Ask
				l, err := c.s.Hub.AddLinkWhen(from, c.a.To, firstOf(c.a.Prompt, c.a.Why), ask, c.a.Into, c.a.When)
				if err != nil {
					return "", err
				}
				return "Added the link " + l.ID + ".", nil
			},
			did: func(c *actCtx) string { return "linked " + firstOf(c.a.From, c.f.ID) + " to " + c.a.To },
			want: func(c *actCtx) string {
				if strings.EqualFold(strings.TrimSpace(c.a.When), "hand") {
					return "link " + firstOf(c.a.From, c.f.ID) + " to " + c.a.To + ", to hand work over"
				}
				return "link " + firstOf(c.a.From, c.f.ID) + " to " + c.a.To
			}},
		{Name: "hub.links.ask", Key: factory.ActLinks, Tool: "team_links", Verb: "ask", Route: "PATCH /api/links/{link}",
			Say: "say whether a link asks first", Ask: "It reaches past this team.", Back: "You can change it back on the link; work passed on stays passed.",
			run: func(c *actCtx) (string, error) {
				if c.a.Ask == nil {
					return "", errors.New("Say whether to ask first (ask, true or false).")
				}
				if err := c.s.Hub.SetLinkAsk(c.a.Link, *c.a.Ask); err != nil {
					return "", err
				}
				return "Changed the link " + c.a.Link + ".", nil
			},
			did: func(c *actCtx) string { return "changed the link " + c.a.Link },
			want: func(c *actCtx) string {
				if c.a.Ask != nil && !*c.a.Ask {
					return "let the link " + c.a.Link + " pass work on without asking first"
				}
				return "make the link " + c.a.Link + " ask first"
			}},
		{Name: "hub.links.prompt", Key: factory.ActLinks, Tool: "team_links", Verb: "prompt", Route: "PATCH /api/links/{link}",
			Say: "change what a link tells the other Lead", Ask: "It reaches past this team.", Back: "You can change it back on the link.",
			run: func(c *actCtx) (string, error) {
				if err := c.s.Hub.SetLinkPrompt(c.a.Link, c.a.Prompt); err != nil {
					return "", err
				}
				return "Changed the prompt of the link " + c.a.Link + ".", nil
			},
			did:  func(c *actCtx) string { return "changed the prompt of the link " + c.a.Link },
			want: func(c *actCtx) string { return "change what the link " + c.a.Link + " tells the other team's Lead" }},
		{Name: "hub.links.into", Key: factory.ActLinks, Tool: "team_links", Verb: "into", Route: "PATCH /api/links/{link}",
			Say: "say which lane a link's work goes into", Ask: "It reaches past this team.", Back: "You can change it back on the link.",
			run: func(c *actCtx) (string, error) {
				if strings.TrimSpace(c.a.Into) == "" {
					return "", errors.New("Say which lane the work goes into (into, waiting or backlog).")
				}
				if err := c.s.Hub.SetLinkInto(c.a.Link, c.a.Into); err != nil {
					return "", err
				}
				return "Work over the link " + c.a.Link + " goes into " + c.a.Into + " now.", nil
			},
			did:  func(c *actCtx) string { return "set the link " + c.a.Link + " to put work into " + c.a.Into },
			want: func(c *actCtx) string { return "put the work of the link " + c.a.Link + " into " + c.a.Into }},
		{Name: "hub.links.remove", Key: factory.ActLinks, Tool: "team_links", Verb: "remove", Route: "DELETE /api/links/{link}",
			Say: "remove a link", Ask: "It reaches past this team.", Back: "You can add the link again.",
			run: func(c *actCtx) (string, error) {
				if err := c.s.Hub.RemoveLink(c.a.Link); err != nil {
					return "", err
				}
				return "Removed the link " + c.a.Link + ".", nil
			},
			did:  func(c *actCtx) string { return "removed the link " + c.a.Link },
			want: func(c *actCtx) string { return "remove the link " + c.a.Link }},

		// --- a setting only: Yes on a merge card (team_card answer) ---
		{Name: factory.ActMerge, Say: "say Yes on merge cards", Ask: "A merge changes your checkout; auto mode already says Yes when the check passed and the branch does not go into main."},

		// --- notes of any member ---
		{Name: "notes.list", Tool: "team_notes", Verb: "list", Read: true, Say: "read any member's notes",
			run: func(c *actCtx) (string, error) {
				if err := c.needTarget(); err != nil {
					return "", err
				}
				ns, err := c.f.ReadNotes(c.f.RoleOf(c.target()))
				if err != nil {
					return "", err
				}
				return notesText(ns, c.name()+" keeps no notes."), nil
			}},
		{Name: "notes.add", Tool: "team_notes", Verb: "add", Say: "add a note to any member",
			run: func(c *actCtx) (string, error) {
				if err := c.needTarget(); err != nil {
					return "", err
				}
				role := c.f.RoleOf(c.target())
				add := c.f.AddNote
				if role == c.f.Lead() { // the Lead's own note
					add = func(m, text string) (factory.Note, error) { return c.f.AddNoteWith(m, text, "") }
				}
				n, err := add(role, c.a.Text)
				if err != nil {
					return "", err
				}
				return "Kept as " + n.ID + " in " + c.name() + "'s notes.", nil
			},
			did: func(c *actCtx) string { return "added a note for " + c.name() }},
		{Name: "notes.remove", Tool: "team_notes", Verb: "remove", Say: "remove any member's note",
			run: func(c *actCtx) (string, error) {
				if err := c.needTarget(); err != nil {
					return "", err
				}
				role := c.f.RoleOf(c.target())
				remove := c.f.RemoveNote
				if role == c.f.Lead() { // the Lead's own note
					remove = c.f.RemoveOwnNote
				}
				if err := remove(role, c.a.ID); err != nil {
					return "", err
				}
				return "Removed " + c.a.ID + " from " + c.name() + "'s notes.", nil
			},
			did: func(c *actCtx) string { return "removed " + c.a.ID + " from " + c.name() + "'s notes" }},

		// --- skills from the internet (skills.go) ---
		skillPropose,

		// --- what the owner sees ---
		{Name: "team.read", Tool: "team_read", Read: true, Say: "see as the owner does: seats, tasks, cards, holds, spend, flow, settings",
			run: func(c *actCtx) (string, error) {
				return c.s.teamRead(c.f, c.parent != nil, c.a.What, c.target(), c.a.Limit, c.a.Period)
			}},

		// --- page routes with no Lead tool ---
		{Name: "page.skill_look", Route: "POST /api/f/{id}/skills/preview", Why: "It shows the owner a skill before he adds it, and changes nothing. skill_propose reads the skill the same way and puts it to him on a card."},
		{Name: "page.skill_remove", Route: "DELETE /api/f/{id}/members/{m}/skills/{name}", Why: "The owner added the skill, so he takes it away; the Lead switches it off with team_seat set, toolsOff skill:<name>."},
		{Name: "page.skill_undo", Route: "POST /api/f/{id}/members/{m}/skills/{name}/undo", Why: "The owner takes back a Remove of his own; the Lead proposes a skill with skill_propose."},
		extraInstall,
		{Name: "page.extra_remove", Route: "DELETE /api/offered/{extra}", Why: "It takes a package away from every team on this computer, which the owner does himself; the Lead switches a member's web search or mock pages off with team_seat set, toolsOff."},
		{Name: "page.chat_awake", Route: "PUT /api/chat/awake", Why: "Whether the owner's computer may sleep is his own choice, for every team."},
		{Name: "page.chat_token", Route: "PUT /api/chat/token", Why: "The bot's token is the owner's secret, for every team; no member sees it."},
		{Name: "page.chat_remove", Route: "DELETE /api/chat/token", Why: "The owner's bot and phone are his own, for every team."},
		{Name: "page.chat_code", Route: "POST /api/chat/code", Why: "Pairing a phone gives it the owner's voice to every Lead; only the owner does it."},
		{Name: "page.chat_unpair", Route: "DELETE /api/chat/pair", Why: "The owner's bot and phone are his own, for every team."},
		{Name: "page.chat_cards", Route: "PUT /api/chat/cards", Why: "Whether cards reach the owner's phone is his own choice, for every team."},
		{Name: "page.chat_reports", Route: "PUT /api/chat/reports", Why: "Which reports reach the owner's phone is his own choice, for every team."},
		{Name: "page.send_key", Route: "POST /api/f/{id}/send/key", Why: "The key to the git address is the owner's secret; no member gives or changes it."},
		{Name: "page.factory_move", Route: "POST /api/factories/move", Why: "The owner arranges the teams in his bar; it changes nothing about a team."},
		{Name: "page.new_team_preview", Route: "POST /api/factories/preview", Why: "It shows the owner which model each member of a team about to be made would get, and changes nothing."},
		{Name: "page.pi_login", Route: "POST /api/setup/login", Why: "Signing Pi in is set up on this computer by the owner, for every team."},
		{Name: "page.pi_install", Route: "POST /api/setup/install", Why: "Installing Pi is set up on this computer by the owner, for every team."},
		{Name: "page.shutdown", Route: "POST /api/shutdown", Why: "The command line's stop, with its own token; it stops rig-roll for every team."},
		{Name: "page.save", Route: "POST /api/save", Why: "The command line's save, with its own token: the file goes where the owner says on this computer."},
		{Name: "page.restore", Route: "POST /api/restore", Why: "The command line's restore of a saved team, with its own token; it makes a team, which the owner does."},
		{Name: "page.release", Route: "POST /api/release", Why: "The command line's release of a held team, with its own token; a held team has no Lead at work."},
		{Name: "page.agent", Route: "POST /api/agent/{tool}", Why: "This is where the members' tools come in."},
		{Name: "page.limits", Route: "POST /api/limits", Why: "Opening the top bar's panel asks for newer plan limits; the Lead reads the same figures with team_read, what money, which asks too."},
		{Name: "page.folders", Route: "POST /api/folders", Why: "The folder line of the New team window on the hub: it lists this computer's folders for the owner to pick from."},
		{Name: "page.builder_open", Route: "POST /api/builder/chats", Why: "The hub's builder makes new teams in its own chat with the owner; it is not a part of this team."},
		{Name: "page.builder_say", Route: "POST /api/builder/chats/{chat}/say", Why: "The hub's builder chat is the owner's own."},
		{Name: "page.builder_confirm", Route: "POST /api/builder/chats/{chat}/confirm", Why: "The hub's builder chat is the owner's own."},
		{Name: "page.builder_tool", Route: "POST /api/builder/tool/{tool}", Why: "This is where the hub builder's tools come in."},
		{Name: "page.upload", Route: "POST /api/f/{id}/uploads", Why: "Attaches a file from the owner's computer; members reach the project's files already."},
		{Name: "page.reveal", Route: "POST /api/f/{id}/reveal", Why: "Opens a window on the owner's screen; members show the owner a file with send_file."},
		{Name: "page.server_add", Route: "POST /api/servers", Why: "The owner connects a server with its key, which only he holds."},
		{Name: "page.server_test", Route: "POST /api/servers/test", Why: "The owner tries a connection with his own SSH keys or a server's key."},
		{Name: "page.server_change", Route: "PATCH /api/servers/{server}", Why: "The owner changes how his hub reaches a server, with his own keys."},
		{Name: "page.server_remove", Route: "DELETE /api/servers/{server}", Why: "The owner takes a server off his hub; it is not a change to this team."},
		{Name: "page.far", Route: "POST /api/far/{id}/{op}", Why: "Another rig-roll passes linked work to and from a team here; the link is what the owner or the Lead makes."},
	}
	actions = append(actions, scheduleActions...)
	actions = append(actions, teamRows()...)
}

// actionFor is the row for a tool and its action field.
func actionFor(tool, verb string) *action {
	for _, a := range actions {
		if a.Tool == tool && (a.Verb == "" || a.Verb == verb) {
			return a
		}
	}
	return nil
}

func actionNamed(name string) *action {
	for _, a := range actions {
		if a.Name == name {
			return a
		}
	}
	return nil
}

// askByKey is a row that asks the owner, by its setting.
func askByKey(key string) *action {
	for _, a := range actions {
		if a.Ask != "" && a.key() == key {
			return a
		}
	}
	return nil
}

// groupTool says whether tool is one of the Lead's grouped tools, which
// agent() hands to leadAct.
func groupTool(tool string) bool {
	for _, a := range actions {
		if a.Tool == tool && a.run != nil {
			return true
		}
	}
	return false
}

// verbsOf lists the actions a grouped tool offers.
func verbsOf(tool string) []string {
	var out []string
	for _, a := range actions {
		if a.Tool == tool && a.Verb != "" && a.Now == "" {
			out = append(out, a.Verb)
		}
	}
	return out
}

// leadAct runs one of the Lead's grouped tools: the Lead only, a reason for
// every change, the guards, the approve card for what needs the owner's
// Yes, and a line in the team's activity.
func (s *Server) leadAct(f *factory.Factory, caller, tool string, raw []byte) (string, error) {
	var in actArgs
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return "", errors.New("The call could not be read: " + err.Error())
		}
	}
	if f.RoleOf(caller) != f.Lead() {
		return "", fmt.Errorf("Only the Lead can use %s.", tool)
	}
	verb := strings.TrimSpace(in.Action)
	a := actionFor(tool, verb)
	if a == nil || a.run == nil {
		return "", fmt.Errorf("%s needs an action: one of %s.", tool, strings.Join(verbsOf(tool), ", "))
	}
	if err := a.refused(f); err != nil {
		return "", err
	}
	c := &actCtx{s: s, f: f, a: &in}
	if err := c.onCrew(a); err != nil {
		return "", err
	}
	if a.Read {
		return a.run(c)
	}
	if c.reason() == "" {
		return "", errors.New("Say why, in a few plain words (reason); the owner reads it in the team's activity.")
	}
	if a.self != "" && c.parent == nil && c.target() != "" && f.RoleOf(c.target()) == f.Lead() {
		return "", fmt.Errorf("You are the Lead: you cannot %s.", a.self)
	}
	ask := a.Ask != "" && (a.Always || !f.LeadMay(a.key())) && !(a.makesTeams && f.OwnerTurn())
	if c.parent != nil {
		ask = crewAsks(a, &in)
	}
	if ask {
		args, facts := string(raw), []string(nil)
		if a.before != nil {
			var err error
			if facts, args, err = a.before(c); err != nil {
				return "", err
			}
		}
		q := a.want(c)
		ev := append([]string{"Why it asks you: " + a.Ask}, facts...)
		if a.Name == "settings.def_update" {
			ev = append(ev, defEvidence(c)...)
		}
		if c.parent != nil {
			var err error
			if q, args, err = c.crewCard(q, args); err != nil {
				return "", err
			}
		} else if !a.Always {
			ev = append(ev, f.Named("To let the Lead do this without asking, turn on \""+factory.CapitalFirst(askByKey(a.key()).Say)+"\" under \"The Lead may do without asking\" in Settings."))
		}
		back := cmp.Or(a.Back, "rig-roll cannot undo this.")
		return f.AskApproval(a.Name, q, c.reason(), args, "rig-roll does it now. "+back, ev)
	}
	return s.runAction(c, a)
}

// defEvidence says on a definition update's approve card which files would
// change. When the preview fails it says nothing: the update itself reports
// the error after a Yes.
func defEvidence(c *actCtx) []string {
	files, err := c.f.DefinitionFiles(c.a.Dir, c.a.Prompts)
	if err != nil {
		return nil
	}
	if len(files) == 0 {
		return []string{"Nothing would change."}
	}
	return append([]string{"These files would change:"}, capFiles(files)...)
}

// capFiles keeps at most five lines and says how many more there are.
func capFiles(lines []string) []string {
	const most = 5
	if len(lines) <= most {
		return lines
	}
	return append(append([]string{}, lines[:most]...), fmt.Sprintf("and %d more", len(lines)-most))
}

// runAction does an action and puts its line in the team's activity.
func (s *Server) runAction(c *actCtx, a *action) (string, error) {
	if err := a.refused(c.f); err != nil { // again: a card is answered later
		return "", err
	}
	out, err := a.run(c)
	if err != nil {
		return "", err
	}
	if a.Read {
		return out, nil
	}
	did := a.did(c)
	if c.parent != nil {
		c.crewDid(a, did)
		return "In the crew " + c.f.Summary().Name + ": " + out, nil
	}
	line := c.f.Named("The Lead ") + did
	if c.approved {
		line = c.f.Named("On your Yes, the Lead ") + did
	}
	line += ": " + strings.TrimRight(c.reason(), ".") + "."
	if a.Undo != "" {
		line += " To undo: " + a.Undo + "."
	}
	c.f.LeadDid(line)
	return out, nil
}

// runApproved runs an action after the owner's Yes on its approve card.
func (s *Server) runApproved(f *factory.Factory, name, args string) (string, error) {
	a := actionNamed(name)
	if a == nil || a.run == nil {
		return "", fmt.Errorf("rig-roll has no action %q any more.", name)
	}
	var in actArgs
	if err := json.Unmarshal([]byte(args), &in); err != nil {
		return "", errors.New(f.Named("The Lead's call could not be read again: ") + err.Error())
	}
	c := &actCtx{s: s, f: f, a: &in, approved: true}
	if err := c.onCrew(a); err != nil {
		return "", err
	}
	return s.runAction(c, a)
}

// actionInfo is one action that asks the owner first, for the Settings
// list "The Lead may do without asking".
type actionInfo struct {
	Key  string `json:"key"`
	Say  string `json:"say"`
	Ask  string `json:"ask"`
	Free bool   `json:"free"`
}

func askList(f *factory.Factory) []actionInfo {
	free := f.Config().LeadFree
	seen := map[string]bool{}
	out := []actionInfo{}
	for _, a := range actions {
		if a.Ask == "" || a.Always || seen[a.key()] || a.refused(f) != nil {
			continue
		}
		seen[a.key()] = true
		out = append(out, actionInfo{Key: a.key(), Say: factory.CapitalFirst(a.Say), Ask: a.Ask, Free: free[a.key()]})
	}
	return out
}

// patchConfigFor changes the team's settings as the page does.
func (s *Server) patchConfigFor(f *factory.Factory, p factory.ConfigPatch) (string, error) {
	if len(configFields(p)) == 0 && p.Auto == nil && p.LeadFree == nil {
		return "", errors.New("Say which setting to change.")
	}
	if err := s.patchTeam(f, p); err != nil {
		return "", err
	}
	return "Changed.", nil
}

func exportTo(f *factory.Factory, dir string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("Name the folder to export to.")
	}
	dir, _ = platform.ExpandHome(dir)
	return hub.Export(f.Project, dir)
}

func countOf(raw json.RawMessage) (*int, error) {
	var auto string
	if json.Unmarshal(raw, &auto) == nil && strings.EqualFold(strings.TrimSpace(auto), "auto") {
		return nil, nil
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, errors.New("count is a whole number of copies, or \"auto\".")
	}
	return &v, nil
}

// moneyWords, autoWords and definitionWords say what a change is about, for
// its activity line and its approve card.
func moneyWords(c *actCtx) string {
	return "the money settings (" + strings.Join(configFields(c.a.ConfigPatch), ", ") + ")"
}

func autoWords(c *actCtx) string {
	if c.a.Auto != nil && *c.a.Auto {
		return "auto mode on"
	}
	return "auto mode off"
}

func definitionWords(c *actCtx) string {
	words := "the team's definition from " + firstOf(c.a.Dir, "factory/")
	if c.a.Prompts {
		words += ", prompts included"
	}
	return words
}

// patched is what a change of a member's settings changes, for the activity
// line.
func patched(c *actCtx) []string {
	a := c.a
	var out []string
	if a.Model != nil {
		out = append(out, "model "+*a.Model)
	}
	if a.Thinking != nil {
		out = append(out, "thinking "+*a.Thinking)
	}
	if a.HandoverTokens != nil || a.WhenFull != nil {
		when := c.f.WhenFull(c.f.RoleOf(c.target()))
		if a.WhenFull != nil {
			when = *a.WhenFull
		}
		words := "fresh start"
		if when == "compact" {
			words = "compaction"
		}
		if a.HandoverTokens != nil {
			words += fmt.Sprintf(" at %d tokens", *a.HandoverTokens)
		}
		out = append(out, words)
	}
	if a.DisplayName != nil {
		out = append(out, "name "+*a.DisplayName)
	}
	if a.ToolsOff != nil {
		out = append(out, "tools off: "+firstOf(strings.Join(*a.ToolsOff, ", "), "none"))
	}
	if len(a.Sections) > 0 {
		out = append(out, "prompt "+firstOf(strings.Join(c.prompt, ", "), "unchanged"))
	}
	return out
}

// atOnce is the limit on tasks started at once as team_settings takes it.
func atOnce(sum factory.Summary) any {
	if sum.TasksAtOnce == 0 {
		return "auto"
	}
	return sum.TasksAtOnce
}

func configFields(p factory.ConfigPatch) []string {
	var out []string
	if p.Name != nil {
		out = append(out, "name "+*p.Name)
	}
	if p.TeamCap != nil {
		out = append(out, fmt.Sprintf("team cap %d", *p.TeamCap))
	}
	if p.IdleMinutes != nil {
		out = append(out, fmt.Sprintf("idle wait %g minutes", *p.IdleMinutes))
	}
	if p.Check != nil {
		out = append(out, "check "+firstOf(*p.Check, "none"))
	}
	if p.Scaling != nil {
		if *p.Scaling {
			out = append(out, "Scaling on")
		} else {
			out = append(out, "Scaling off")
		}
	}
	if p.RetroEvery != nil {
		out = append(out, fmt.Sprintf("retro after %d merged tasks", *p.RetroEvery))
	}
	if n, given, _ := p.TasksLimit(); given {
		s := "tasks started at once: rig-roll decides"
		if n != nil {
			s = fmt.Sprintf("tasks started at once %d", *n)
		}
		out = append(out, s)
	}
	if p.Route != nil {
		out = append(out, fmt.Sprintf("small route %v", *p.Route))
	}
	if r := p.ModelFallback; r != nil {
		s := "fallback for " + r.Model
		if r.Fallback != nil {
			s += " to " + *r.Fallback
		}
		if r.Percent != nil {
			s += fmt.Sprintf(" at %d%%", *r.Percent)
		}
		if r.On != nil && !*r.On {
			s += ", off"
		} else if r.On != nil {
			s += ", on"
		}
		out = append(out, s)
	}
	if p.SpendLimit != nil {
		out = append(out, fmt.Sprintf("daily limit $%g", *p.SpendLimit))
	}
	if p.SlowAtPercent != nil {
		out = append(out, fmt.Sprintf("slow down at %d%%", *p.SlowAtPercent))
	}
	if v := p.PauseAtPercent; v != nil && *v == 0 {
		out = append(out, "pause at the account limit off")
	} else if v != nil {
		out = append(out, fmt.Sprintf("pause at %d%% of the account limit", *v))
	}
	return out
}

func notesText(ns []factory.Note, none string) string {
	if len(ns) == 0 {
		return none
	}
	var b strings.Builder
	for _, n := range ns {
		b.WriteString(factory.NoteLine(n) + "\n")
	}
	return b.String()
}

func firstOf(xs ...string) string {
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			return x
		}
	}
	return ""
}

// readLimit is the most lines or rows one team_read gives: the Scaling
// log keeps no more than that.
const readLimit = 200

// readOpen is the most open tasks team_read lists one by one.
const readOpen = 30

// readSeat is one seat in team_read's short answer: what the page shows at
// a glance, without its prompt, tools or tool texts.
type readSeat struct {
	Name        string               `json:"name"`
	DisplayName string               `json:"displayName"`
	Lead        bool                 `json:"lead,omitempty"`
	Model       string               `json:"model"`
	Thinking    string               `json:"thinking"`
	HandoverAt  int                  `json:"handoverTokens"`
	WhenFull    string               `json:"whenFull"`
	Status      string               `json:"status"`
	StatusText  string               `json:"statusText"`
	Context     factory.ContextUsage `json:"context"`
	RunsOn      string               `json:"runsOn,omitempty"`
	Hold        string               `json:"hold,omitempty"`
	Missing     []string             `json:"missing,omitempty"`
	Copies      []readCopy           `json:"copies"`
}

// readCopy is one copy in team_read's short answer.
type readCopy struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Task   string `json:"task,omitempty"`
	Stage  string `json:"stage,omitempty"`
}

// shortTeam is the team part of team_read: one entry per seat and copy.
func shortTeam(sum factory.Summary) map[string]any {
	seats := []readSeat{}
	for _, m := range sum.Members {
		st := readSeat{Name: m.Name, DisplayName: m.DisplayName, Lead: m.Lead, Model: m.Model, Thinking: m.Thinking, HandoverAt: m.HandoverAt, WhenFull: m.WhenFull,
			Status: m.Status, StatusText: m.StatusText, Context: m.Context, RunsOn: m.RunsOn, Missing: m.Missing, Copies: []readCopy{}}
		if m.Hold != nil {
			st.Hold = m.Hold.Short
		}
		for _, c := range m.Copies {
			st.Copies = append(st.Copies, readCopy{Name: c.Name, Status: c.Status, Task: c.Task, Stage: c.Stage})
		}
		seats = append(seats, st)
	}
	type turn struct {
		Kind string `json:"kind"`
		Task string `json:"task,omitempty"`
	}
	queue := []turn{}
	for _, t := range sum.LeadQueue {
		queue = append(queue, turn{t.Kind, t.Task})
	}
	out := map[string]any{"name": sum.Name, "status": sum.Status, "activity": sum.Activity, "members": seats,
		"leadQueue": queue, "leadLine": sum.LeadLine, "held": sum.HeldLine, "warnings": sum.Warnings}
	if len(sum.Removed) > 0 {
		out["removed"] = sum.Removed
	}
	return out
}

// seatInFull is one seat with what the short team part leaves out: its
// prompt sections, its tools and the ones switched off, and its notes.
func seatInFull(f *factory.Factory, member string) (map[string]any, error) {
	role := f.RoleOf(member)
	if role == "" {
		return nil, fmt.Errorf("This team has no seat or copy called %q. Its seats: %s.", member, strings.Join(f.MemberNames(), ", "))
	}
	var info *factory.MemberInfo
	for _, m := range f.Members() {
		if m.Name == role {
			info = &m
			break
		}
	}
	if info == nil {
		return nil, fmt.Errorf("This team has no seat called %q.", role)
	}
	sections, _, err := f.PromptSections(role)
	if err != nil {
		return nil, err
	}
	var notes any
	if ns, err := f.ReadNotes(role); err != nil {
		notes = err.Error()
	} else {
		notes = len(ns)
	}
	return map[string]any{"seat": info, "promptSections": sections, "notes": notes}, nil
}

// shortScale is the scale part of team_read: per seat its size and what
// holds it, then the newest limit lines of the Scaling log.
func shortScale(v factory.ScaleView, limit int) map[string]any {
	holds := map[string]factory.ScaleHold{}
	for _, h := range v.Holds {
		holds[h.Role] = h
	}
	type seat struct {
		Name    string       `json:"name"`
		Copies  int          `json:"copies"`
		Lowest  int          `json:"lowest"`
		Highest int          `json:"highest"`
		Fixed   *factory.Pin `json:"fixed,omitempty"`
		Hold    string       `json:"hold,omitempty"`
		Waiting int          `json:"waiting"`
	}
	seats := []seat{}
	for _, r := range v.Roles {
		s := seat{Name: r.Name, Copies: len(r.Copies), Lowest: r.Lowest, Highest: r.Highest, Fixed: r.Pin, Waiting: r.Waiting}
		if h, ok := holds[r.Name]; ok {
			s.Hold = h.Log
		}
		seats = append(seats, s)
	}
	log := v.Entries
	if len(log) > limit {
		log = log[:limit]
	}
	return map[string]any{"summary": v.Summary, "teamCap": v.TeamCap, "idleMinutes": v.IdleMinutes, "slowAtPercent": v.SlowAtPercent,
		"seats": seats, "notes": v.Notes, "log": log, "logLines": len(v.Entries)}
}

// shortIgnored is the page's Ignored row for team_read: at most 15 lines of
// at most 200 characters.
func shortIgnored(sum factory.Summary) []string {
	const most, width = 15, 200
	lines := append(append([]string{}, sum.Warnings...), sum.Ignored...)
	for _, l := range sum.ImportLeftOut {
		lines = append(lines, "At import: "+l)
	}
	more := len(lines) - most
	if more > 0 {
		lines = lines[:most]
	}
	for i, l := range lines {
		lines[i] = factory.ClipRunes(l, width)
	}
	if more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more, in Settings, Definition", more))
	}
	return lines
}

// shortTasks is the tasks part of team_read: the line, then each open task
// in a few fields, the newest readOpen of them.
func shortTasks(f *factory.Factory) map[string]any {
	type task struct {
		ID       string `json:"id"`
		Kind     string `json:"kind,omitempty"`
		Title    string `json:"title"`
		State    string `json:"state"`
		Place    string `json:"place,omitempty"`
		Wait     string `json:"wait,omitempty"`
		LeadWait string `json:"leadWait,omitempty"`
		Stuck    bool   `json:"stuck,omitempty"`
	}
	open := []task{}
	more := 0
	for _, it := range f.Items() {
		if it.State == "done" || it.Phase == factory.PhaseBacklog {
			continue // the line counts the Backlog
		}
		if len(open) == readOpen {
			more++
			continue
		}
		t := task{ID: it.ID, Title: it.Title, State: it.State, Place: it.PlaceText, Wait: it.Wait, LeadWait: it.LeadWait, Stuck: it.Stuck}
		if t.Place == "" {
			t.Place = it.Summary
		}
		if it.Kind != "conversation" {
			t.Kind = it.Kind
		}
		open = append(open, t)
	}
	out := map[string]any{"line": f.QueueList(), "open": open}
	if more > 0 {
		out["moreOpen"] = more
	}
	return out
}

// teamRead is the team as the owner's page shows it at a glance, for the
// Lead: every part short. member with what team gives one seat in full,
// limit more Scaling lines; period the Analytics
// page's period (today, 7d or all) with what flow or usage; crew: f is the
// caller's crew, so only what it may do there is listed.
func (s *Server) teamRead(f *factory.Factory, crew bool, what, member string, limit int, period string) (string, error) {
	what = strings.ToLower(strings.TrimSpace(what))
	if what == "" && member != "" {
		what = "team"
	}
	if what == "" {
		what = "all"
	}
	if limit <= 0 {
		limit = 10
	}
	limit = min(limit, readLimit)
	if member != "" {
		if what != "team" {
			return "", errors.New("member works with what team: it gives that one seat in full.")
		}
		seat, err := seatInFull(f, member)
		if err != nil {
			return "", err
		}
		b, err := json.Marshal(map[string]any{"team": seat})
		return string(b), err
	}
	sum := f.Summary()
	out := map[string]any{}
	want := func(k string) bool { return what == "all" || what == k }
	if want("team") {
		out["team"] = shortTeam(sum)
	}
	if want("tasks") {
		out["tasks"] = shortTasks(f)
	}
	if want("cards") {
		out["cards"] = sum.Waiting
	}
	if want("scale") {
		out["scale"] = shortScale(f.Scale(), limit)
	}
	if want("money") || want("settings") {
		out["money"] = map[string]any{"spentToday": sum.Spend, "dailyLimit": sum.SpendLimit, "setLimit": sum.BaseLimit, "slowAtPercent": sum.SlowAtPercent, "pauseAtPercent": sum.PauseAtPercent}
	}
	if p := f.Plan(); want("money") && p != nil {
		// What the owner's top bar shows. The Lead's turn never waits for a
		// provider: what is old is asked for in the background.
		out["money"].(map[string]any)["plan"] = p.View()
		go p.Refresh(context.Background())
	}
	if want("settings") {
		settings := map[string]any{"auto": sum.Auto, "route": sum.Route, "check": sum.Check,
			"teamCap": sum.TeamCap, "idleMinutes": sum.IdleMinutes, "retroEvery": sum.RetroEvery, "tasksAtOnce": atOnce(sum), "leadMayWithoutAsking": askList(f),
			"modelFallbacks": sum.Fallbacks, "sendMergedWorkTo": f.SendTo()}
		if lines := shortIgnored(sum); len(lines) != 0 {
			settings["ignored"] = lines
		}
		out["settings"] = settings
	}
	// The Flow page's figures; not in all, which stays short.
	if what == "flow" {
		out["flow"] = f.Flow(period)
	}
	// What was spent, by seat, day, task and tool, of the Analytics page.
	if what == "usage" {
		p := f.Analytics(period, "")
		p.Flow, p.Tools = nil, p.Tools[:min(15, len(p.Tools))]
		out["usage"] = p
	}
	if want("actions") {
		var rows []map[string]string
		for _, a := range actions {
			if a.run == nil || a.refused(f) != nil {
				continue
			}
			how, does := "do now", a.Say
			if a.Ask != "" && (a.Always || !f.LeadMay(a.key())) {
				how = "asks the owner"
				if a.makesTeams {
					how = "at once when the owner's own message asks, else asks the owner"
				}
			}
			if crew {
				said, ok := crewActions[a.Name]
				if !ok {
					continue
				}
				how, does = crewHow(a), firstOf(said, does)
			}
			row := map[string]string{"tool": a.Tool, "action": a.Verb, "does": does}
			if a.Now != "" {
				row = map[string]string{"tool": a.Now, "does": does}
			}
			if how != "do now" { // most are; left out, the part stays short
				row["how"] = how
			}
			rows = append(rows, row)
		}
		out["actions"] = rows
	}
	if len(out) == 0 {
		return "", errors.New("what is one of all, team, tasks, cards, scale, money, settings, flow, usage, actions.")
	}
	b, err := json.Marshal(out)
	return string(b), err
}

// memberHelp lists what add_member can name, for a call that was refused.
func memberHelp(f *factory.Factory) string {
	c := f.MemberChoices()
	var ready, after []string
	for _, m := range c.Members {
		ready = append(ready, m.ID+" ("+m.Job+")")
	}
	for _, s := range c.Spots {
		after = append(after, firstOf(s.After, "(empty: before the first)"))
	}
	return "Ready-made members for template: " + strings.Join(ready, ", ") + ". It can step in after: " + strings.Join(after, ", ") + "."
}

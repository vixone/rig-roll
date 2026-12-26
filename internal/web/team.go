package web

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"rigroll/internal/factory"
	"rigroll/internal/platform"
	"rigroll/internal/testhub"
)

// agent answers a tool call from a member's Pi. It is reached without the
// page's Origin, so it needs the member's own token.
func (s *Server) agent(w http.ResponseWriter, r *http.Request) {
	fid, member := r.Header.Get("X-Rigroll-Factory"), r.Header.Get("X-Rigroll-Member")
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	want := s.Hub.AgentToken(fid, member)
	if want == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		fail(w, http.StatusUnauthorized, errors.New("This call needs a member's token."))
		return
	}
	f := s.Hub.Factory(fid)
	if f == nil || f.Member(member) == nil {
		fail(w, http.StatusNotFound, errors.New("There is no such factory or member."))
		return
	}
	// member is the copy that calls (builder-2); notes, tools and the
	// Lead's rights belong to its role (builder).
	copyName, member := member, f.RoleOf(member)
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		fail(w, http.StatusBadRequest, errors.New("The request could not be read."))
		return
	}
	if tool := r.PathValue("tool"); f.IsAside(copyName) && !factory.AsideMay(tool) {
		if tool == "tools" { // its short list must not replace the Lead's
			reply(w, 200, map[string]any{"result": "ok"})
			return
		}
		fail(w, http.StatusConflict, errors.New("The Lead's second session only sizes tasks: it may not use "+tool+"."))
		return
	}
	if tool := r.PathValue("tool"); groupTool(tool) && !ownSeatRemove(tool, raw) {
		out, err := s.leadAct(f, copyName, tool, raw)
		if err != nil {
			fail(w, http.StatusConflict, err)
			return
		}
		reply(w, 200, map[string]any{"result": out})
		return
	}
	if r.PathValue("tool") == "goal_change" { // its add is a list, unlike task_edit's
		var c factory.GoalChange
		if err := json.Unmarshal(raw, &c); err != nil {
			fail(w, http.StatusBadRequest, errors.New("The request could not be read."))
			return
		}
		out, err := f.GoalChange(member, c)
		if err != nil {
			fail(w, http.StatusConflict, err)
			return
		}
		reply(w, 200, map[string]any{"result": out})
		return
	}
	var in struct {
		To, Text, About, Question, ID, Path, Caption, State, Summary, Title, Card, Answer, Where, Ref, Reason, Add string
		Evidence                                                                                                   []string
		Tools                                                                                                      []factory.ToolInfo
		Cancel                                                                                                     bool
		Role, Why                                                                                                  string
		Count                                                                                                      json.RawMessage
		Criteria                                                                                                   []string
		// The extra tools: testhub, browser, git_view and design.
		Action, URL, Target, Key, Name, Code, Commit string
		Width, Height                                int
		Steps                                        []testhub.Call
		// guard: the call Pi asks about before it runs (guard.go).
		Tool, Command string
		// task_move by lane (lanes.go): the lane, the lane the Lead saw it
		// in, the stage, the task it needs, and sure.
		Lane, Seen, Stage, Need string
		Sure                    bool
		// task_create and task_edit: the tasks it waits for; nil leaves them.
		Needs  *[]string
		Pieces []factory.Piece // goal_split, with Reason
		// goal_split: the numbers the goal's words name.
		Workers, Cap *factory.SaidNumber
		Backlog      bool // task_list: name the tasks in the Backlog too
		// task_list: the tasks in the archive that hold Words.
		Archived bool
		Full     bool
		Args     []string
		// limit_seen: one model response's rate-limit headers.
		Provider, Model string
		Status          int
		Headers         map[string]string
		// The decisions log.
		Kind, Task, Replaces, Words string
		Limit                       int
		// note_add: the task whose merge ends the note.
		Until string

		EndCommand bool `json:"end_command"` // message_member (endcmd.go)
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			fail(w, http.StatusBadRequest, errors.New("The request could not be read."))
			return
		}
	}
	var out any
	switch r.PathValue("tool") {
	case "guard":
		out = f.Guard(copyName, in.Tool, in.Path, in.Command)
	case "hold":
		out = f.Hold(copyName)
	case "message_member":
		if said, team, terr := s.Hub.TeamMessage(f, copyName, in.To, in.Text, in.About); team { // another team's name
			out, err = said, terr
			break
		}
		out, err = f.MessageMember(copyName, in.To, in.Text, in.About, in.EndCommand)
	case "ask_owner":
		out, err = f.AskOwner(copyName, in.Question, in.Evidence, in.About)
	case "note_add":
		var n factory.Note
		if n, err = f.AddNoteWith(member, in.Text, in.Until); err == nil {
			out = "Kept as " + n.ID + ". You will have it in later sessions."
			if n.Until != "" {
				out = "Kept as " + n.ID + " until " + n.Until + " is merged; rig-roll removes it then."
			}
		}
	case "note_list":
		var ns []factory.Note
		if ns, err = f.ReadNotes(member); err == nil {
			out = notesText(ns, "You keep no notes yet.")
		}
	case "note_search":
		if _, err = f.ReadNotes(member); err == nil {
			out = notesText(f.SearchNotes(member, in.Words), "None of your notes holds all of these words.")
		}
	case "note_remove":
		if err = f.RemoveOwnNote(member, in.ID); err == nil {
			out = "Removed " + in.ID + "."
		}
	case "limit_seen":
		out, err = f.LimitSeen(copyName, factory.LimitHeaders{Provider: in.Provider, Model: in.Model, Status: in.Status, Headers: in.Headers})
	case "testhub":
		out, err = f.TestHub(copyName, in.Action)
	case "browser":
		out, err = f.Browser(copyName, testhub.Call{Action: in.Action, URL: in.URL, Target: in.Target, Text: in.Text, Key: in.Key, Name: in.Name, Code: in.Code, Width: in.Width, Height: in.Height, Full: in.Full, Steps: in.Steps})
	case "git_view":
		out, err = f.GitView(copyName, in.Action, in.Path, in.Commit)
	case "design":
		out, err = f.Design(copyName, in.Action, in.Path, in.Text, in.Args)
	case "send_file":
		limit := 0
		if s.Chat != nil {
			limit = s.Chat.FileLimit()
		}
		out, err = f.SendFile(copyName, in.Path, in.Caption, in.About, limit)
	case "item_update":
		out, err = f.UpdateItem(member, in.ID, in.State, in.Summary)
	case "task_create":
		out, err = f.CreateTaskIn(member, in.Title, in.Text, in.About, in.Lane, deref(in.Needs)...)
	case "junk_list":
		out, err = f.JunkList(copyName, raw)
	case "goal_split":
		out, err = f.GoalSplit(member, in.Task, in.Pieces, factory.PlanSaid{Workers: in.Workers, Cap: in.Cap, Reason: in.Reason})
	case "task_stop":
		out, err = f.StopTask(member, in.ID, in.Reason)
	case "task_edit":
		out, err = f.EditTaskWith(member, in.ID, factory.TaskEdit{Title: in.Title, Text: in.Text, Add: in.Add, Needs: in.Needs, Criteria: in.Criteria, Reason: in.Reason})
	case "task_move":
		if strings.TrimSpace(in.Lane) != "" {
			out, err = f.MoveLane(member, in.ID, in.Lane, factory.HandMove{Seen: in.Seen, Stage: in.Stage, Need: in.Need, Sure: in.Sure})
		} else {
			out, err = f.MoveTask(member, in.ID, in.Where, in.Ref)
		}
	case "task_list":
		if member != f.Lead() {
			err = errors.New("Only the Lead can see the line of tasks.")
		} else {
			switch {
			case in.Archived:
				out = f.ArchiveList(in.Words)
			case in.Backlog:
				out = f.QueueListBacklog()
			default:
				out = f.QueueList()
			}
		}
	case "scale_role":
		var n *int
		var auto string
		if json.Unmarshal(in.Count, &auto) == nil && strings.EqualFold(strings.TrimSpace(auto), "auto") {
			n = nil
		} else {
			var v int
			if err = json.Unmarshal(in.Count, &v); err != nil {
				err = errors.New("count is a whole number of copies, or \"auto\".")
				break
			}
			n = &v
		}
		out, err = f.ScaleRole(copyName, in.Role, n, in.Why)
	case "seat_remove":
		out, err = f.SeatRemoveTool(copyName, in.Role, in.Why)
	case "card_answer":
		out, err = f.CardAnswer(member, in.Card, in.Answer, in.Text)
	case "log_search":
		out, err = f.LogSearchTool(factory.LogQuery{Words: in.Words, Kind: in.Kind, Task: in.Task, ID: in.ID, Limit: in.Limit})
	case "log_add":
		out, err = f.LogAddTool(copyName, factory.LogIn{Kind: in.Kind, Title: in.Title, Why: in.Why, Task: in.Task, Replaces: in.Replaces})
	case "hub_rebuild":
		out, err = s.hubRebuild(f, member, in.Cancel)
	case "tools":
		f.SetTools(member, in.Tools)
		out = "ok"
	default:
		fail(w, http.StatusNotFound, errors.New("There is no such tool."))
		return
	}
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]any{"result": out})
}

// upload keeps a file the owner attached.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, factory.MaxUpload+1))
	if err != nil || len(data) > factory.MaxUpload {
		fail(w, http.StatusRequestEntityTooLarge, errors.New("The file is larger than 20 MB."))
		return
	}
	path, err := f.Upload(r.URL.Query().Get("name"), data)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, map[string]string{"path": path})
}

// reveal shows a file in the system's file manager, when it is inside the
// project or the factory's own folder.
func (s *Server) reveal(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	var in struct{ Path string }
	if !read(w, r, &in) {
		return
	}
	abs, err := f.Inside(in.Path)
	if err != nil {
		fail(w, http.StatusForbidden, err)
		return
	}
	if err := platform.Reveal(abs); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, 200, map[string]string{})
}

// uploaded serves an attached picture back to the page for its preview.
func (s *Server) uploaded(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	p := f.UploadPath(r.PathValue("name"))
	types := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}
	ct := types[strings.ToLower(filepath.Ext(p))]
	if p == "" || ct == "" {
		fail(w, http.StatusNotFound, errors.New("There is no such picture."))
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, p)
}

func (s *Server) itemDiff(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	files, err := f.ItemDiff(r.PathValue("item"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	reply(w, 200, map[string]any{"files": files})
}

func (s *Server) recheck(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	if _, err := f.Recheck(r.PathValue("item")); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]string{})
}

// retroNow is "Retro now" on the Analytics page: the Lead's next retro, at once.
func (s *Server) retroNow(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	text, err := f.RetroNow()
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]string{"text": text})
}

// deref is the list behind p, or none.
func deref(p *[]string) []string {
	if p == nil {
		return nil
	}
	return *p
}

package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"rigroll/internal/factory"
	"rigroll/internal/skills"
)

// The page's side of adding a skill from the internet: look at it, add it,
// remove it, undo the Remove (factory/skills.go), and the Lead's
// skill_propose.

// skillLook is POST /api/f/{id}/skills/preview: the whole skill, or choices
// when the repository has several. It keeps nothing.
func (s *Server) skillLook(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	var in struct {
		skills.Request
		Member string `json:"member"`
	}
	if !read(w, r, &in) {
		return
	}
	sk, err := f.ReadSkill(r.Context(), in.Request, in.Member)
	var several *skills.Several
	if errors.As(err, &several) {
		reply(w, 200, map[string]any{"repo": several.Repo, "choices": several.Choices})
		return
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, map[string]any{"skill": sk, "source": sk.Source()})
}

func (s *Server) skillAdd(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	var in struct {
		skills.Request
		Members []string `json:"members"`
	}
	if !read(w, r, &in) {
		return
	}
	out, err := f.AddSkill(r.Context(), in.Request, in.Members)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, map[string]string{"result": out})
}

func (s *Server) skillRemove(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	if err := f.RemoveSkill(r.PathValue("m"), r.PathValue("name")); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

func (s *Server) skillUndo(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	if err := f.UndoSkill(r.PathValue("m"), r.PathValue("name")); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

// proposal is the Lead's proposal as a request for the skill.
func (c *actCtx) proposal() skills.Request {
	return skills.Request{From: c.a.Address, Path: c.a.Path, Commit: c.a.Commit, Hash: c.a.Hash}
}

// pinSkill reads the skill the Lead proposes before the owner is asked, pins
// its folder, commit and hash into the call, so a Yes adds what the card
// showed and nothing else. It gives the card's facts and the pinned call.
func pinSkill(c *actCtx) ([]string, string, error) {
	if err := c.needTarget(); err != nil {
		return nil, "", err
	}
	if strings.Contains(strings.TrimSpace(c.a.Address), "\n") || strings.HasPrefix(strings.TrimSpace(c.a.Address), "---") {
		return nil, "", errors.New("Propose a skill by its address: a skills.sh page, owner/repo/skill, or a GitHub link.")
	}
	c.a.Commit, c.a.Hash = "", ""
	sk, err := c.f.ReadSkill(context.Background(), c.proposal(), c.target())
	var several *skills.Several
	if errors.As(err, &several) {
		return nil, "", fmt.Errorf("%s Call skill_propose again with the folder as path.", several.Error())
	}
	if err != nil {
		return nil, "", err
	}
	c.a.Path, c.a.Commit, c.a.Hash, c.a.Title = sk.Path, sk.Commit, sk.Hash, sk.Name
	args, err := json.Marshal(map[string]string{"address": c.a.Address, "path": c.a.Path, "commit": c.a.Commit, "hash": c.a.Hash, "title": c.a.Title,
		"member": c.f.RoleOf(c.target()), "reason": c.reason()})
	return []string{
		"What it says it does: " + sk.Description,
		fmt.Sprintf("From %s at commit %s. Licence: %s.", sk.Source(), sk.Commit[:12], sk.Licence),
		fmt.Sprintf("It costs about %d tokens on every turn, and about %d more when it is read. Files: %d.", sk.Tokens, sk.BodyTokens, len(sk.Files)),
		"The button Read it first shows the text of every file.",
	}, string(args), err
}

var skillPropose = &action{Name: factory.ActSkill, Tool: "skill_propose", Route: "POST /api/f/{id}/skills", Always: true,
	Say: "give a member a skill from the internet", Ask: "A skill is text from strangers that your members act on.",
	before: pinSkill,
	run: func(c *actCtx) (string, error) {
		return c.f.AddSkill(context.Background(), c.proposal(), []string{c.target()})
	},
	did:  func(c *actCtx) string { return "gave " + c.name() + " the skill " + c.a.Title },
	want: func(c *actCtx) string { return "give " + c.name() + " the skill " + c.a.Title },
	Undo: "Remove on the skill's row, on the member's Tools and skills page"}

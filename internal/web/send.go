package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/worktree"
)

// "Send merged work to" (factory/send.go): the page's routes, and the Lead's
// action, which always waits for the owner's Yes.

var sendToAction = &action{Name: "settings.send_to", Tool: "team_settings", Verb: "send_to", Route: "POST /api/f/{id}/send", Always: true,
	Say: "change where merged work is sent", Ask: "It sends the team's work to another computer.",
	before: pinSendTo,
	run: func(c *actCtx) (string, error) {
		// The card named an address and a branch of the checkout: a Yes is
		// for those and no others.
		if *c.a.SendTo != "" {
			if a, local, err := sendFrom(c.f); err != nil || a != c.a.Address || local != c.a.From {
				return "", errors.New("The git address or the checkout's branch has changed since this was asked. Nothing was changed.")
			}
		}
		return c.f.SetSendTo(*c.a.SendTo)
	},
	did: func(c *actCtx) string {
		if sendBranch(c.a) == "" {
			return "turned sending merged work off"
		}
		return "set merged work to be sent to " + *c.a.SendTo + " at the git address"
	},
	want: func(c *actCtx) string {
		if sendBranch(c.a) == "" {
			return "stop sending merged work to the git address"
		}
		return "send merged work to " + sendBranch(c.a) + " at the git address"
	},
}

// sendBranch is the asked-for branch, "" when none is given.
func sendBranch(a *actArgs) string {
	if a.SendTo == nil {
		return ""
	}
	return *a.SendTo
}

// sendFrom is the address and the checkout's branch that turning sending on
// would tie together now.
func sendFrom(f *factory.Factory) (address, local string, err error) {
	a, err := worktree.OriginAddress(f.Project)
	if err != nil {
		return "", "", err
	}
	local, err = worktree.Current(f.Project)
	return a.URL, local, err
}

// pinSendTo refuses what only the owner picks or what cannot be done, and
// keeps on the card the address it is about.
func pinSendTo(c *actCtx) ([]string, string, error) {
	if c.a.SendTo == nil {
		return nil, "", errors.New(`Give sendTo: a branch at the project's git address, or "" to turn sending off.`)
	}
	to := strings.TrimSpace(*c.a.SendTo)
	c.a.SendTo = &to
	var address, local string
	var facts []string
	if to == "" {
		facts = []string{"Sending would be off. The merged work stays in the checkout."}
	} else {
		if strings.EqualFold(to, "main") || strings.EqualFold(to, "master") {
			return nil, "", fmt.Errorf("Only the owner sends to %s: they pick it themselves in Settings. Ask for another branch.", to)
		}
		if err := worktree.CheckBranchName(to); err != nil {
			return nil, "", err
		}
		var err error
		if address, local, err = sendFrom(c.f); err != nil {
			return nil, "", err
		}
		facts = []string{fmt.Sprintf("After each merge, rig-roll would send the checkout's branch %s to %s at %s.", local, to, address)}
	}
	args, err := json.Marshal(map[string]string{"sendTo": to, "address": address, "from": local, "reason": c.reason()})
	return facts, string(args), err
}

// sendView is GET /api/f/{id}/send.
func (s *Server) sendView(w http.ResponseWriter, r *http.Request) {
	if f := s.fac(w, r); f != nil {
		reply(w, 200, f.SendTo())
	}
}

// sendSet is POST /api/f/{id}/send: the owner's own word, so main too.
func (s *Server) sendSet(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	var in struct{ Branch *string }
	if !read(w, r, &in) {
		return
	}
	if in.Branch == nil {
		fail(w, http.StatusBadRequest, errors.New("The request could not be read."))
		return
	}
	if _, err := f.SetSendTo(*in.Branch); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, f.SendTo())
}

// sendKey is POST /api/f/{id}/send/key: a new key for the git address.
func (s *Server) sendKey(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	var in hub.GitSource
	if !read(w, r, &in) {
		return
	}
	if err := s.Hub.SetGitKey(f.ID, in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, f.SendTo())
}

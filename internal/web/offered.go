package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"rigroll/internal/offered"
)

// The packages of others that the owner installs with a click on a member's
// Tools and skills page (internal/offered), and the Lead's extra_install.

// offeredInstall begins an install and returns at once; the row follows it.
func (s *Server) offeredInstall(w http.ResponseWriter, r *http.Request) {
	if err := s.Hub.Offered().Start(r.PathValue("extra")); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

func (s *Server) offeredRemove(w http.ResponseWriter, r *http.Request) {
	if err := s.Hub.Offered().Remove(r.PathValue("extra")); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

// named is an offered package as a sentence names it.
func named(e offered.Extra) string { return e.Title + " (" + e.Name + " " + e.Version + ")" }

// askInstall refuses a call there is nothing to ask the owner about, and
// gives the approve card's facts.
func askInstall(c *actCtx) ([]string, string, error) {
	e, ok := offered.Get(c.a.Extra)
	if !ok {
		return nil, "", fmt.Errorf("rig-roll offers no package for %q; extra is web or design.", c.a.Extra)
	}
	store := c.s.Hub.Offered()
	if p, _ := store.Find(e.ID); p != "" || c.f.HasExtraPackage(e.ID) {
		return nil, "", fmt.Errorf("%s is installed already on this computer.", e.Title)
	}
	if installing, _ := store.Status(e.ID); installing {
		return nil, "", errors.New(e.Title + " is being installed now.")
	}
	args, err := json.Marshal(map[string]string{"extra": e.ID, "reason": c.reason()})
	return []string{
		e.Before,
		e.About + ". From npm, into rig-roll's own folder, for every team on this computer.",
	}, string(args), err
}

var extraInstall = &action{Name: "extra.install", Tool: "extra_install", Route: "POST /api/offered/{extra}/install", Always: true,
	Say: "install a package of others on this computer", Ask: "It is code from others that runs on this computer.",
	before: askInstall,
	run: func(c *actCtx) (string, error) {
		e, ok := offered.Get(c.a.Extra)
		store := c.s.Hub.Offered()
		if p, _ := store.Find(c.a.Extra); ok && p != "" {
			return named(e) + " is installed already.", nil
		}
		if err := store.Install(c.a.Extra); err != nil {
			return "", err
		}
		return named(e) + " is installed; each member with the extra has it at its next start.", nil
	},
	did: func(c *actCtx) string {
		e, _ := offered.Get(c.a.Extra)
		return "installed " + named(e)
	},
	want: func(c *actCtx) string {
		e, _ := offered.Get(c.a.Extra)
		return "install " + named(e) + " from npm on this computer"
	},
	Undo: "Remove on its row, on a member's Tools and skills page"}

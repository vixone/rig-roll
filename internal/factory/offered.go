package factory

import (
	"errors"
	"strings"

	"rigroll/internal/offered"
)

// The extras "web" and "design" need a package of others (internal/offered):
// rig-roll's own copy, installed on the owner's click, or else the one in the
// owner's own Pi, which rig-roll only reads. Members run with rig-roll's Pi
// folder, which loads neither: web's folder is given with -e, design's skill
// with --skill.

// findExtra is rig-roll's copy of an extra's package, or the owner's: the
// path Pi loads and its version, own true for the owner's. "" when neither.
func (f *Factory) findExtra(id string) (path, version string, own bool) {
	if path, version = f.opt.Offered.Find(id); path != "" {
		return path, version, false
	}
	path, version = offered.Find(id, ownerPiDir())
	return path, version, path != ""
}

const askForExtra = " The owner installs it with Install on a member's Tools and skills page, under Extras; the Lead can ask for it with extra_install (extra "

// findWebAccess is the folder of pi-web-access, which Pi loads with -e.
func (f *Factory) findWebAccess() (string, error) {
	if p, _, _ := f.findExtra("web"); p != "" {
		return p, nil
	}
	return "", errors.New("web search is not installed on this computer (pi-web-access)." + askForExtra + "web).")
}

// findImpeccable is the folder of the impeccable skill.
func (f *Factory) findImpeccable() (string, error) {
	if p, _, _ := f.findExtra("design"); p != "" {
		return p, nil
	}
	return "", errors.New("impeccable is not installed on this computer (pi-impeccable)." + askForExtra + "design).")
}

// OfferedRow is the row of an offered package on a member's Tools and skills
// page.
type OfferedRow struct {
	Extra string `json:"extra"`
	Title string `json:"title"`
	// State is none, installing, failed, installed (by rig-roll) or own (in
	// the owner's Pi only).
	State string `json:"state"`
	Head  string `json:"head"`
	Text  string `json:"text"`
}

// offeredRows are the rows of a role's extras that need a package.
func (f *Factory) offeredRows(extras []string) []OfferedRow {
	var out []OfferedRow
	for _, e := range offered.Extras {
		if !contains(extras, e.ID) {
			continue
		}
		state, head, text := "none", e.Title+" — not installed.", e.Before+" "+e.About+"."
		path, version, own := f.findExtra(e.ID)
		installing, failure := f.opt.Offered.Status(e.ID)
		switch {
		case installing:
			state, head = "installing", e.Title+" — installing…"
		case path != "" && !own:
			state, head, text = "installed", e.Title+" — installed ("+e.Name+" "+version+").", e.After
		case failure != "":
			state, text = "failed", "The install failed: "+strings.TrimRight(failure, ".")+". Check that this computer is online, then try again."
			if own {
				head = e.Title + " — not installed by rig-roll."
			}
		case own:
			state, head, text = "own", e.Title+" — installed in your Pi ("+e.Name+" "+version+").", "rig-roll uses that copy and does not change it. "+e.After
		}
		out = append(out, OfferedRow{Extra: e.ID, Title: e.Title, State: state, Head: head, Text: text})
	}
	return out
}

// OfferedChanged is called when an install or a removal of an extra begins
// or ends, files true when what is installed may have changed: the members
// with the extra then start their Pi again when they are next idle. The page
// hears of every step.
func (f *Factory) OfferedChanged(id string, files bool) {
	f.mu.Lock()
	if files && f.opt.TeamTools {
		for role, w := range f.def.Workers {
			if contains(extOf(w).Extras, id) {
				f.restartIdle(role)
			}
		}
	}
	f.mu.Unlock()
	f.emit(Event{Kind: "member"}) // the page's factory stream: read the team again
	f.changed()
}

// HasExtraPackage says whether an extra's package is there, rig-roll's or the
// owner's.
func (f *Factory) HasExtraPackage(id string) bool {
	p, _, _ := f.findExtra(id)
	return p != ""
}

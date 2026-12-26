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
	return findExtra(f.opt.Offered, id)
}

func findExtra(store *offered.Store, id string) (path, version string, own bool) {
	if path, version = store.Find(id); path != "" {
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
	// Ready says a copy is there to load, so the row has a switch.
	Ready bool `json:"ready"`
	// From is the package, its version and where it comes from, in one line.
	From string `json:"from"`
	Text string `json:"text"`
	// Tools are the tools the package brings, shown with the row.
	Tools []string `json:"tools"`
}

// packagesOff are the extras whose package is switched off for a member,
// "extra:<id>" in its toolsOff: its Pi starts without the package. The
// switches of single tools are kept beside it.
func packagesOff(toolsOff []string) []string {
	var out []string
	for _, e := range offered.Extras {
		if contains(toolsOff, "extra:"+e.ID) {
			out = append(out, e.ID)
		}
	}
	return out
}

// extrasOn are a role's extras but those whose package is switched off for
// it. Call with f.mu held.
func (f *Factory) extrasOn(role string) []string {
	off := packagesOff(f.toolsOff(role))
	var out []string
	for _, e := range extOf(f.def.Workers[role]).Extras {
		if !contains(off, e) && !(e == "writing" && f.alone()) { // the skill is about briefing others
			out = append(out, e)
		}
	}
	return out
}

// offeredRows are the rows of a role's extras that need a package.
func (f *Factory) offeredRows(extras []string) []OfferedRow {
	rows := offeredRows(f.opt.Offered, extras)
	for i := range rows {
		rows[i].Text = f.named(rows[i].Text)
	}
	return rows
}

// OfferedExtra is one extra's row on this computer, for a team not yet made.
func OfferedExtra(store *offered.Store, id string) OfferedRow {
	return offeredRows(store, []string{id})[0]
}

func offeredRows(store *offered.Store, extras []string) []OfferedRow {
	var out []OfferedRow
	for _, e := range offered.Extras {
		if !contains(extras, e.ID) {
			continue
		}
		state, text := "none", e.Before+" "+e.About+"."
		path, version, own := findExtra(store, e.ID)
		where := "installed by rig-roll"
		switch {
		case path == "":
			version, where = e.Version, "not installed"
		case own:
			where = "from your Pi"
		}
		installing, failure := store.Status(e.ID)
		switch {
		case installing:
			state = "installing"
		case path != "" && !own:
			state, text = "installed", e.After
		case failure != "":
			state, text = "failed", "The install failed: "+strings.TrimRight(failure, ".")+". Check that this computer is online, then try again."
		case own:
			state, text = "own", "rig-roll uses that copy and does not change it. "+e.After
		}
		from := strings.TrimSpace(e.Name+" "+version) + " · " + where
		out = append(out, OfferedRow{Extra: e.ID, Title: e.Title, State: state, Ready: path != "", From: from, Text: text, Tools: ExtraTools[e.ID]})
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

package hub

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/store"
)

// A Lead's rebuild leaves a note in the hub's folder just before the build
// starts; the new server reads it once after the restart and tells that
// Lead, and the page, that it is running on the new build.

// rebuildNote is rebuild-note.json.
type rebuildNote struct {
	Factory string `json:"factory"`
	By      string `json:"by"`
	At      string `json:"at"`
	// Auto marks a self-update of auto mode (T-125): after the restart the
	// team's activity gets one line and the Lead no turn. Newer is how
	// many commits it brought.
	Auto  bool `json:"auto,omitempty"`
	Newer int  `json:"newer,omitempty"`
	// Cut is what the restart did not wait for.
	Cut []string `json:"cut,omitempty"`
}

// noteFresh is how old a note may be and still be told: a build is
// bounded by ten minutes.
const noteFresh = 20 * time.Minute

func (h *Hub) notePath() string { return filepath.Join(h.opt.Home, "rebuild-note.json") }

// SaveRebuildNote says the Lead of factory asked for the rebuild about to
// start.
func (h *Hub) SaveRebuildNote(factory string) error {
	by := "lead"
	if f := h.Factory(factory); f != nil {
		by = f.Lead()
	}
	return store.WriteJSON(h.notePath(), rebuildNote{Factory: factory, By: by, At: time.Now().UTC().Format(time.RFC3339)})
}

// SaveSelfNote says auto mode set the rebuild about to start, for the
// team of factory, bringing newer commits.
func (h *Hub) SaveSelfNote(factory string, newer int) error {
	return store.WriteJSON(h.notePath(), rebuildNote{Factory: factory, By: "auto mode", At: time.Now().UTC().Format(time.RFC3339), Auto: true, Newer: newer})
}

// SaveCut adds to the note what the restart cuts, or leaves a note with
// that alone: the page's Rebuild has none.
func (h *Hub) SaveCut(cut []string) error {
	var n rebuildNote
	if ok, err := store.ReadJSON(h.notePath(), &n); !ok || err != nil {
		n = rebuildNote{By: "page"}
	}
	n.At, n.Cut = time.Now().UTC().Format(time.RFC3339), cut
	return store.WriteJSON(h.notePath(), n)
}

// DropRebuildNote forgets the note, when the build did not start or failed.
func (h *Hub) DropRebuildNote() { os.Remove(h.notePath()) }

// AfterRestart tells the Lead who asked for a rebuild, once, that rig-roll
// runs on the new build at commit, and keeps the line for the page.
func (h *Hub) AfterRestart(commit string) {
	var n rebuildNote
	ok, err := store.ReadJSON(h.notePath(), &n)
	if !ok || err != nil {
		return
	}
	h.DropRebuildNote()
	if at, err := time.Parse(time.RFC3339, n.At); err != nil || time.Since(at) > noteFresh {
		return
	}
	if len(commit) > 7 {
		commit = commit[:7]
	}
	if commit == "" {
		commit = "an unknown commit"
	}
	cut := ""
	if len(n.Cut) > 0 {
		cut = " It did not wait for: " + strings.TrimRight(strings.Join(n.Cut, "; "), ".") + "."
	}
	f := h.Factory(n.Factory)
	if n.Auto {
		line := selfLine(n.Newer, commit) + cut
		h.mu.Lock()
		h.rebuilt = line
		h.mu.Unlock()
		if f != nil {
			f.ActivityNote(line)
		}
		h.notify()
		return
	}
	line := "rig-roll was rebuilt and restarted at " + time.Now().Format("2006-01-02 15:04") + ", now at " + commit + "." + cut
	name := n.Factory
	if f != nil {
		name = f.Name
	}
	said := line
	if name != "" {
		said += " The Lead of " + name + " asked for it."
	}
	h.mu.Lock()
	h.rebuilt = said
	h.mu.Unlock()
	if f != nil {
		f.TellLead(line)
	}
	h.notify()
}

// selfLine is the activity's line after a self-update: "rig-roll updated
// itself: 3 new commits, now at 0123456."
func selfLine(newer int, commit string) string {
	n := "1 new commit"
	if newer != 1 {
		n = strconv.Itoa(newer) + " new commits"
	}
	return "rig-roll updated itself: " + n + ", now at " + commit + "."
}

// selfUpdate is selfupdate.json: when auto mode last set a self-update. It
// outlives the restart the self-update makes.
type selfUpdate struct {
	At time.Time `json:"at"`
}

func (h *Hub) selfPath() string { return filepath.Join(h.opt.Home, "selfupdate.json") }

// LastSelfUpdate is when auto mode last set a self-update, or zero.
func (h *Hub) LastSelfUpdate() time.Time {
	var s selfUpdate
	if ok, err := store.ReadJSON(h.selfPath(), &s); !ok || err != nil {
		return time.Time{}
	}
	return s.At
}

// SaveSelfUpdate keeps when auto mode set a self-update.
func (h *Hub) SaveSelfUpdate(at time.Time) error {
	return store.WriteJSON(h.selfPath(), selfUpdate{At: at.UTC()})
}

// SelfFactory is the team that works on rig-roll's own checkout, or nil.
func (h *Hub) SelfFactory() *factory.Factory {
	for _, f := range h.allFactories() {
		if f.CanRebuild() {
			return f
		}
	}
	return nil
}

// Quiet says whether nothing runs or waits to run in any team.
func (h *Hub) Quiet() bool {
	for _, f := range h.allFactories() {
		if !f.Quiet() {
			return false
		}
	}
	return true
}

// MergeWaiting says whether a check or a merge runs or waits to run in any
// team.
func (h *Hub) MergeWaiting() bool {
	for _, f := range h.allFactories() {
		if f.MergeWaiting() {
			return true
		}
	}
	return false
}

func (h *Hub) allFactories() []*factory.Factory {
	h.mu.Lock()
	defer h.mu.Unlock()
	fs := make([]*factory.Factory, 0, len(h.factories))
	for _, f := range h.factories {
		fs = append(fs, f)
	}
	return fs
}

// RebuildNote is the line about the last rebuild a Lead asked for, or "".
func (h *Hub) RebuildNote() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rebuilt
}

// Busy lists who is working in every factory, as "<factory>: <who> is
// working".
func (h *Hub) Busy() []string {
	h.mu.Lock()
	var names []string
	fs := map[string]string{}
	for _, e := range h.reg {
		names = append(names, e.ID)
		fs[e.ID] = e.Name
	}
	h.mu.Unlock()
	var out []string
	for _, id := range names {
		f := h.Factory(id)
		if f == nil {
			continue
		}
		for _, b := range f.Busy() {
			out = append(out, fs[id]+": "+b)
		}
	}
	return out
}

// Notify tells the page's hub stream that something changed.
func (h *Hub) Notify() { h.notify() }

// SetDrain switches the drain for a rebuild on or off in every team: while
// it is on no new stage starts anywhere, so the teams fall idle and the
// rebuild gets its turn. Off, the line goes on at once.
func (h *Hub) SetDrain(on bool) {
	h.mu.Lock()
	h.drain = on
	var fs []*factory.Factory
	for _, f := range h.factories {
		fs = append(fs, f)
	}
	h.mu.Unlock()
	for _, f := range fs {
		f.SetDrain(on)
	}
	h.notify()
}

// Draining says whether a rebuild drains the teams now.
func (h *Hub) Draining() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.drain
}

// DrainStages is how many stages a drain still waits for, in every team.
func (h *Hub) DrainStages() int {
	h.mu.Lock()
	var fs []*factory.Factory
	for _, f := range h.factories {
		fs = append(fs, f)
	}
	h.mu.Unlock()
	n := 0
	for _, f := range fs {
		n += f.DrainStages()
	}
	return n
}

// WorkingMembers is how many members are in a turn now, in every team here.
func (h *Hub) WorkingMembers() int {
	n := 0
	for _, f := range h.all() {
		n += f.WorkingMembers()
	}
	return n
}

// all is every team running here.
func (h *Hub) all() []*factory.Factory {
	h.mu.Lock()
	defer h.mu.Unlock()
	fs := make([]*factory.Factory, 0, len(h.factories))
	for _, f := range h.factories {
		fs = append(fs, f)
	}
	return fs
}

// StopWords names, for the page, what a restart stops: "Stopping 3
// members and 1 check", or "Stopping" when nothing is at work.
func (h *Hub) StopWords() string {
	checks := 0
	for _, f := range h.all() {
		checks += f.ChecksRunning()
	}
	return stopWords(h.WorkingMembers(), checks)
}

func stopWords(members, checks int) string {
	count := func(n int, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + one + "s"
	}
	switch {
	case members > 0 && checks > 0:
		return "Stopping " + count(members, "member") + " and " + count(checks, "check")
	case members > 0:
		return "Stopping " + count(members, "member")
	case checks > 0:
		return "Stopping " + count(checks, "check")
	}
	return "Stopping"
}

// SetHold starts a restart's hold in every team, and in each team opened
// meanwhile, or ends it (factory/restarthold.go).
func (h *Hub) SetHold(on bool) {
	h.mu.Lock()
	h.hold, h.holdMembers = on, on && h.holdMembers
	h.mu.Unlock()
	for _, f := range h.allFactories() {
		f.SetHold(on)
	}
	h.notify()
}

// HoldMembers is the hold's second step in every team: the members wait too.
func (h *Hub) HoldMembers() {
	h.mu.Lock()
	h.holdMembers = h.hold
	h.mu.Unlock()
	for _, f := range h.allFactories() {
		f.HoldMembers()
	}
}

// CheckOrMerge says whether a check or a merge runs in any team.
func (h *Hub) CheckOrMerge() bool {
	return slices.ContainsFunc(h.allFactories(), (*factory.Factory).CheckOrMerge)
}

// AtWork lists what a restart would cut now, in every team, and whether a
// merge is among it.
func (h *Hub) AtWork() (what []string, merging bool) {
	h.mu.Lock()
	reg := slices.Clone(h.reg)
	h.mu.Unlock()
	for _, e := range reg {
		f := h.Factory(e.ID)
		if f == nil {
			continue
		}
		busy, m := f.AtWork()
		merging = merging || m
		for _, b := range busy {
			what = append(what, e.Name+": "+b)
		}
	}
	return what, merging
}

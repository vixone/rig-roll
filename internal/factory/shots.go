package factory

// Seeing page changes (T-106): a task that changes a page file is seen as
// pictures. The Builder's hand-over without a new screenshot goes back once,
// the Reviewer's brief asks for its own screenshots, and the report lists
// the task's screenshots by path.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"rigroll/internal/worktree"
)

// DefaultPageFiles are the files whose change is a change to how a page
// looks, unless the team sets its own list. An entry ending in "/" is a
// folder.
var DefaultPageFiles = []string{"internal/web/page.html", "docs/mockup/"}

// shotMissing is said to the Builder, and on the merge card, when a page
// change was handed over with no new screenshot.
const shotMissing = "A screenshot of the page change is missing."

// pageFiles is the team's list of page files: the default when unset, and
// none (the rule off) when set empty.
func (c Config) pageFiles() []string {
	if c.PageFiles == nil {
		return DefaultPageFiles
	}
	return *c.PageFiles
}

// isPageFile tells whether path is one of list.
func isPageFile(list []string, path string) bool {
	path = filepath.ToSlash(path)
	for _, p := range list {
		if strings.HasSuffix(p, "/") && strings.HasPrefix(path, p) || path == p {
			return true
		}
	}
	return false
}

// pageChanged tells whether the task's branch, or its worktree's
// uncommitted changes, touch a page file. The caller holds f.mu.
func (f *Factory) pageChanged(it *Item) bool {
	list := f.st.Config.pageFiles()
	if len(list) == 0 || !f.git || it == nil || it.Branch == "" {
		return false
	}
	files := f.branchFiles(it)
	if more, err := worktree.Uncommitted(f.workOf(it)); err == nil {
		files = append(files, more...)
	}
	for _, p := range files {
		if isPageFile(list, p) {
			return true
		}
	}
	return false
}

// shotsOf lists a task's screenshots by path, in name order.
func (f *Factory) shotsOf(id string) []string {
	shots, _ := filepath.Glob(filepath.Join(f.convDir(id), "shots", "*.png"))
	sort.Strings(shots)
	return shots
}

// newShot tells whether the task has a screenshot taken at or after since
// (RFC 3339, to the second).
func (f *Factory) newShot(id, since string) bool {
	from, err := time.Parse(time.RFC3339, since)
	if err != nil {
		return true // no start time to compare with: do not send it back
	}
	for _, p := range f.shotsOf(id) {
		if st, err := os.Stat(p); err == nil && !st.ModTime().Truncate(time.Second).Before(from) {
			return true
		}
	}
	return false
}

// shotCheck runs when a build stage hands over on a task that changes a
// page file. With no screenshot taken in the stage it sends the stage back
// to the Builder once (true); after that it lets it go on and marks the
// merge card. The caller holds f.mu.
func (f *Factory) shotCheck(it *Item) (sendBack bool) {
	r := it.Run
	if !f.pageChanged(it) {
		r.ShotMissing = false
		return false
	}
	missing := !f.newShot(it.ID, r.Started)
	if missing && !r.ShotAsked {
		r.ShotAsked = true
		return true
	}
	r.ShotMissing = missing
	return false
}

// shotsLine lists a task's screenshots for a report, or says nothing when
// it has none.
func (f *Factory) shotsLine(it *Item) string {
	shots := f.shotsOf(it.ID)
	if len(shots) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Screenshots of this task (open each with read to look at it):\n")
	for _, p := range shots {
		b.WriteString("- " + p + "\n")
	}
	return b.String()
}

// reviewShots is what the Reviewer's brief adds for a task that changes a
// page file. The caller holds f.mu.
func (f *Factory) reviewShots(it *Item) string {
	if !f.pageChanged(it) {
		return ""
	}
	var b strings.Builder
	b.WriteString("## This task changes how a page looks\n\n")
	b.WriteString("Take your own screenshots of the changed part on your test hub (testhub, browser), at 1440 pixels wide and at the narrowest width where it shows, and look at each one. ")
	b.WriteString("Compare them with the task's mock or mockup where one exists (one the request, the plan or the project names). ")
	b.WriteString("List each screenshot in your verdict by path, with one line of what it shows and either \"no fault\" or the fault.\n\n")
	return b.String()
}

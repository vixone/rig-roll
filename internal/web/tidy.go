package web

import (
	"fmt"
	"net/http"
	"strings"

	"rigroll/internal/factory"
)

// The Tidy section of Settings, and the Lead's side of it (factory/tidy.go).

// tidyPlan is what the next sweep removes and keeps. It changes nothing.
func (s *Server) tidyPlan(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	p, err := f.TidyPlan()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, 200, p)
}

// tidyNow is "Tidy now": it sweeps and gives the lines of the tidy log.
func (s *Server) tidyNow(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	lines, err := f.TidyNow()
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]any{"lines": lines})
}

// tidyMost is how many things of a kind the Lead is told of by name.
const tidyMost = 15

// sizeWords is a number of bytes for a person: 12 KB, 3.4 MB.
func sizeWords(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d bytes", n)
	case n < 1000*1000:
		return fmt.Sprintf("%.0f KB", float64(n)/1000)
	case n < 1000*1000*1000:
		return fmt.Sprintf("%.1f MB", float64(n)/(1000*1000))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1000*1000*1000))
}

// tidyPreviewText is the plan for the Lead, short.
func tidyPreviewText(p factory.TidyPlan) string {
	var b strings.Builder
	list := func(head string, es []factory.TidyEntry) {
		fmt.Fprintf(&b, "%s\n", head)
		for i, e := range es {
			if i == tidyMost {
				fmt.Fprintf(&b, "- and %d more, in Settings, Tidy\n", len(es)-i)
				break
			}
			fmt.Fprintf(&b, "- %s: %s", e.What, e.Why)
			if e.Size > 0 {
				b.WriteString(" (" + sizeWords(e.Size) + ")")
			}
			if e.Failed != "" {
				b.WriteString("; the last try failed: " + e.Failed)
			}
			b.WriteString("\n")
		}
	}
	var moves, goes []factory.TidyEntry
	for _, e := range p.Remove {
		if e.Group == "archive" {
			moves = append(moves, e)
		} else {
			goes = append(goes, e)
		}
	}
	if len(goes) == 0 {
		b.WriteString("The next tidy-up removes nothing.\n")
	} else {
		list(fmt.Sprintf("The next tidy-up removes %d (%s):", len(goes), sizeWords(p.Size)), goes)
	}
	if len(moves) > 0 {
		list(fmt.Sprintf("It moves %d to the archive, items/archive/, where each can still be read:", len(moves)), moves)
	}
	if len(p.Keep) > 0 {
		list(fmt.Sprintf("It keeps %d:", len(p.Keep)), p.Keep)
	}
	if p.Card != "" {
		b.WriteString("Branches that were never merged wait for the owner's answer on " + p.Card + ".\n")
	}
	return strings.TrimSpace(b.String())
}

// tidyDoneText is what a sweep did, for the Lead.
func tidyDoneText(lines []factory.TidyLine) string {
	var failed []string
	n, moved, size := 0, 0, int64(0)
	for _, l := range lines {
		if l.Failed {
			failed = append(failed, l.What+" ("+strings.TrimPrefix(l.Result, "failed: ")+")")
			continue
		}
		if l.Group == "archive" {
			moved++
			continue
		}
		n++
		size += l.Size
	}
	out := "Nothing was left over."
	const each = " Each is a line in .rig-roll/logs/tidy-<month>.jsonl."
	switch {
	case n > 0 && moved > 0:
		out = fmt.Sprintf("Removed %d (%s) and moved %d to the archive.", n, sizeWords(size), moved) + each
	case n > 0:
		out = fmt.Sprintf("Removed %d (%s).", n, sizeWords(size)) + each
	case moved > 0:
		out = fmt.Sprintf("Moved %d to the archive.", moved) + each
	case len(failed) > 0:
		out = "Nothing was removed."
	}
	if len(failed) > 0 {
		if k := len(failed) - tidyMost; k > 0 {
			failed = append(failed[:tidyMost], fmt.Sprintf("and %d more", k))
		}
		out += " Could not remove or move: " + strings.Join(failed, "; ") + "."
	}
	return out
}

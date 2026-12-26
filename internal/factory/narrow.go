package factory

import (
	"fmt"
	"strconv"
	"strings"
)

// How a goal's split spreads over its workers. A piece's step is one after the
// last of the pieces it needs; every piece counts as one step, since nobody
// knows how long one takes. A narrow place is a step in which fewer than half
// of the workers have a piece while at least as many pieces as workers wait in
// later steps. One report that gathers everything at the end is not one.

// wider is how a Lead keeps clear of a narrow place.
const wider = "write what every piece needs into the pieces themselves when it is short; cut the shared thing so that each part holds up only the pieces that use it; or let the others start on a first draft and bring their results in line at the end"

// spreadLine is the one line on how the pieces spread, with each narrow place
// and then the Lead's reason, and whether there is a narrow place. The needs
// are known and go in no circle (checkNeeds).
func spreadLine(pieces []Piece, workers int, reason string) (string, bool) {
	byKey := map[string]Piece{}
	for _, p := range pieces {
		byKey[p.Key] = p
	}
	depth := map[string]int{}
	var stepOf func(key string) int
	stepOf = func(key string) int {
		if depth[key] == 0 {
			d := 1
			for _, n := range byKey[key].Needs {
				d = max(d, stepOf(n)+1)
			}
			depth[key] = d
		}
		return depth[key]
	}
	var steps [][]Piece
	for _, p := range pieces {
		d := stepOf(p.Key)
		for len(steps) < d {
			steps = append(steps, nil)
		}
		steps[d-1] = append(steps[d-1], p)
	}

	line, places, after, was := "Side by side: ", "", len(pieces), false
	for i, step := range steps {
		after -= len(step)
		narrow := 2*len(step) < workers && after >= workers
		switch {
		case i == 0:
		case narrow || was:
			line += ", then "
		default:
			line += ", "
		}
		line += strconv.Itoa(len(step))
		was = narrow
		if !narrow {
			continue
		}
		var names []string
		for _, p := range step[:min(len(step), 3)] {
			names = append(names, fmt.Sprintf("%s (%s)", p.Key, p.Title))
		}
		if more := len(step) - len(names); more > 0 {
			names = append(names, fmt.Sprintf("%d more", more))
		}
		named := names[0]
		if last := len(names) - 1; last > 0 {
			named = strings.Join(names[:last], ", ") + " and " + names[last]
		}
		places += fmt.Sprintf(" Narrow place in step %d: only %s can run while %s wait.", i+1, named, pieceCount(after))
	}
	line = sentence(line) + places
	if places != "" && reason != "" {
		line += " The Lead's reason: " + sentence(reason)
	}
	return line, places != ""
}

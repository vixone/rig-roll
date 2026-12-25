package builder

import (
	"errors"
	"fmt"
	"strings"

	"rigroll/internal/ofs"
)

// CopySpec is how few and how many copies of one member may run. A number
// left out keeps the member's own.
type CopySpec struct {
	Name    string `json:"name"`
	Lowest  *int   `json:"lowest,omitempty"`
	Highest *int   `json:"highest,omitempty"`
}

// sideBySide is added to the Lead of a custom team with copies.
const sideBySide = "- When parts of the work can run side by side, file each as a separate task with task_create, with its full context. rig-roll starts and stops copies by itself as tasks wait."

// manyCopies says whether the proposal lets some member run as more than one.
func manyCopies(copies []CopySpec) bool {
	for _, c := range copies {
		if c.Highest != nil && *c.Highest > 1 {
			return true
		}
	}
	return false
}

// setCopies writes the proposed numbers into the spec folder dir, under the
// rules of the factory format, and gives the definition as it then is.
func setCopies(dir string, def *ofs.Factory, copies []CopySpec) (*ofs.Factory, error) {
	var bad []string
	several := false // the owner asked for copies, so he asked for Scaling
	seen := map[string]bool{}
	for _, c := range copies {
		w := def.Workers[c.Name]
		switch {
		case w == nil:
			bad = append(bad, fmt.Sprintf("There is no member %q to set copies for.", c.Name))
			continue
		case seen[c.Name]:
			bad = append(bad, fmt.Sprintf("The copies of %q are given twice.", c.Name))
			continue
		}
		seen[c.Name] = true
		lo, hi := w.Lowest, w.Highest
		if c.Lowest != nil {
			lo = *c.Lowest
		}
		if c.Highest != nil {
			hi = *c.Highest
		}
		if c.Name == def.Foreman {
			if (c.Lowest != nil && lo != 1) || (c.Highest != nil && hi != 1) {
				bad = append(bad, fmt.Sprintf("%q leads the team, and the Lead is always one: leave its copies out.", c.Name))
			}
			continue
		}
		several = several || (c.Highest != nil && hi > 1) || (c.Lowest != nil && lo > 1)
		if err := ofs.SetScale(dir, c.Name, lo, hi); err != nil {
			bad = append(bad, err.Error())
		}
	}
	if len(bad) > 0 {
		return nil, errors.New("Fix these and propose again:\n- " + strings.Join(bad, "\n- "))
	}
	if several {
		if err := ofs.SetScaling(dir, true); err != nil {
			return nil, err
		}
	}
	return ofs.Load(dir)
}

// sameCopies says whether a team's definition has the card's members, each
// with the card's numbers.
func sameCopies(def *ofs.Factory, members []MemberSpec) bool {
	if len(def.Workers) != len(members) {
		return false
	}
	for _, m := range members {
		w := def.Workers[m.Name]
		if w == nil || (m.Name != def.Foreman && (w.Lowest != m.Lowest || w.Highest != m.Highest)) {
			return false
		}
	}
	return true
}

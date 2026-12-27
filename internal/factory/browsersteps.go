package factory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"rigroll/internal/testhub"
)

// stepsTimeout is the time one steps call has, under the 5 minutes the
// member's Pi waits for an answer.
const stepsTimeout = 4 * time.Minute

// stepsMost is how much of what eval, snapshot and console gave back one
// answer holds; a variable for tests.
var stepsMost = 60000

// lockBrowser waits for the copy's browser and returns what frees it.
func (f *Factory) lockBrowser(m *Member) func() {
	th := &f.tests
	th.mu.Lock()
	if th.browsers == nil {
		th.browsers = map[string]*sync.Mutex{}
	}
	l := th.browsers[m.Copy]
	if l == nil {
		l = &sync.Mutex{}
		th.browsers[m.Copy] = l
	}
	th.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// browserSteps runs browser calls in order, each with the checks of a call
// of its own, and answers one line for each. A step that fails ends the run.
func (f *Factory) browserSteps(m *Member, dir string, steps []testhub.Call) (string, error) {
	if len(steps) == 0 {
		return "", errors.New("Give the steps: a list of browser calls, each with its action.")
	}
	if len(steps) > testhub.MaxSteps {
		return "", fmt.Errorf("One call takes at most %d steps; you gave %d. Split them over more calls.", testhub.MaxSteps, len(steps))
	}
	for i, c := range steps {
		if c.Action == "steps" {
			return "", fmt.Errorf("Step %d is steps: a step can't hold steps of its own. List its calls here instead.", i+1)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), stepsTimeout)
	defer cancel()
	var lines []string
	room := stepsMost
	for i, c := range steps {
		if c.Action == "screenshot" && strings.TrimSuffix(c.Name, ".png") == "" {
			// Two in one second must not write the same file.
			c.Name = fmt.Sprintf("shot-%s-%d", time.Now().Format("150405"), i+1)
		}
		head := fmt.Sprintf("%d. %s", i+1, stepName(c))
		reads := c.Action == "eval" || c.Action == "snapshot" || c.Action == "console"
		out, err := f.browserCall(ctx, m, dir, c, reads)
		switch {
		case err != nil:
			lines = append(lines, head+": failed: "+err.Error())
			var rest []string
			for j := i + 1; j < len(steps); j++ {
				rest = append(rest, fmt.Sprintf("%d. %s", j+1, stepName(steps[j])))
			}
			if rest != nil {
				lines = append(lines, "Not run: "+strings.Join(rest, ", "))
			}
			return fmt.Sprintf("Stopped at step %d of %d; what was done before stays.\n", i+1, len(steps)) + strings.Join(lines, "\n"), nil
		case c.Action == "screenshot":
			lines = append(lines, head+": "+out)
		case !reads:
			lines = append(lines, head+": done")
		case room <= 0:
			lines = append(lines, head+": (left out, the answer is full; ask for it in a call of its own)")
		default:
			room -= len(out)
			sep := " "
			if strings.Contains(out, "\n") {
				sep = "\n"
			}
			lines = append(lines, head+":"+sep+out)
		}
	}
	return strings.Join(lines, "\n"), nil
}

// stepName is a step in a few words: its action and what it acts on.
func stepName(c testhub.Call) string {
	switch c.Action {
	case "resize":
		return fmt.Sprintf("resize %d×%d", c.Width, c.Height)
	case "click", "hover", "check", "uncheck", "fill", "select":
		return c.Action + " " + c.Target
	case "press":
		return c.Action + " " + c.Key
	case "goto":
		return c.Action + " " + c.URL
	}
	return c.Action
}

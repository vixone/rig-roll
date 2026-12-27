package hub

import (
	"cmp"
	"os"
	"path/filepath"
	"strconv"

	"rigroll/internal/factory"
)

// dailyLimits are the built-in templates whose teams start with more than the
// usual daily limit. They are kept here and not in the template's folder, so
// no folder somebody else wrote can raise a limit unseen.
var dailyLimits = map[string]dailyLimit{
	"swarm": {150, "The usual $10 would stop a swarm in about 15 minutes."},
}

type dailyLimit struct {
	USD float64
	why string
}

// usd says a limit's amount as the owner reads it.
func (l dailyLimit) usd() string { return "$" + strconv.FormatFloat(l.USD, 'f', -1, 64) }

// DefaultTemplate is the template of a team that names none.
const DefaultTemplate = "starter"

// ownTemplate is the built-in template req's new team on project comes from,
// or "": a folder of the owner's, a team folder already there and a folder
// whose team kept its settings bring their own.
func (h *Hub) ownTemplate(req CreateRequest, project string) string {
	if project != "" {
		if _, err := os.Stat(filepath.Join(factory.DefDir(project), "factory.yaml")); err == nil || hadTeam(project) {
			return ""
		}
	}
	if req.SpecDir != "" {
		return req.Builtin
	}
	return cmp.Or(req.Template, DefaultTemplate)
}

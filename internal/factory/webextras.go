package factory

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// The extra "web" comes from the owner's own Pi, read only, as design reads
// impeccable: the package npm:pi-web-access, whose extension folder is given
// to the member's Pi with -e. Members run with rig-roll's own Pi folder,
// which loads none of the owner's packages.

const webPackage = "npm:pi-web-access"

// errNoWebAccess says in plain words that the package is not installed.
var errNoWebAccess = errors.New("web search is not installed in the owner's Pi on this computer (no package " + webPackage + " in ~/.pi/agent/settings.json). The owner installs it in a terminal with: pi install " + webPackage)

// findWebAccess is the folder of the owner's pi-web-access package, which
// Pi loads with -e through the extensions its package.json names.
func findWebAccess() (string, error) {
	base := ownerPiDir()
	for _, src := range ownerPackages(base) {
		dir := packageDir(base, src)
		if dir == "" || filepath.Base(dir) != "pi-web-access" {
			continue
		}
		var pkg struct {
			Pi struct {
				Extensions []string `json:"extensions"`
			} `json:"pi"`
		}
		raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
		if err != nil || json.Unmarshal(raw, &pkg) != nil || len(pkg.Pi.Extensions) == 0 {
			continue
		}
		for _, e := range pkg.Pi.Extensions {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(e))); err != nil {
				return "", errNoWebAccess
			}
		}
		return dir, nil
	}
	return "", errNoWebAccess
}

// ownerPackages are the package sources the owner's Pi settings list.
func ownerPackages(base string) []string {
	raw, err := os.ReadFile(filepath.Join(base, "settings.json"))
	if err != nil {
		return nil
	}
	var st struct {
		Packages []json.RawMessage `json:"packages"`
	}
	if json.Unmarshal(raw, &st) != nil {
		return nil
	}
	var out []string
	for _, p := range st.Packages {
		var src string
		if json.Unmarshal(p, &src) != nil {
			var o struct {
				Source string `json:"source"`
			}
			json.Unmarshal(p, &o)
			src = o.Source
		}
		out = append(out, src)
	}
	return out
}

// extraMissing is, for each extra in the list that needs something from
// the owner's Pi that is not there, a plain line saying what and how to
// install it, in extraOrder.
func extraMissing(extras []string) []string {
	var out []string
	for _, e := range extras {
		var err error
		switch e {
		case "design":
			_, err = findImpeccable()
		case "web":
			_, err = findWebAccess()
		}
		if err != nil {
			out = append(out, err.Error())
		}
	}
	return out
}

// webExtension is the pi-web-access folder to give a member's Pi with -e:
// only when its spec asks for web and the package is installed. Its tools
// switched off in Settings go to --exclude-tools like any other.
func (f *Factory) webExtension(m *Member) string {
	if !f.opt.TeamTools || !contains(extOf(f.def.Workers[m.Name]).Extras, "web") {
		return ""
	}
	dir, err := findWebAccess()
	if err != nil {
		return ""
	}
	return dir
}

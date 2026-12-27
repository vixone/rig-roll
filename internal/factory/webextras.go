package factory

// The extra "web" is pi-web-access (offered.go): its extension folder is given
// to the member's Pi with -e.

import "slices"

// extraMissing is, for each extra in the list that needs a package that is
// not there, a plain line saying what and how to install it, in extraOrder.
func (f *Factory) extraMissing(extras []string) []string {
	var out []string
	for _, e := range extras {
		var err error
		switch e {
		case "design":
			_, err = f.findImpeccable()
		case "web":
			_, err = f.findWebAccess()
		}
		if err != nil {
			out = append(out, f.named(err.Error()))
		}
	}
	return out
}

// webExtension is the pi-web-access folder to give a member's Pi with -e:
// only when its spec asks for web and the package is installed. Its tools
// switched off in Settings go to --exclude-tools like any other.
func (f *Factory) webExtension(m *Member) string {
	if !f.opt.TeamTools || !slices.Contains(extOf(f.def.Workers[m.Name]).extras, "web") {
		return ""
	}
	dir, err := f.findWebAccess()
	if err != nil {
		return ""
	}
	return dir
}

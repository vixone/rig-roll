package update

import (
	"regexp"
	"runtime/debug"
	"strings"
)

// readyMade is set only by scripts/release.sh (-ldflags -X): such a program
// has no source to Rebuild from.
var readyMade string

// pseudoVersion is how Go names a commit that has no tag of its own.
var pseudoVersion = regexp.MustCompile(`\d{14}-[0-9a-f]{12}$`)

// Running is what this program was built from, as Go stamped it.
func Running() Build {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return Build{}
	}
	return buildOf(bi)
}

func buildOf(bi *debug.BuildInfo) Build {
	var b Build
	if v := strings.TrimSuffix(bi.Main.Version, "+dirty"); v != "(devel)" && !pseudoVersion.MatchString(v) {
		b.Tag = v
	}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			b.Revision = s.Value
		case "vcs.modified":
			b.Modified = s.Value == "true"
		case "vcs.time":
			b.Time = s.Value
		}
	}
	return b
}

// Words is the version the owner reads: the tag, or the short commit when
// there is none, and whether the source had uncommitted changes.
func (b Build) Words() string {
	words := b.Tag
	if words == "" {
		words = b.Revision[:min(7, len(b.Revision))]
	}
	if words == "" {
		words = "unknown"
	}
	if b.Modified {
		words += " with uncommitted changes"
	}
	return words
}

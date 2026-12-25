package factory

import (
	"slices"
	"testing"
)

// A file whose name has spaces is named in backticks or as a link.
func TestNamedPathsWithSpaces(t *testing.T) {
	got := namedPaths("See `My Report.md`, [the plan](docs/My%20Plan.md) and [data](<raw data.csv>).")
	for _, want := range []string{"My Report.md", "docs/My Plan.md", "raw data.csv"} {
		if !slices.Contains(got, want) {
			t.Errorf("%q is not among %q", want, got)
		}
	}
}

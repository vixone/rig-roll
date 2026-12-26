package factory

import (
	"os"
	"path/filepath"
	"strings"
)

// testLimit is the -timeout a member's go test gets. go counts the wait for
// a test place too, and a test program cannot move that limit; pitest gives
// the tests go's usual 10 minutes once they have their place. run_checks in
// rigroll-tools.ts knows this value.
const testLimit = "-timeout=1h0m0s"

// testLimitEnv is for a member of a project with test places only: other
// projects keep go's limit.
func (f *Factory) testLimitEnv() []string {
	if _, err := os.Stat(filepath.Join(f.Project, "internal", "pirun", "pitest", "slots.go")); err != nil {
		return nil
	}
	flags := os.Getenv("GOFLAGS")
	if strings.Contains(flags, "-timeout") {
		return nil
	}
	return []string{"GOFLAGS=" + strings.TrimSpace(flags+" "+testLimit)}
}

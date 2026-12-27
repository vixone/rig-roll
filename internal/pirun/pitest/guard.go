package pitest

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

// The guard keeps the run short as tests are added. After a run by copies
// it names every test that took longer than the budget, longest first, and
// a test that took longer than the limit fails the run.
//
// RIGROLL_TEST_BUDGET and RIGROLL_TEST_CAP set the two in seconds; 0
// switches one off. The times are the clock's, so a busy machine makes
// them longer: the limit is far above the budget to leave room for that.
//
// go test shows a package's output with -v or when the package fails, so
// the names over the budget are seen then, and the limit is seen always.
//
// On GitHub the limit does not fail the run (judge), and neither does it in
// the second run of a check rig-roll makes, which names a file in
// RIGROLL_TEST_OVER (internal/factory/flaky.go).
const (
	budgetEnv     = "RIGROLL_TEST_BUDGET"
	capEnv        = "RIGROLL_TEST_CAP"
	summaryEnv    = "GITHUB_STEP_SUMMARY" // the file GitHub shows on a run's page
	overEnv       = "RIGROLL_TEST_OVER"   // overEnv in internal/factory/flaky.go
	budgetSeconds = 3.0
	capSeconds    = 25.0
)

// seconds reads a number of seconds from the environment.
func seconds(env string, without float64) float64 {
	if s, err := strconv.ParseFloat(os.Getenv(env), 64); err == nil && s >= 0 {
		return s
	}
	return without
}

// guard writes the tests of a run that took longer than the budget and
// reports whether none took longer than the limit.
func guard(w io.Writer, ran map[string]float64, budget, limit float64) (ok bool) {
	var slow, over []string
	for name, s := range ran {
		switch {
		case limit > 0 && s > limit:
			over = append(over, name)
		case budget > 0 && s > budget:
			slow = append(slow, name)
		}
	}
	longestFirst := func(names []string) {
		sort.Slice(names, func(i, j int) bool {
			if a, b := ran[names[i]], ran[names[j]]; a != b {
				return a > b
			}
			return names[i] < names[j]
		})
	}
	longestFirst(slow)
	longestFirst(over)
	if len(slow) > 0 {
		fmt.Fprintf(w, "tests over %gs (%s):\n", budget, budgetEnv)
		for _, name := range slow {
			fmt.Fprintf(w, "    %6.1fs %s\n", ran[name], name)
		}
	}
	for _, name := range over {
		fmt.Fprintf(w, "%s took %.1fs: no test may take longer than %gs (%s)\n", name, ran[name], limit, capEnv)
	}
	return len(over) == 0
}

// judge is guard for one run. With a summary file, which GitHub sets, a test
// over the limit is added to it and does not fail the run: its computers are
// shared, and a limit in seconds there fails by luck.
func judge(w io.Writer, ran map[string]float64, budget, limit float64, summary string) (ok bool) {
	if guard(w, ran, budget, limit) {
		return true
	}
	if summary == "" {
		return false
	}
	var over bytes.Buffer
	guard(&over, ran, 0, limit)
	f, err := os.OpenFile(summary, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintf(w, "%s: %v\n", summaryEnv, err)
		return true
	}
	defer f.Close()
	for _, line := range strings.SplitAfter(over.String(), "\n") {
		if line != "" {
			fmt.Fprint(f, "- "+line)
		}
	}
	return true
}

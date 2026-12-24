package pitest

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
)

// The guard keeps the run short as tests are added. After a run by copies
// it names every test that took longer than the budget, longest first, and
// a test that took longer than the limit fails the run.
//
// RIGROLL_TEST_BUDGET and RIGROLL_TEST_CAP set the two in seconds; 0
// switches one off. The times are the clock's, so a busy machine makes
// them longer: the limit is ten times the budget to leave room for that.
//
// go test shows a package's output with -v or when the package fails, so
// the names over the budget are seen then, and the limit is seen always.
const (
	budgetEnv     = "RIGROLL_TEST_BUDGET"
	capEnv        = "RIGROLL_TEST_CAP"
	budgetSeconds = 3.0
	capSeconds    = 30.0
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

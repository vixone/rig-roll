package factory

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A busy computer makes every test slow, so a second run at once meets the
// same load. That run names a file, and the test guard
// (internal/pirun/pitest) writes the tests over the time limit there instead
// of failing on them: a run that then exits clean had nothing else wrong.

// overEnv names that file. overEnv in internal/pirun/pitest/guard.go is the
// same name; a project without that guard ignores it, and nothing changes.
const overEnv = "RIGROLL_TEST_OVER"

// overLine is the guard's line in that file.
var overLine = regexp.MustCompile(`(?m)^- ((?:Test|Fuzz|Example)[\p{L}\p{N}_]*) took ([0-9.]+)s: `)

// runAgain is the second run of a check.
func runAgain(ctx context.Context, dir, command string) commandRun {
	file, err := os.CreateTemp("", "rigroll-over-")
	if err != nil {
		return runCommand(ctx, dir, command) // the limit fails it, as in the first
	}
	file.Close()
	defer os.Remove(file.Name())
	r := runCommand(ctx, dir, command, overEnv+"="+file.Name())
	b, _ := os.ReadFile(file.Name())
	r.slow = map[string]float64{}
	for _, m := range overLine.FindAllSubmatch(b, -1) {
		secs, _ := strconv.ParseFloat(string(m[2]), 64)
		r.slow[string(m[1])] = max(secs, r.slow[string(m[1])])
	}
	return r
}

// slowestFirst are the names in slow, the slowest first.
func slowestFirst(slow map[string]float64) []string {
	return slices.SortedFunc(maps.Keys(slow), func(a, b string) int {
		return cmp.Or(cmp.Compare(slow[b], slow[a]), strings.Compare(a, b))
	})
}

// overList names each test in slow with its seconds.
func overList(slow map[string]float64) string {
	var list []string
	for _, name := range slowestFirst(slow) {
		list = append(list, fmt.Sprintf("%s (%.1fs)", name, slow[name]))
	}
	return strings.Join(list, ", ")
}

// ownNote says why a check whose second run exited clean counts as failed:
// whose work adds or changes the tests that failed by name in the first run,
// or were over the time limit in the second.
func ownNote(check, whose string, failed []string, slow map[string]float64) string {
	if len(failed) == 0 {
		return fmt.Sprintf("%s counts as failed, on time only: in its second run nothing was wrong but the time limit, which %s broke, and %s adds or changes it.", check, overList(slow), whose)
	}
	note := fmt.Sprintf("%s passed on its second run but counts as failed: %s failed the first time, and %s adds or changes it, so it has to pass every time.", check, strings.Join(failed, ", "), whose)
	if len(slow) > 0 {
		note += fmt.Sprintf(" Over the time limit in the second run, and added or changed there too: %s.", overList(slow))
	}
	return note
}

// tellSlow tells the Lead of the tests over the time limit that the work
// under check does not change, and that it has not heard of as slow.
func (f *Factory) tellSlow(slow map[string]float64, commit string, convs []string, file string) {
	news := f.untold("slow ", slowestFirst(slow), commit)
	if len(news) == 0 {
		return
	}
	list := map[string]float64{}
	for _, name := range news {
		list[name] = slow[name]
	}
	f.queueLeadNote("", "note", fmt.Sprintf("rig-roll: these tests took longer than the time limit in rig-roll's check, when it was run again, on commit %s for %s, which does not change them: %s. The time limit alone fails no check. The first run's output is in %s\nIf they are slow on a quiet computer too, have them made faster in a task of their own. You are told of each only once.", short(commit), strings.Join(convs, ", "), overList(list), file), "", false, nil)
}

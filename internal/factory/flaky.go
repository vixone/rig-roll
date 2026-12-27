package factory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/platform"
	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// A check that runs and fails is run once more before its result counts,
// so a test that fails by luck does not send its task back. In that second
// run the test time limit fails no test (slow.go).

// commandRun is one run of the check command.
type commandRun struct {
	ok     bool
	exited bool // it ran and ended with a failure of its own: worth a second run
	code   int
	out    string   // the end of its output
	err    string   // it could not be run to its end
	failed []string // the tests its whole output names as failed
	// slow are the tests a second run found over the time limit, with their
	// seconds (slow.go).
	slow map[string]float64
}

// runCommand runs command once in dir, for at most checkTimeout, with env
// added to rig-roll's environment. ctx stops it earlier.
func runCommand(ctx context.Context, dir, command string, env ...string) commandRun {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = dir
	// The check's test run goes before the Builders' own runs for the
	// machine's test places (internal/pirun/pitest/slots.go).
	cmd.Env = append(append(os.Environ(), firstEnv+"=1"), env...)
	// The check's own children (go test starts many) are stopped with it,
	// and a child that keeps the output open cannot hold the check. A stop
	// is an interrupt first, so that go test removes its work folder, and
	// what has not gone two seconds later is killed.
	platform.Group(cmd)
	cmd.Cancel = func() error { return platform.Interrupt(cmd) }
	cmd.WaitDelay = 2 * time.Second
	var out failLog
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if ctx.Err() != nil {
		platform.Kill(cmd)
	}
	out.scan()
	r := commandRun{out: out.tail.String(), failed: out.failed}
	var exit *exec.ExitError
	switch {
	case err == nil:
		r.ok = true
	case ctx.Err() != nil:
		r.code = -1
		r.err = fmt.Sprintf("%s%s and was stopped.", tookTooLong, checkTimeout)
	case errors.As(err, &exit):
		r.code, r.exited = exit.ExitCode(), true
	default:
		r.code = -1
		r.err = "The check could not be started: " + err.Error()
	}
	return r
}

// failLine is go test's line for a failed test; a subtest counts as its
// parent.
var failLine = regexp.MustCompile(`^\s*--- FAIL: ((?:Test|Fuzz|Example)[\p{L}\p{N}_]*)`)

// failLog keeps the end of a run's output and, from all of it, the failed
// tests' names.
type failLog struct {
	tail   tailBuffer
	line   []byte // the line not ended yet
	failed []string
}

func (l *failLog) Write(p []byte) (int, error) {
	l.tail.Write(p)
	for rest := p; ; {
		part, after, ended := bytes.Cut(rest, []byte("\n"))
		if len(l.line) < 1000 {
			l.line = append(l.line, part...)
		}
		if !ended {
			return len(p), nil
		}
		l.scan()
		rest = after
	}
}

func (l *failLog) scan() {
	if m := failLine.FindSubmatch(l.line); m != nil && !slices.Contains(l.failed, string(m[1])) {
		l.failed = append(l.failed, string(m[1]))
	}
	l.line = l.line[:0]
}

// secondPassed deals with a check whose first run failed and whose second,
// whose result r holds, passed. slow are the tests that second run found over
// the time limit, which failed nothing there. A test that failed or was over
// the limit, and that the work at r.Commit adds or changes, makes the check
// count as failed. The first run's output is kept in every folder of convs,
// their tasks say what happened, and the Lead is told of the others, once
// each. id is the task whose base the work started from. Called without f.mu.
func (f *Factory) secondPassed(r *CheckResult, id string, convs []string, first commandRun, slow map[string]float64) {
	f.mu.Lock()
	base := ""
	if it := f.items[id]; it != nil && it.Run != nil {
		base = it.Run.Base
	}
	f.mu.Unlock()
	name := "check-first-" + short(r.Commit) + ".txt"
	file := filepath.Join(f.convDir(convs[0]), name)
	for _, c := range convs {
		store.WriteFile(filepath.Join(f.convDir(c), name), []byte(fmt.Sprintf("$ %s\n# on %s, the first run, FAILED (exit %d)\n%s", r.Command, r.Commit, first.code, first.out)))
	}
	names := slices.Clone(first.failed)
	for _, t := range slowestFirst(slow) {
		if !slices.Contains(names, t) {
			names = append(names, t)
		}
	}
	var mine []string
	var err error
	if len(names) > 0 {
		mine, err = f.ownTests(base, r.Commit, names)
	}
	if err != nil {
		mine = names // it cannot be seen, so each counts
	}
	// own failed by name in the first run; ownSlow were only too slow.
	var own, lucky []string
	ownSlow, othersSlow := map[string]float64{}, map[string]float64{}
	for _, t := range names {
		s, over := slow[t]
		failed, isMine := slices.Contains(first.failed, t), slices.Contains(mine, t)
		switch {
		case failed && isMine:
			own = append(own, t)
		case failed:
			lucky = append(lucky, t)
		}
		switch {
		case over && !isMine:
			othersSlow[t] = s
		case over && !failed:
			ownSlow[t] = s
		}
	}
	whose := "this branch"
	if len(convs) > 1 {
		whose = "one of the branches checked together"
	}
	switch {
	case err != nil:
		r.Note = fmt.Sprintf("rig-roll's check passed on its second run but counts as failed: rig-roll could not see whether %s changes these tests: %s (%s).", whose, strings.Join(names, ", "), strings.TrimSuffix(err.Error(), "."))
		if len(slow) > 0 {
			r.Note += " Over the time limit in the second run: " + overList(slow) + "."
		}
	case len(own)+len(ownSlow) > 0:
		r.Note = ownNote("rig-roll's check", whose, own, ownSlow)
		if len(othersSlow) > 0 {
			r.Note += " Also over the time limit, in tests that are not changed there: " + overList(othersSlow) + "."
		}
		if len(lucky) > 0 {
			r.Note += " Also failed the first time, by luck: " + strings.Join(lucky, ", ") + "."
		}
	default:
		if len(slow) > 0 {
			r.Note = "rig-roll's check failed on its first run. In its second run the time limit was the only thing wrong, so it passed. Over the time limit: " + overList(slow) + "."
		} else {
			r.Note = "rig-roll's check failed on its first run and passed on its second, so it passed."
		}
		if len(lucky) > 0 {
			r.Note += " Failed the first time: " + strings.Join(lucky, ", ") + "."
		} else if len(slow) == 0 {
			r.Note += " The first run's output names no test."
		}
	}
	r.Note += " The first run's output is in " + file
	if len(own)+len(ownSlow) > 0 {
		r.OK, r.Code = false, first.code
		r.Own, r.Slow = append(slices.Clone(own), slowestFirst(ownSlow)...), ownSlow
		if len(own) > 0 {
			r.Output = first.out
		}
		r.Output += "\n" + r.Note
	}
	f.mu.Lock()
	for _, c := range convs {
		if it := f.items[c]; it != nil {
			it.tell(r.Note)
			f.saveItem(it)
		}
	}
	f.mu.Unlock()
	f.changed()
	f.tellLucky(lucky, r.Commit, convs, file)
	f.tellSlow(othersSlow, r.Commit, convs, file)
}

// tellLucky tells the Lead of the tests that failed by luck and it has not
// heard of.
func (f *Factory) tellLucky(names []string, commit string, convs []string, file string) {
	if news := f.untold("", names, commit); len(news) > 0 {
		f.queueLeadNote("", "note", fmt.Sprintf("rig-roll: these tests failed in rig-roll's check and passed when it was run again, on commit %s for %s, which does not change them: %s. The first run's output is in %s\nHave them fixed in a task of their own. You are told of each only once.", short(commit), strings.Join(convs, ", "), strings.Join(news, ", "), file), "", false, nil)
	}
}

// untold keeps the names the Lead has not been told of as kind, and marks
// them told. A test counts as new again when its source changed.
func (f *Factory) untold(kind string, names []string, commit string) []string {
	if len(names) == 0 {
		return nil
	}
	// Where each is, for its source; without it the name alone counts.
	source := map[string]string{}
	files, _ := worktree.FilesWith(f.Project, commit, `^func (`+strings.Join(names, "|")+`)\(`, "*_test.go")
	for _, p := range files {
		found, _ := testFuncs(f.Project, commit, p, names)
		for name, src := range found {
			source[name] += src
		}
	}
	var news []string
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, name := range names {
		key := kind + fmt.Sprintf("%s@%x", name, sha256.Sum256([]byte(source[name])))[:len(name)+13]
		if f.st.FlakyTold[key] {
			continue
		}
		if f.st.FlakyTold == nil {
			f.st.FlakyTold = map[string]bool{}
		}
		f.st.FlakyTold[key] = true
		news = append(news, name)
	}
	return news
}

// ownTests are the names among failed whose test function the work at commit
// adds or changes since it left base. A function moved between files of one
// folder is not changed.
func (f *Factory) ownTests(base, commit string, failed []string) ([]string, error) {
	from, err := worktree.MergeBase(f.Project, base, commit)
	if err != nil {
		return nil, err
	}
	files, err := worktree.Numstat(f.Project, from, commit)
	if err != nil {
		return nil, err
	}
	was := map[string]bool{}       // folder and source
	after := map[string][]string{} // name: folder and source
	for _, c := range files {
		if !strings.HasSuffix(c.Path, "_test.go") {
			continue
		}
		dir := path.Dir(c.Path) + "\x00"
		old, err := testFuncs(f.Project, from, c.Path, failed)
		if err != nil {
			return nil, err
		}
		for _, src := range old {
			was[dir+src] = true
		}
		cur, err := testFuncs(f.Project, commit, c.Path, failed)
		if err != nil {
			return nil, err
		}
		for name, src := range cur {
			after[name] = append(after[name], dir+src)
		}
	}
	var own []string
	for _, name := range failed {
		if slices.ContainsFunc(after[name], func(s string) bool { return !was[s] }) {
			own = append(own, name)
		}
	}
	return own, nil
}

// testFuncs is the source of the functions named in names that the file at
// path holds in rev; nothing when rev has no such file.
func testFuncs(project, rev, path string, names []string) (map[string]string, error) {
	id, _, ok := worktree.FileAt(project, rev, path)
	if !ok {
		return nil, nil
	}
	src, err := worktree.Blob(project, id)
	if err != nil {
		return nil, err
	}
	set := token.NewFileSet()
	// A file that does not parse gives the part that does.
	file, _ := parser.ParseFile(set, path, src, parser.SkipObjectResolution)
	out := map[string]string{}
	for _, d := range file.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && slices.Contains(names, fn.Name.Name) {
			out[fn.Name.Name] = string(src[set.Position(fn.Pos()).Offset:set.Position(fn.End()).Offset])
		}
	}
	return out, nil
}

// ownersOf finds, after a shared check that counts as failed although its
// second run passed, whose tests did that: for each such task, the failed
// result it keeps. Without it that task would be checked alone, where the
// test may pass by luck and its worker would never hear of it. byBranch maps
// c's branches to their tasks. Called without f.mu.
func (f *Factory) ownersOf(r *CheckResult, c *worktree.Candidate, base string, byBranch map[string]string) map[string]*CheckResult {
	if r == nil || c == nil || len(r.Own) == 0 {
		return nil
	}
	out := map[string]*CheckResult{}
	for _, s := range c.Steps {
		id := byBranch[s.Branch]
		own, err := f.ownTests(base, s.Head, r.Own)
		if err != nil || len(own) == 0 {
			continue
		}
		mine := *r
		mine.Commit, mine.Own, mine.Slow = s.Head, own, map[string]float64{}
		var failed []string
		for _, t := range own {
			if secs, ok := r.Slow[t]; ok {
				mine.Slow[t] = secs
			} else {
				failed = append(failed, t)
			}
		}
		mine.Note = ownNote("rig-roll's shared check", "this branch ("+id+")", failed, mine.Slow) + " The first run's output is in " + filepath.Join(f.convDir(id), "check-first-"+short(r.Commit)+".txt")
		mine.Output = strings.Replace(r.Output, r.Note, mine.Note, 1)
		out[id] = &mine
	}
	return out
}

// carryOwnFailure keeps the failed result of a test its branch adds or changes
// after rig-roll itself merged the base cleanly into the branch, whose head was
// before: the team has done nothing about it, and a new check may pass by
// luck. Any other new commit, a resolved conflict too, is checked. Call with
// f.mu held.
func (f *Factory) carryOwnFailure(it *Item, before string) {
	c := it.Check
	if c == nil || len(c.Own) == 0 || c.Commit != before && c.Stands != before {
		return
	}
	head, err := worktree.Head(f.Project, it.Branch)
	if err != nil {
		return
	}
	if it.Run.Solo == before {
		it.Run.Solo = head // still on its own, not in a shared check
	}
	kept := *c
	kept.Stands, it.Check = head, &kept
}

// flakyBack tells the worker who gets a task back why the check counted as
// failed although its second run passed. Call with f.mu held.
func (f *Factory) flakyBack(it *Item, s *ofs.Stage) string {
	m, c := f.member(s.Worker), it.Check
	if m == nil || m.Kind != "implement" || c == nil || len(c.Own) == 0 {
		return ""
	}
	return "## rig-roll's check failed on this task\n\n" + c.Note + "\n\n"
}

// checkNoteMark begins the words that tell a Reviewer in the middle of its
// turn that the check passed on its second run.
const checkNoteMark = "rig-roll: a note on its check, nothing to answer."

// criteriaNoteMark begins the new criteria given in the middle of a turn
// (criteria.go).
const criteriaNoteMark = "rig-roll: what counts as done changed, nothing to answer."

// isCheckNote says whether a message the model was given is the check note
// or the criteria note: neither is a side message, and neither takes
// anything from the hand-over.
func isCheckNote(content []byte) bool {
	return bytes.Contains(content, []byte(checkNoteMark)) || bytes.Contains(content, []byte(criteriaNoteMark))
}

// tellNote steers the note into m's turn while it is in a tool call, so that
// it is read before the verdict is written and cannot take its place. It
// waits for such a call until the turn is over.
func (m *Member) tellNote(note string, over <-chan struct{}) {
	for !m.steerInCall(checkNoteMark + " " + note + " Go on with your review.") {
		select {
		case <-over:
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// steerInCall steers msg into m's turn if it is in a tool call now, and says
// whether it was sent.
func (m *Member) steerInCall(msg string) bool {
	m.mu.Lock()
	p := m.proc
	ready := p != nil && len(m.calls) > 0 && m.midAsked == "" && !m.noting && !m.aside
	m.mu.Unlock()
	if ready {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// A refusal means the turn ended first.
		p.Call(ctx, map[string]any{"type": "steer", "message": msg})
	}
	return ready
}

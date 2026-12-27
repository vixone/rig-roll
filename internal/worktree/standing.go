package worktree

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// TaskMerge is a task's merge commit.
type TaskMerge struct{ Task, Commit string }

// Standing are the lines of one file that merged tasks added or changed and
// that are still there.
type Standing struct {
	File  string `json:"file"`
	Spans []Span `json:"spans"`
	Lines int    `json:"lines"`
}

// Span is the lines From to To, one-based and both included, that Task wrote.
type Span struct {
	From int    `json:"from"`
	To   int    `json:"to"`
	Task string `json:"task"`
}

// StandingLines blames project's HEAD: for each file the merges changed, the
// lines that are still theirs, the file with the most first. Binary,
// generated, vendored, recorded and lock files are left out. missing are the
// tasks whose commit is no merge that can be read.
func StandingLines(project string, merges []TaskMerge) (head string, files []Standing, missing []string, err error) {
	out, err := git(project, "rev-parse", "HEAD")
	if err != nil {
		return "", nil, nil, err
	}
	head = trim(out)
	by := map[string]string{} // commit -> the first task that brought it
	changed := map[string]bool{}
	for _, m := range merges {
		full, e1 := git(project, "rev-parse", "--verify", m.Commit+"^{commit}")
		commits, e2 := git(project, "rev-list", m.Commit+"^1.."+m.Commit+"^2")
		if e1 != nil || e2 != nil {
			missing = append(missing, m.Task)
			continue
		}
		for _, c := range append(strings.Fields(commits), trim(full)) {
			if by[c] == "" {
				by[c] = m.Task
			}
		}
		its, err := nameStatus(project, m.Commit+"^1", m.Commit)
		if err != nil {
			return "", nil, nil, err
		}
		since, err := nameStatus(project, m.Commit, head)
		if err != nil {
			return "", nil, nil, err
		}
		for _, name := range its {
			if to, moved := since[name]; moved {
				name = to
			}
			if name != "" && !leftOut(name) {
				changed[name] = true
			}
		}
	}
	for name := range changed {
		if name == "" {
			continue
		}
		f, err := blame(project, head, name, by)
		if err != nil {
			return "", nil, nil, err
		}
		if f.Lines > 0 {
			files = append(files, f)
		}
	}
	slices.SortFunc(files, func(a, b Standing) int {
		return cmp.Or(b.Lines-a.Lines, strings.Compare(a.File, b.File))
	})
	return head, files, missing, nil
}

// nameStatus says, per file that differs between two commits, its name in the
// second one, "" when it is gone there. A file only the second has is under
// its own name.
func nameStatus(project, from, to string) (map[string]string, error) {
	out, err := git(project, "diff", "--name-status", "-z", "-M", "--ignore-submodules=all", from, to, "--")
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	p := strings.Split(out, "\x00")
	for i := 0; i+1 < len(p); i += 2 {
		switch p[i][0] {
		case 'R', 'C':
			if i+2 >= len(p) {
				break
			}
			if p[i][0] == 'R' {
				names[p[i+1]] = p[i+2]
			}
			i++
		case 'D':
			names[p[i+1]] = ""
		default:
			names[p[i+1]] = p[i+1]
		}
	}
	return names, nil
}

var (
	generated = regexp.MustCompile(`Code generated .*DO NOT EDIT|@generated`)
	blameLine = regexp.MustCompile(`^([0-9a-f]{40,64}) \d+ (\d+)`)
)

// leftOut says whether a file is not anyone's to clean, by its name.
func leftOut(name string) bool {
	for _, dir := range strings.Split(path.Dir(name), "/") {
		switch dir {
		case "vendor", "node_modules", "third_party", "testdata", ".rig-roll":
			return true
		}
	}
	switch base := path.Base(name); base {
	case "go.sum", "package-lock.json", "npm-shrinkwrap.json", "pnpm-lock.yaml":
		return true
	default:
		for _, end := range []string{".lock", ".min.js", ".min.css", ".snap", ".golden"} {
			if strings.HasSuffix(base, end) {
				return true
			}
		}
	}
	return false
}

// blame is the lines of one file at head that the commits in by wrote.
func blame(project, head, name string, by map[string]string) (Standing, error) {
	f := Standing{File: name}
	out, err := git(project, "blame", "--porcelain", head, "--", name)
	if err != nil {
		return f, err
	}
	task, n := "", 0
	for _, l := range strings.Split(out, "\n") {
		text, content := strings.CutPrefix(l, "\t")
		if !content {
			if m := blameLine.FindStringSubmatch(l); m != nil {
				task = by[m[1]]
				n, _ = strconv.Atoi(m[2])
			}
			continue
		}
		if strings.ContainsRune(text, 0) || n <= 5 && generated.MatchString(text) {
			return Standing{File: name}, nil
		}
		if task == "" {
			continue
		}
		f.Lines++
		if last := len(f.Spans) - 1; last >= 0 && f.Spans[last].To == n-1 && f.Spans[last].Task == task {
			f.Spans[last].To = n
		} else {
			f.Spans = append(f.Spans, Span{From: n, To: n, Task: task})
		}
	}
	return f, nil
}

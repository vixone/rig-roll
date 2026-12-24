package pitest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// A copy holds its place for one batch of tests: about batchSeconds of
// them by the times of the last run, and never more than batchMost. A
// test without a time counts as newSeconds.
const (
	batchSeconds = 3.0
	batchMost    = 40
	newSeconds   = 1.0
)

// batches puts the tests in the order they are run and cuts the line into
// batches. Tests without a time come first, then the longest: the long
// ones start while every worker still has work, so the run does not end
// on one copy with a long test.
func batches(names []string, secs map[string]float64) [][]string {
	order := append([]string(nil), names...)
	sort.SliceStable(order, func(i, j int) bool {
		a, aok := secs[order[i]]
		b, bok := secs[order[j]]
		if aok != bok {
			return !aok
		}
		return a > b
	})
	var (
		out [][]string
		cur []string
		sum float64
	)
	for _, name := range order {
		s, ok := secs[name]
		if !ok {
			s = newSeconds
		}
		if len(cur) > 0 && (sum+s > batchSeconds || len(cur) == batchMost) {
			out, cur, sum = append(out, cur), nil, 0
		}
		cur, sum = append(cur, name), sum+s
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// timesFile is where a package's test times are kept between runs: in
// the user's cache folder, one file per package folder of the module, so
// every checkout of rig-roll on the machine reads the same times. It is ""
// when there is no such place; the tests then run in the order listed.
func timesFile() string {
	cache, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	dir, err := os.Getwd() // go test starts a test program in its package's folder
	if err != nil {
		return ""
	}
	key := filepath.Base(dir)
	for root := dir; ; root = filepath.Dir(root) {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			if rel, err := filepath.Rel(root, dir); err == nil && rel != "." {
				key = strings.ReplaceAll(filepath.ToSlash(rel), "/", "-")
			}
			break
		}
		if root == filepath.Dir(root) {
			break
		}
	}
	return filepath.Join(cache, "rigroll", "test-times", key+".json")
}

func loadTimes(file string) map[string]float64 {
	secs := map[string]float64{}
	if b, err := os.ReadFile(file); err == nil {
		json.Unmarshal(b, &secs)
	}
	return secs
}

// saveTimes adds this run's times to the file. Two runs that save at once
// each write a whole file, and the later one stands.
func saveTimes(file string, ran map[string]float64) {
	if file == "" || len(ran) == 0 {
		return
	}
	secs := loadTimes(file)
	for name, s := range ran {
		secs[name] = s
	}
	b, err := json.MarshalIndent(secs, "", " ")
	if err != nil || os.MkdirAll(filepath.Dir(file), 0o755) != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "times-")
	if err != nil {
		return
	}
	_, err = tmp.Write(b)
	if tmp.Close() != nil || err != nil || os.Rename(tmp.Name(), file) != nil {
		os.Remove(tmp.Name())
	}
}

// framing is what the testing package puts in front of its own lines
// ("=== RUN", "--- PASS") with -test.v=test2json, so that no line a test
// prints is taken for one of them. It also puts errBegin and errEnd around
// what t.Error logs, and escape in front of any of the four in a logged
// line.
const (
	framing  = 0x16
	errBegin = 0x0f
	errEnd   = 0x0e
	escape   = 0x1b
)

// plain takes testing's marks out of a copy's lines.
func plain(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case errBegin, errEnd:
			continue
		case escape:
			if i+1 < len(b) && bytes.IndexByte([]byte{framing, errBegin, errEnd, escape}, b[i+1]) >= 0 {
				i++
			}
		}
		out = append(out, b[i])
	}
	return out
}

// part is a piece of a copy's output: one test, from its "=== RUN" line to
// its "--- PASS" line, or what stands between two tests.
type part struct {
	test    string // "" between tests
	verdict string // PASS, FAIL or SKIP; "" for a test that did not end
	secs    float64
	lines   []line
}

type line struct {
	own  bool   // one of the testing package's own lines
	text []byte // without the framing mark
}

var endOfTest = regexp.MustCompile(`^--- (PASS|FAIL|SKIP): (\S+) \((\d+\.\d+)s\)\s*$`)

// parse reads what a copy printed with -test.v. The copies run their tests
// one after another, so a test's lines stand together.
func parse(out []byte) []part {
	var (
		parts []part
		cur   part
	)
	flush := func() {
		if cur.test != "" || len(cur.lines) > 0 {
			parts = append(parts, cur)
		}
		cur = part{}
	}
	// With -v alone the lines have no mark, and one is known by its start.
	marked := bytes.IndexByte(out, framing) >= 0
	for _, l := range bytes.SplitAfter(out, []byte("\n")) {
		if len(l) == 0 {
			continue
		}
		own := false
		if i := bytes.IndexByte(l, framing); i >= 0 && (i == 0 || l[i-1] != escape) {
			if i > 0 {
				// A test left its last line without an end.
				cur.lines = append(cur.lines, line{false, append(l[:i:i], '\n')})
			}
			l, own = l[i+1:], true
		} else if !marked && (bytes.HasPrefix(l, []byte("=== ")) || bytes.HasPrefix(l, []byte("--- "))) {
			own = true
		}
		if own {
			if name, ok := bytes.CutPrefix(l, []byte("=== RUN   ")); ok && !bytes.Contains(name, []byte("/")) {
				flush()
				cur.test = string(bytes.TrimSpace(name))
			} else if m := endOfTest.FindSubmatch(l); m != nil && cur.test != "" && string(m[2]) == cur.test {
				cur.verdict = string(m[1])
				cur.secs, _ = strconv.ParseFloat(string(m[3]), 64)
				cur.lines = append(cur.lines, line{true, l})
				flush()
				continue
			}
		}
		cur.lines = append(cur.lines, line{own, l})
	}
	flush()
	return parts
}

// quiet is what a run without -v shows of a copy's output, as go test
// does: a failed test with all it logged, and of a test that passed only
// what it wrote past the testing package. A test that did not end (a
// panic, a time limit) is shown whole, under its name.
func quiet(parts []part) []byte {
	var b bytes.Buffer
	for _, p := range parts {
		switch {
		case p.test == "":
			for _, l := range p.lines {
				// "=== NAME" with no name: what follows is no test's.
				if !l.own || !bytes.HasPrefix(l.text, []byte("=== ")) {
					b.Write(l.text)
				}
			}
		case p.verdict == "":
			for _, l := range p.lines {
				b.Write(l.text)
			}
		case p.verdict == "FAIL":
			last := len(p.lines) - 1
			b.Write(p.lines[last].text)
			for _, l := range p.lines[:last] {
				if l.own && !bytes.HasPrefix(l.text, []byte("--- FAIL")) {
					continue
				}
				b.Write(l.text)
			}
		default:
			for _, l := range p.lines {
				if !l.own && !bytes.HasPrefix(l.text, []byte("    ")) {
					b.Write(l.text)
				}
			}
		}
	}
	return plain(b.Bytes())
}

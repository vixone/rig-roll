package factory

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"rigroll/internal/store"
)

// The logs under .rig-roll/logs/, one file per month (UTC), so an old month
// can be read or removed as one file (task-architecture design §3.4, I19):
//
//	logs/moves-2026-12.jsonl                   every move of a task
//	logs/agents/builder.events-2026-12.jsonl   the page's events of a role
//	logs/agents/builder-1-2026-12.jsonl        a copy's raw Pi output
//	logs/agents/builder-1-2026-12.stderr.log   and what it wrote on stderr
//
// A file the upgrade could not put there because the month had one already
// gets a number: builder-1-2026-12.2.jsonl.

const monthLayout = "2006-01"

var (
	monthRE    = regexp.MustCompile(`^\d{4}-\d{2}$`)
	monthLogRE = regexp.MustCompile(`-\d{4}-\d{2}(\.\d+)?(\.jsonl|\.stderr\.log)$`)
)

// monthOf is the month of a saved time; of now when it has none.
func monthOf(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		t = time.Now()
	}
	return t.UTC().Format(monthLayout)
}

func agentLogs(dir string) string { return filepath.Join(dir, "logs", "agents") }

// movesPath is the moves log of the month of at.
func (f *Factory) movesPath(at string) string { return movesFile(f.dir, monthOf(at)) }

func movesFile(dir, month string) string {
	return filepath.Join(dir, "logs", "moves-"+month+".jsonl")
}

func eventsName(role, month string) string { return role + ".events-" + month + ".jsonl" }

// monthFiles are the files <prefix><month>[.n]<ext> in dir, oldest first.
func monthFiles(dir, prefix, ext string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	type file struct {
		path, month string
		n           int
	}
	var files []file
	for _, e := range entries {
		mid, ok := strings.CutPrefix(e.Name(), prefix)
		if mid, ok = cutSuffix(mid, ext, ok); !ok {
			continue
		}
		month, num, _ := strings.Cut(mid, ".")
		n, err := strconv.Atoi(num)
		if !monthRE.MatchString(month) || num != "" && err != nil {
			continue
		}
		files = append(files, file{filepath.Join(dir, e.Name()), month, n})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].month != files[j].month {
			return files[i].month < files[j].month
		}
		return files[i].n < files[j].n
	})
	var out []string
	for _, x := range files {
		out = append(out, x.path)
	}
	return out, nil
}

func cutSuffix(s, ext string, ok bool) (string, bool) {
	if !ok {
		return s, false
	}
	return strings.CutSuffix(s, ext)
}

// tailEvents are the last n events of a role, oldest first, from as many
// months as that takes.
func tailEvents(dir, role string, n int) [][]byte {
	files, _ := monthFiles(dir, role+".events-", ".jsonl")
	var out [][]byte
	for i := len(files) - 1; i >= 0 && len(out) < n; i-- {
		lines, _ := store.Tail(files[i], n-len(out))
		out = append(lines, out...)
	}
	return out
}

// logSeat is the role or copy an agents' log belongs to: builder-1 for
// builder-1-2026-12.jsonl, builder for builder.events-2026-12.jsonl.
func logSeat(file string) string {
	base, _, _ := strings.Cut(file, ".")
	if i := len(base) - len("-"+monthLayout); i > 0 && base[i] == '-' && monthRE.MatchString(base[i+1:]) {
		return base[:i]
	}
	return base
}

// monthFile is a log that goes on in a new file when the month changes.
type monthFile struct {
	dir, name, ext string // <dir>/<name>-<month><ext>
	now            func() time.Time

	mu     sync.Mutex
	month  string
	f      *os.File
	closed bool
}

func openMonthFile(dir, name, ext string) (*monthFile, error) {
	w := &monthFile{dir: dir, name: name, ext: ext, now: time.Now}
	if err := w.turn(); err != nil {
		return nil, err
	}
	return w, nil
}

// turn opens the file of the month it is now.
func (w *monthFile) turn() error {
	month := w.now().UTC().Format(monthLayout)
	if w.f != nil && month == w.month {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(w.dir, w.name+"-"+month+w.ext), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if w.f != nil {
		w.f.Close()
	}
	w.f, w.month = f, month
	return nil
}

// Write appends one whole record.
func (w *monthFile) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, os.ErrClosed
	}
	w.turn() // a new file that cannot be opened: the record goes to the old one
	return w.f.Write(b)
}

func (w *monthFile) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	return w.f.Close()
}

// splitMoves puts the lines of the one moves.log of format 1 into their
// months and then removes it. A line that is in its month already, from a
// run a crash cut short, is not written twice.
func (u *upgrade) splitMoves() error {
	old := filepath.Join(u.dir, "moves.log")
	b, err := os.ReadFile(old)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	fi, err := os.Stat(old)
	if err != nil {
		return err
	}
	lines := map[string][]string{}
	var months []string
	month := ""
	for _, line := range bytes.Split(b, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var l MoveLine
		if json.Unmarshal(line, &l) == nil {
			if t, err := time.Parse(time.RFC3339, l.At); err == nil {
				month = t.UTC().Format(monthLayout)
			}
		}
		// A line with no time, such as one a crash cut, stays with the one
		// before it.
		if month == "" {
			month = fi.ModTime().UTC().Format(monthLayout)
		}
		if lines[month] == nil {
			months = append(months, month)
		}
		lines[month] = append(lines[month], string(line))
	}
	for _, m := range months {
		p := movesFile(u.dir, m)
		have, err := os.ReadFile(p)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		there := map[string]int{}
		for _, line := range strings.Split(string(have), "\n") {
			there[line]++
		}
		var out bytes.Buffer
		out.Write(have)
		if len(have) > 0 && have[len(have)-1] != '\n' {
			out.WriteByte('\n')
		}
		added := false
		for _, line := range lines[m] {
			if there[line] > 0 {
				there[line]--
				continue
			}
			out.WriteString(line + "\n")
			added = true
		}
		if !added {
			continue
		}
		u.next("logs/" + filepath.Base(p))
		if err := store.WriteFile(p, out.Bytes()); err != nil {
			return err
		}
	}
	u.next("moves.log")
	return os.Remove(old)
}

// oldLogName cuts the name of an agents' log of format 1 where its month
// goes: helper.events.jsonl into "helper.events-" and ".jsonl".
func oldLogName(file string) (prefix, ext string, ok bool) {
	for _, x := range []string{".events.jsonl", ".stderr.log", ".jsonl"} {
		if n, ok := strings.CutSuffix(file, x); ok {
			if x == ".events.jsonl" {
				return n + ".events-", ".jsonl", true
			}
			return n + "-", x, true
		}
	}
	return "", "", false
}

// freeMonthName is where in dir a log of format 1, last written at at, goes:
// into its month, with a number when that name is there or in taken.
func freeMonthName(dir, file string, at time.Time, taken map[string]bool) (string, error) {
	prefix, ext, _ := oldLogName(file)
	base := filepath.Join(dir, prefix+at.UTC().Format(monthLayout))
	p := base + ext
	for n := 2; ; n++ {
		_, err := os.Lstat(p)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err != nil && !taken[p] {
			return p, nil
		}
		p = base + "." + strconv.Itoa(n) + ext
	}
}

// hasMonth says whether an agents' log has its month in its name.
func hasMonth(file string) bool { return monthLogRE.MatchString(file) }

// moveAgentLogs moves the logs of format 1 from agents/ to logs/agents/,
// each whole into the month it was last written in: they are large, and a
// rename copies nothing. A file already there is never written over.
func (u *upgrade) moveAgentLogs() error {
	from, to := filepath.Join(u.dir, "agents"), agentLogs(u.dir)
	entries, err := os.ReadDir(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if _, _, ok := oldLogName(e.Name()); !ok || e.IsDir() {
			continue // not a log of rig-roll's
		}
		fi, err := e.Info()
		if err != nil {
			return err
		}
		p, err := freeMonthName(to, e.Name(), fi.ModTime(), nil)
		if err != nil {
			return err
		}
		u.next("agents/" + e.Name())
		if err := os.Rename(filepath.Join(from, e.Name()), p); err != nil {
			return err
		}
	}
	os.Remove(from) // stays when something else is in it
	return nil
}

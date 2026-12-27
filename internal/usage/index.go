// Package usage reads the session files Pi keeps for a team: what each
// request cost and carried. Each file is read once into a small summary in
// memory and again only when it changed. Only the summary of a file that is
// to be deleted is stored (removed.go).
package usage

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// tokens is what one request sent, got back and cost, as Pi writes it.
type tokens struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cacheRead"`
	CacheWrite int `json:"cacheWrite"`
	Cost       struct {
		Total float64 `json:"total"`
	} `json:"cost"`
}

// Context is the size of what was sent.
func (t tokens) context() int { return t.Input + t.CacheRead + t.CacheWrite }

// Spend is one request, or another line that cost something.
type Spend struct {
	At        time.Time
	Cost      float64
	Context   int // tokens sent
	CacheRead int // of them, read from the cache
	Request   bool
}

// Result is one tool result.
type Result struct {
	At     time.Time
	Tool   string
	Failed bool
}

// Read is one call of the read tool on a Markdown file: how a skill is used.
type Read struct {
	At   time.Time
	Path string
}

// Session is the summary of one session file.
type Session struct {
	ID          string
	First, Last time.Time // of the lines that cost something
	Context     int       // of the last request
	Peak        int
	Requests    int
	Cost        float64
	Spends      []Spend // in the order of the file
	Results     []Result
	Reads       []Read
	// SkillsCounted says Reads was filled; the stored summary of a file
	// removed by an older rig-roll lacks it.
	SkillsCounted bool
}

// Index holds the summaries of a folder of session files.
type Index struct {
	Dir string
	// Removed is the folder with the summaries of the session files that
	// were deleted (removed.go).
	Removed string

	mu       sync.Mutex
	files    map[string]*file // by file name
	reading  chan struct{}    // open while a round of reading runs
	read     int
	total    int
	convs    map[string]*parsed // conversations opened lately (conv.go)
	convSeen []string
}

type file struct {
	size    int64
	changed time.Time
	sum     *Session
}

// parallel is how many files are read at once.
const parallel = 4

// Sessions gives the summary of every file read so far, waiting up to wait
// for the files that are new or changed. read and total say how far the
// reading is; they are equal when nothing is left.
func (x *Index) Sessions(wait time.Duration) (all []*Session, read, total int) {
	x.mu.Lock()
	if x.reading == nil {
		x.start()
	}
	done := x.reading
	x.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(wait):
		}
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, f := range x.files {
		if f.sum != nil {
			all = append(all, f.sum)
		}
	}
	slices.SortFunc(all, func(a, b *Session) int { return strings.Compare(a.ID, b.ID) })
	return all, x.read, x.total
}

// start looks for new and changed files and reads them in the background.
// Call with x.mu held and no reading under way.
func (x *Index) start() {
	if x.files == nil {
		x.files = map[string]*file{}
	}
	here := map[string]bool{}
	var todo []string
	look := func(name string, e os.DirEntry) {
		if e.IsDir() || sessionID(name) == "" || here[name] {
			return
		}
		info, err := e.Info()
		if err != nil {
			return
		}
		here[name] = true
		if f := x.files[name]; f != nil && f.size == info.Size() && f.changed.Equal(info.ModTime()) {
			return
		}
		todo = append(todo, name)
	}
	// The files first: one that is deleted meanwhile has its summary by
	// then, and one whose file is still there counts once.
	entries, _ := os.ReadDir(x.Dir)
	for _, e := range entries {
		look(e.Name(), e)
	}
	for _, e := range x.removed() {
		look(sessionOf(e.Name()), e)
	}
	for n := range x.files {
		if !here[n] {
			delete(x.files, n)
		}
	}
	x.total = len(here)
	x.read = x.total - len(todo)
	if len(todo) == 0 {
		return
	}
	done := make(chan struct{})
	x.reading = done
	jobs := make(chan string, len(todo))
	for _, n := range todo {
		jobs <- n
	}
	close(jobs)
	var wg sync.WaitGroup
	for range parallel {
		wg.Go(func() {
			for n := range jobs {
				f := summarise(filepath.Join(x.Dir, n))
				if f == nil {
					f = x.readRemoved(n)
				}
				x.mu.Lock()
				if f != nil {
					x.files[n] = f
				}
				x.read++
				x.mu.Unlock()
			}
		})
	}
	go func() {
		wg.Wait()
		x.mu.Lock()
		x.reading = nil
		x.mu.Unlock()
		close(done)
	}()
}

// sessionID is the session a file is of: <time>_<id>.jsonl. Empty for any
// other name.
func sessionID(name string) string {
	rest, ok := strings.CutSuffix(name, ".jsonl")
	if !ok {
		return ""
	}
	_, id, _ := strings.Cut(rest, "_")
	return id
}

// line is the part of a session file's line the summary needs.
type line struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Usage     *tokens   `json:"usage"` // of a usage line and of a compaction
	Message   *struct {
		Role     string  `json:"role"`
		Usage    *tokens `json:"usage"`
		ToolName string  `json:"toolName"`
		IsError  bool    `json:"isError"`
		// Content is a list of blocks, or a user's plain text.
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func summarise(path string) *file {
	// The size is taken before the read: what is added meanwhile makes the
	// file look changed, and it is read again.
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	s := &Session{ID: sessionID(filepath.Base(path)), SkillsCounted: true}
	err = eachLine(path, func(b []byte) {
		var l line
		if json.Unmarshal(b, &l) != nil || l.Timestamp.IsZero() {
			return
		}
		u := l.Usage
		if m := l.Message; m != nil {
			u = nil
			switch m.Role {
			case "assistant":
				u = m.Usage
				s.Reads = append(s.Reads, reads(l.Timestamp, m.Content)...)
			case "toolResult":
				s.Results = append(s.Results, Result{l.Timestamp, m.ToolName, m.IsError})
			}
		}
		if u == nil {
			return
		}
		n := u.context()
		request := l.Message != nil && n > 0
		s.Spends = append(s.Spends, Spend{l.Timestamp, u.Cost.Total, n, u.CacheRead, request})
		s.Cost += u.Cost.Total
		if request {
			s.Requests++
			s.Context = n
			s.Peak = max(s.Peak, n)
		}
		if s.First.IsZero() {
			s.First = l.Timestamp
		}
		s.Last = l.Timestamp
	})
	if err != nil {
		return nil
	}
	return &file{size: info.Size(), changed: info.ModTime(), sum: s}
}

// reads are the calls in an assistant's content that read a Markdown file.
func reads(at time.Time, content json.RawMessage) (out []Read) {
	var blocks []struct {
		Type      string         `json:"type"`
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return nil
	}
	for _, b := range blocks {
		if p, _ := b.Arguments["path"].(string); b.Type == "toolCall" && b.Name == "read" && strings.HasSuffix(p, ".md") {
			out = append(out, Read{at, p})
		}
	}
	return out
}

// eachLine calls do for every full line of a file. A last line without its
// end is still being written, and is left for the next read.
func eachLine(path string, do func([]byte)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<16)
	for {
		b, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		do(b)
	}
}

// Package usage reads the session files Pi keeps for a team: what each
// request cost and carried. Nothing is stored on disk. Each file is read
// once into a small summary in memory and again only when it changed.
package usage

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Tokens is what one request sent, got back and cost, as Pi writes it.
type Tokens struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cacheRead"`
	CacheWrite int `json:"cacheWrite"`
	Cost       struct {
		Total float64 `json:"total"`
	} `json:"cost"`
}

// Context is the size of what was sent.
func (t Tokens) Context() int { return t.Input + t.CacheRead + t.CacheWrite }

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
}

// Index holds the summaries of a folder of session files.
type Index struct {
	Dir string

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
		t := time.NewTimer(wait)
		select {
		case <-done:
		case <-t.C:
		}
		t.Stop()
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, f := range x.files {
		if f.sum != nil {
			all = append(all, f.sum)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	return all, x.read, x.total
}

// start looks for new and changed files and reads them in the background.
// Call with x.mu held and no reading under way.
func (x *Index) start() {
	if x.files == nil {
		x.files = map[string]*file{}
	}
	entries, _ := os.ReadDir(x.Dir)
	here := map[string]bool{}
	var todo []string
	for _, e := range entries {
		if e.IsDir() || SessionID(e.Name()) == "" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		here[e.Name()] = true
		if f := x.files[e.Name()]; f != nil && f.size == info.Size() && f.changed.Equal(info.ModTime()) {
			continue
		}
		todo = append(todo, e.Name())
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
	for i := 0; i < parallel; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range jobs {
				f := summarise(filepath.Join(x.Dir, n))
				x.mu.Lock()
				if f != nil {
					x.files[n] = f
				}
				x.read++
				x.mu.Unlock()
			}
		}()
	}
	go func() {
		wg.Wait()
		x.mu.Lock()
		x.reading = nil
		x.mu.Unlock()
		close(done)
	}()
}

// SessionID is the session a file is of: <time>_<id>.jsonl. Empty for any
// other name.
func SessionID(name string) string {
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
	Usage     *Tokens   `json:"usage"` // of a usage line and of a compaction
	Message   *struct {
		Role     string  `json:"role"`
		Usage    *Tokens `json:"usage"`
		ToolName string  `json:"toolName"`
		IsError  bool    `json:"isError"`
	} `json:"message"`
}

func summarise(path string) *file {
	// The size is taken before the read: what is added meanwhile makes the
	// file look changed, and it is read again.
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	s := &Session{ID: SessionID(filepath.Base(path))}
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
			case "toolResult":
				s.Results = append(s.Results, Result{l.Timestamp, m.ToolName, m.IsError})
			}
		}
		if u == nil {
			return
		}
		n := u.Context()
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

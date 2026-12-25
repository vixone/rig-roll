// scaletest says how many members this computer, or this container, can
// hold. For each number given it starts a rig-roll of its own in a temporary
// home, with a team of that many members on the real Pi and a stand-in model
// (no sign-in, no cost), and has them all work at once:
//
//	go run ./scripts/scaletest -run 'go test ./...' -dir ~/code/app 5 10 20
//
// It prints memory, processor use and turn times, stops before memory runs
// out and leaves no process or folder behind. It runs on macOS and Linux.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"rigroll/internal/platform"
)

const usage = `Use: go run ./scripts/scaletest [flags] NUMBER...   e.g. 5 10 20
  -run CMD        a command every member also runs at once, e.g. the tests
  -dir FOLDER     the project it runs in; each member gets a copy of its own
  -keep-free 2G   memory to leave free (default: 1 GB or a tenth, the larger)
  -slower 2       a number does not fit when work takes this many times as long as with one member
  -stream 10s     how long the stand-in model takes to answer a turn
  -limit 10m      the longest one turn or command may take
  -rig-roll BIN   the rig-roll to run (default: built from this source)`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	// A closed output must not skip the clean-up. Caught, not ignored: what the
	// script starts would inherit an ignored signal.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type options struct {
	command, dir, rigroll string
	keepFree              uint64
	slower                float64
	stream, limit         time.Duration
	numbers               []int
}

func parseSize(s string) (uint64, error) {
	t := strings.TrimSuffix(strings.ToUpper(s), "B")
	unit := 1.0
	for i, u := range []string{"K", "M", "G", "T"} {
		if rest, ok := strings.CutSuffix(t, u); ok {
			t, unit = rest, math.Pow(1024, float64(i+1))
		}
	}
	v, err := strconv.ParseFloat(t, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%q is not an amount of memory, such as 2G or 500M", s)
	}
	return uint64(v * unit), nil
}

func parse(args []string) (options, error) {
	var o options
	var keep string
	fl := flag.NewFlagSet("scaletest", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	fl.StringVar(&o.command, "run", "", "")
	fl.StringVar(&o.dir, "dir", "", "")
	fl.StringVar(&o.rigroll, "rig-roll", "", "")
	fl.StringVar(&keep, "keep-free", "", "")
	fl.Float64Var(&o.slower, "slower", 2, "")
	fl.DurationVar(&o.stream, "stream", 10*time.Second, "")
	fl.DurationVar(&o.limit, "limit", 10*time.Minute, "")
	if err := fl.Parse(args); err != nil {
		return o, fmt.Errorf("%v\n%s", err, usage)
	}
	for _, a := range fl.Args() {
		n, err := strconv.Atoi(a)
		if err != nil || n < 1 {
			return o, fmt.Errorf("%q is not a number of members. Flags go before the numbers.\n%s", a, usage)
		}
		o.numbers = append(o.numbers, n)
	}
	if len(o.numbers) == 0 {
		return o, errors.New(usage)
	}
	// One member first: the others' times are compared with its.
	o.numbers = append(o.numbers, 1)
	slices.Sort(o.numbers)
	o.numbers = slices.Compact(o.numbers)
	if o.dir != "" && o.command == "" {
		return o, errors.New("-dir is the folder the command runs in: give the command too, with -run.\n" + usage)
	}
	if keep != "" {
		v, err := parseSize(keep)
		if err != nil {
			return o, err
		}
		o.keepFree = v
	}
	for _, p := range []*string{&o.dir, &o.rigroll} {
		if *p != "" {
			abs, err := filepath.Abs(*p)
			if err != nil {
				return o, err
			}
			if _, err := os.Stat(abs); err != nil {
				return o, err
			}
			*p = abs
		}
	}
	return o, nil
}

// syncBuffer is output written by one goroutine and read by another.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// stopped is why a number could not be finished: what ran out.
type stopped struct{ what, why string }

func (s stopped) Error() string { return s.why }

type script struct {
	options
	out     io.Writer
	root    string // all this script writes is under it
	pi      string
	model   *standin
	total   uint64
	cpus    float64
	grouped bool
	busy    atomic.Uint64 // macOS: processors busy now (watchTop)
	perRest uint64        // what a member needed at rest, the last time
}

func (s *script) say(format string, a ...any) { fmt.Fprintf(s.out, format+"\n", a...) }

func size(b uint64) string {
	if b >= 1<<30 {
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	}
	return fmt.Sprintf("%d MB", b>>20)
}

func secs(d time.Duration) string { return fmt.Sprintf("%.1fs", d.Seconds()) }

func run(ctx context.Context, args []string, out io.Writer) error {
	o, err := parse(args)
	if err != nil {
		return err
	}
	s := &script{options: o, out: out, cpus: processors()}
	if s.pi, err = exec.LookPath("pi"); err != nil {
		return errors.New("The real Pi is needed: no pi on PATH.")
	}
	mem, err := readMemory()
	if err != nil {
		return err
	}
	s.total, s.grouped = mem.total, mem.cgroup
	if s.keepFree == 0 {
		s.keepFree = max(1<<30, mem.total/10)
	}
	if s.root, err = os.MkdirTemp("", "rigroll-scale-"); err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(s.root); err == nil {
		s.root = real
	}
	defer func() {
		// The folder goes also after a failure before any server ran.
		if _, err := os.Stat(s.root); err == nil {
			removeAll(s.root)
		}
	}()
	if s.model, err = startStandin(); err != nil {
		return err
	}
	defer s.model.srv.Close()
	stopTop := watchTop(&s.busy)
	defer stopTop()

	if s.rigroll == "" {
		s.say("Building rig-roll...")
		s.rigroll = filepath.Join(s.root, "rig-roll")
		cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-buildvcs=false", "-o", s.rigroll, "rigroll")
		platform.Group(cmd)
		cmd.Cancel = func() error { return platform.Interrupt(cmd) }
		if b, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("rig-roll could not be built (run this from its source, or give -rig-roll): %v\n%s", err, b)
		}
	}

	where := "computer"
	if s.grouped {
		where = "container"
	}
	limits := fmt.Sprintf("%g processors and %s memory (%s, the %s's limits); stops below %s available", s.cpus, size(s.total), runtime.GOOS, where, size(s.keepFree))
	s.say("This %s: %s. %s available now.", where, limits, size(mem.available))
	s.say("Memory is all processes of the members and rig-roll; per member leaves rig-roll out. \"resting\" is at rest, \"turn\" and \"command\" are the highest point.")
	if runtime.GOOS == "darwin" {
		s.say("On macOS a page that processes share is counted in each, so memory reads high, and \"ours\" misses programs that live under a quarter of a second.")
	}
	s.say("%7s  %-8s %7s %10s %11s  %-19s %s", "members", "while", "at once", "memory all", "per member", "processors: ours/all", "time median / max")

	var results []*result
	var ref *result
	alone, command := true, s.command != ""
	var interrupted error
	left := []int{}
	for _, n := range s.numbers {
		if !alone {
			break
		}
		r, remain := s.one(ctx, n, command)
		left = append(left, remain...)
		results = append(results, r)
		if ref == nil {
			ref = r
		}
		s.judge(r, ref, command)
		if ctx.Err() != nil {
			interrupted = errors.New("Interrupted.")
			break
		}
		alone = r.alone == nil
		command = command && r.command == nil && alone
	}

	s.say("")
	if interrupted != nil {
		s.say("Interrupted: the figures above are all there is.")
	} else {
		s.say("Largest number that fits this %s", where)
		s.verdict("members alone", results, func(r *result) (*stopped, *stats) { return r.alone, r.turn })
		if s.command != "" {
			s.verdict("each also running the command", results, func(r *result) (*stopped, *stats) {
				if r.command == nil && r.cmd == nil {
					return r.alone, nil
				}
				return r.command, r.cmd
			})
		}
		s.say("Limits used: %s; slower than %g times one member's time does not fit (a difference under 1s is not counted).", limits, s.slower)
		s.say("Real members use more memory than this: the stand-in keeps conversations short and no web extension is loaded.")
	}
	stopTop()
	if err := removeAll(s.root); err != nil {
		s.say("Left behind: %s (%v)", s.root, err)
	} else if len(left) > 0 {
		s.say("Left behind: processes %v", left)
	} else {
		s.say("Left behind: nothing.")
	}
	return interrupted
}

// stats are one row: what was used while the members did one thing.
type stats struct {
	mem, perMember  uint64
	ours, all       float64 // processors busy, on average
	atOnce          int
	median, longest time.Duration
	lowest          uint64 // the least memory available during it
}

type result struct {
	n               int
	rest, turn, cmd *stats
	alone, command  *stopped // why the number does not fit, or nil
}

func (s *script) row(n int, while string, t *stats) {
	at, took := "-", "-"
	if t.atOnce > 0 {
		at = fmt.Sprintf("%d/%d", t.atOnce, n)
	}
	if t.longest > 0 {
		took = secs(t.median) + " / " + secs(t.longest)
	}
	s.say("%7d  %-8s %7s %10s %11s  %-19s %s", n, while, at, size(t.mem), size(t.perMember), fmt.Sprintf("%.1f / %.1f of %g", t.ours, t.all, s.cpus), took)
}

// judge adds the speed rule to what the run itself found.
func (s *script) judge(r, ref *result, command bool) {
	slow := func(what string, got, one *stats) *stopped {
		if got == nil || one == nil || got.median <= time.Duration(s.slower*float64(one.median)) || got.median-one.median < time.Second {
			return nil
		}
		return &stopped{"speed", fmt.Sprintf("%s took %s, more than %g times the %s of one member", what, secs(got.median), s.slower, secs(one.median))}
	}
	if r.alone == nil {
		r.alone = slow("a turn", r.turn, ref.turn)
	}
	if command && r.command == nil {
		r.command = slow("the command", r.cmd, ref.cmd)
	}
}

func (s *script) verdict(title string, results []*result, of func(*result) (*stopped, *stats)) {
	var best *result
	var bad *result
	var why *stopped
	for _, r := range results {
		stop, t := of(r)
		if stop != nil {
			bad, why = r, stop
			break
		}
		if t != nil {
			best = r
		}
	}
	line := "none"
	if best != nil {
		line = fmt.Sprintf("%d (measured", best.n)
		if bad == nil {
			line += "; nothing ran out, and it is the most asked for"
		}
		line += ")"
	}
	if why != nil {
		if why.what == "failure" {
			line += fmt.Sprintf("; at %d it failed: %s", bad.n, why.why)
		} else {
			line += fmt.Sprintf("; at %d %s ran out first: %s", bad.n, why.what, why.why)
		}
	}
	s.say("  %s: %s", title, line)
	if best != nil && bad == nil {
		_, t := of(best)
		if t.perMember > 0 && t.lowest > s.keepFree {
			more := best.n + int((t.lowest-s.keepFree)/t.perMember)
			s.say("    about %d (worked out from memory, not measured; processors or speed may run out sooner)", more)
		}
	}
}

// removeAll removes a folder, also one that holds read-only folders.
func removeAll(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// --- one number of members ---

type hub struct {
	s        *script
	dir      string
	addr, id string
	cmd      *exec.Cmd
	ended    chan struct{}
	watch    *sampler
	awake    int // members whose Pi has answered
}

// one runs n members and returns what it measured, and the processes it
// could not end.
func (s *script) one(ctx context.Context, n int, command bool) (*result, []int) {
	r := &result{n: n}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	h := &hub{s: s, dir: filepath.Join(s.root, strconv.Itoa(n)), ended: make(chan struct{})}
	phase, err := h.work(ctx, cancel, r, command)
	failed := err != nil
	var st stopped
	if cause := context.Cause(ctx); errors.As(cause, &st) {
		err = st // the sampler stopped it
	}
	// Short of memory, from the sampler or from room: everything ends at once.
	short := errors.As(err, &st) && st.what == "memory"
	awake := ""
	if short && h.watch != nil {
		// The figures up to there still count, once all were awake and a row
		// had begun: before, they would be shared among members not there.
		if failed && !h.watch.started.IsZero() {
			s.row(n, phase, h.watch.end())
		}
		if h.awake < n {
			awake = fmt.Sprintf(" (%d of %d members were awake)", h.awake, n)
		}
	}
	left := h.close(short || ctx.Err() != nil)
	removeAll(h.dir)
	if short {
		s.say("Stopped: %s%s. All processes are ended.", st.why, awake)
	}
	if err != nil && ctx.Err() != nil && !errors.As(context.Cause(ctx), &st) {
		return r, left // interrupted: nothing to judge
	}
	if err != nil {
		if !errors.As(err, &st) {
			st = stopped{"failure", err.Error()}
			s.say("%d members: %s", n, err)
		}
		if phase == "command" {
			r.command = &st
		} else {
			r.alone = &st
		}
	}
	return r, left
}

// work starts the server and the team and measures the members at rest, in
// a turn and running the command. It returns the phase it came to.
func (h *hub) work(ctx context.Context, cancel context.CancelCauseFunc, r *result, command bool) (string, error) {
	s, n := h.s, r.n
	if err := s.room(n); err != nil {
		return "resting", err
	}
	if err := h.start(ctx, n); err != nil {
		return "resting", err
	}
	h.watch = &sampler{s: s, n: n, server: h.cmd.Process.Pid, stop: cancel, seen: map[int]string{}, groups: map[int]bool{}, last: map[int]float64{}}
	go h.watch.loop(ctx)

	for i := 1; i <= n; i++ {
		name := "w" + strconv.Itoa(i)
		s.progress("%d members: waking %s", n, name)
		if err := s.room(1); err != nil {
			return "resting", err
		}
		p := s.model.begin("hello", 1, 0, nil)
		if err := h.say(ctx, name, "hello"); err != nil {
			return "resting", err
		}
		if _, err := h.await(ctx, p, []string{name}); err != nil {
			return "resting", err
		}
		h.awake = i
	}
	h.watch.begin()
	if err := sleep(ctx, 3*time.Second); err != nil {
		return "resting", err
	}
	r.rest = h.watch.end()
	// At rest is what it holds now, not the peak left over from waking.
	r.rest.mem, r.rest.perMember = h.watch.now()
	s.perRest = r.rest.perMember
	s.row(n, "resting", r.rest)

	var err error
	if r.turn, err = h.together(ctx, "talk", n, nil); err != nil {
		return "turn", err
	}
	s.row(n, "turn", r.turn)
	if !command {
		return "turn", nil
	}
	if r.cmd, err = h.together(ctx, "run", n, h.commandFor); err != nil {
		return "command", err
	}
	s.row(n, "command", r.cmd)
	return "command", nil
}

func (s *script) progress(format string, a ...any) { s.say("  ... "+format, a...) }

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// room refuses to start more members than clearly fit: each is taken to
// need what one needed at rest the last time.
func (s *script) room(more int) error {
	mem, err := readMemory()
	if err != nil {
		return err
	}
	if mem.available < s.keepFree+s.perRest*uint64(more) {
		return stopped{"memory", fmt.Sprintf("only %s is available, too little to start %d more and keep %s free", size(mem.available), more, size(s.keepFree))}
	}
	if pressed() {
		return stopped{"memory", "macOS reports memory pressure"}
	}
	return nil
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// commandFor is what a member runs: the owner's command in its own copy of
// -dir, with his home folder, so that tools find their caches.
func (h *hub) commandFor(member string) string {
	line := `unset $(env | sed -n 's/^\(RIGROLL_[A-Za-z_]*\)=.*/\1/p') RIGROLL_HOME PI_OFFLINE XDG_DATA_HOME; `
	if v := os.Getenv("XDG_DATA_HOME"); v != "" {
		line += "export XDG_DATA_HOME=" + quote(v) + "; "
	}
	home, _ := os.UserHomeDir()
	return line + "cd " + quote(filepath.Join(h.dir, "work", member)) + " && HOME=" + quote(home) + " sh -c " + quote(h.s.command) + "; echo exit=$?"
}

const workerMD = `---
workerRole: %s
x-rig-roll:
  tools: [read, bash, edit, write]
---
You are a member of a team that measures how many members fit. Do what you are told.
`

func (h *hub) start(ctx context.Context, n int) error {
	s := h.s
	join := func(p ...string) string { return filepath.Join(append([]string{h.dir}, p...)...) }
	files := map[string]string{
		"home/.keep":                    "",
		"tmp/.keep":                     "",
		"project/.keep":                 "",
		"rig-roll/pi-agent/models.json": fmt.Sprintf(`{"providers": {"standin": {"baseUrl": %q, "api": "openai-completions", "apiKey": "dummy", "models": [{"id": "stand-in"}]}}}`, s.model.url),
		"team/workers/lead/worker.md":   fmt.Sprintf(workerMD, "foreman"),
		"team/factory.yaml": `schemaVersion: "0.2.0"
name: scale test
description: Members that all work at once.
repositories: []
workerDefaults: {}
blueprint:
  worker: lead
  start:
    to: work
  stages:
    work:
      worker: w1
      prompt: Work.
      to: end
`,
	}
	for i := 1; i <= n; i++ {
		files[fmt.Sprintf("team/workers/w%d/worker.md", i)] = fmt.Sprintf(workerMD, "implement")
		files[fmt.Sprintf("work/w%d/.keep", i)] = ""
	}
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(join(name)), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(join(name), []byte(text), 0o600); err != nil {
			return err
		}
	}
	if s.dir != "" {
		s.progress("%d members: copying %s for each", n, s.dir)
		entries, err := os.ReadDir(s.dir)
		if err != nil {
			return err
		}
		for i := 1; i <= n; i++ {
			for _, e := range entries {
				// .rig-roll is a team's state and worktrees. A .git file
				// points back to the real repository, so git in a copy
				// would change it.
				if e.Name() == ".rig-roll" || e.Name() == ".git" && !e.IsDir() {
					continue
				}
				cp := exec.CommandContext(ctx, "cp", "-R", filepath.Join(s.dir, e.Name()), join("work", "w"+strconv.Itoa(i))+"/")
				if b, err := cp.CombinedOutput(); err != nil {
					return fmt.Errorf("copying %s: %v: %s", s.dir, err, b)
				}
			}
		}
	}

	env := []string{}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "RIGROLL_") && !strings.HasPrefix(e, "PI_") {
			env = append(env, e)
		}
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, _ := os.UserHomeDir()
		data = filepath.Join(home, ".local", "share")
	}
	env = append(env, "HOME="+join("home"), "RIGROLL_HOME="+join("rig-roll"), "TMPDIR="+join("tmp"), "RIGROLL_PI="+s.pi,
		"PI_OFFLINE=1", "XDG_DATA_HOME="+data, markName+"="+s.root)
	logFile, err := os.Create(join("server.log"))
	if err != nil {
		return err
	}
	defer logFile.Close()
	h.cmd = exec.Command(s.rigroll, "serve", "--port", "0", "--model", "standin/stand-in")
	h.cmd.Env, h.cmd.Stdout, h.cmd.Stderr, h.cmd.Dir = env, logFile, logFile, h.dir
	platform.Group(h.cmd) // Ctrl+C reaches the script, which ends it in order
	if err := h.cmd.Start(); err != nil {
		h.cmd = nil
		return err
	}
	go func() { h.cmd.Wait(); close(h.ended) }()

	for end := time.Now().Add(30 * time.Second); h.info().Addr == ""; {
		select {
		case <-h.ended:
			b, _ := os.ReadFile(join("server.log"))
			return fmt.Errorf("rig-roll did not start: %s", b)
		default:
		}
		if time.Now().After(end) {
			return errors.New("rig-roll did not start within 30s")
		}
		if err := sleep(ctx, 100*time.Millisecond); err != nil {
			return err
		}
	}
	h.addr = h.info().Addr
	var made struct{ ID string }
	if err := h.call(ctx, "POST", "/api/factories", obj{"name": "scale test", "project": join("project"), "specDir": join("team")}, &made); err != nil {
		return fmt.Errorf("the team was not taken: %w", err)
	}
	h.id = made.ID
	return h.call(ctx, "PATCH", "/api/f/"+h.id+"/config", obj{"teamCap": n + 1}, nil)
}

type serverInfo struct{ Addr, Token string }

func (h *hub) info() (si serverInfo) {
	b, _ := os.ReadFile(filepath.Join(h.dir, "rig-roll", "server.json"))
	json.Unmarshal(b, &si)
	return si
}

// call sends a request to the server as its own page would.
func (h *hub) call(ctx context.Context, method, path string, body, out any) error {
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://"+h.addr+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Origin", "http://"+h.addr)
	req.Header.Set("Content-Type", "application/json")
	if path == "/api/shutdown" {
		req.Header.Set("X-Rigroll-Token", h.info().Token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s %s: %s %s", method, path, resp.Status, got)
	}
	if out != nil {
		return json.Unmarshal(got, out)
	}
	return nil
}

func (h *hub) say(ctx context.Context, member, kind string) error {
	return h.call(ctx, "POST", "/api/f/"+h.id+"/say", obj{"member": member, "text": "scaletest:" + kind + ":" + member}, nil)
}

// await waits until every member got the stand-in's last answer and is idle
// again, and returns when each was.
func (h *hub) await(ctx context.Context, p *phase, members []string) (map[string]time.Time, error) {
	done := map[string]time.Time{}
	quiet := map[string]time.Time{} // idle with no answer since
	deadline := time.Now().Add(h.s.limit)
	for len(done) < len(members) {
		if err := sleep(ctx, 100*time.Millisecond); err != nil {
			return done, err
		}
		var view struct {
			Members []struct {
				Name, Status string
			}
		}
		if err := h.call(ctx, "GET", "/api/f/"+h.id, nil, &view); err != nil {
			return done, err
		}
		for _, m := range view.Members {
			if _, ok := done[m.Name]; ok || !slices.Contains(members, m.Name) {
				continue
			}
			if m.Status == "working" {
				delete(quiet, m.Name)
				continue
			}
			h.s.model.mu.Lock()
			_, served := p.served[m.Name]
			h.s.model.mu.Unlock()
			switch {
			case served:
				done[m.Name] = time.Now()
			case m.Status == "ended" || !quiet[m.Name].IsZero() && time.Since(quiet[m.Name]) > 30*time.Second:
				return done, stopped{"failure", fmt.Sprintf("member %s ended its turn without finishing (%s)", m.Name, m.Status)}
			case quiet[m.Name].IsZero():
				quiet[m.Name] = time.Now()
			}
		}
		if time.Now().After(deadline) {
			return done, stopped{"time", fmt.Sprintf("after %s only %d of %d members were done", h.s.limit, len(done), len(members))}
		}
	}
	return done, nil
}

// together has all n members do one thing at the same moment and measures
// it. A turn's time ends when the member is idle again; the command's when
// its result reached the model.
func (h *hub) together(ctx context.Context, kind string, n int, command func(string) string) (*stats, error) {
	s := h.s
	p := s.model.begin(kind, n, s.stream, command)
	h.watch.begin()
	var members []string
	for i := 1; i <= n; i++ {
		members = append(members, "w"+strconv.Itoa(i))
		if err := h.say(ctx, members[i-1], kind); err != nil {
			return nil, err
		}
	}
	select {
	case <-p.release:
		s.progress("%d members: all %d at once", n, n)
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	case <-time.After(s.limit):
		s.model.mu.Lock()
		asked := len(p.asked)
		s.model.mu.Unlock()
		return nil, stopped{"time", fmt.Sprintf("after %s only %d of %d members had reached the model", s.limit, asked, n)}
	}
	done, err := h.await(ctx, p, members)
	if err != nil {
		return nil, err
	}
	t := h.watch.end()

	s.model.mu.Lock()
	defer s.model.mu.Unlock()
	t.atOnce = p.atOnce
	var took []time.Duration
	for _, m := range members {
		end := done[m]
		if kind == "run" {
			end = p.served[m]
			if code := p.exit[m]; code != 0 {
				return nil, stopped{"failure", fmt.Sprintf("the command of %s ended with exit %d:\n%s", m, code, p.output[m])}
			}
		}
		took = append(took, end.Sub(p.released))
	}
	slices.Sort(took)
	t.median, t.longest = (took[(n-1)/2]+took[n/2])/2, took[n-1]
	return t, nil
}

// close ends the server and everything it started, at once when memory is
// short, and returns what would not end.
func (h *hub) close(now bool) []int {
	if h.cmd == nil {
		return nil
	}
	if !now && h.addr != "" {
		if h.call(context.Background(), "POST", "/api/shutdown", obj{}, nil) == nil {
			select {
			case <-h.ended:
			case <-time.After(10 * time.Second):
			}
		}
	}
	var left []int
	for try := 0; try < 50; try++ {
		// The server first, so that it starts nothing again.
		select {
		case <-h.ended:
		default:
			platform.Kill(h.cmd)
		}
		left = marked(h.s.root)
		if h.watch != nil {
			left = append(left, h.watch.alive()...)
		}
		if len(left) == 0 {
			return nil
		}
		for _, pid := range left {
			syscall.Kill(pid, syscall.SIGKILL)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return left
}

// --- the sampler ---

// sampler looks at the server and all it started, four times a second.
type sampler struct {
	s      *script
	server int
	n      int
	stop   context.CancelCauseFunc

	mu     sync.Mutex
	seen   map[int]string  // every process of the server, by its start
	groups map[int]bool    // and every process group of theirs
	last   map[int]float64 // macOS: processor seconds by process
	total  float64         // Linux: those of all of them
	primed bool

	mem, rig uint64 // now

	peak       stats
	started    time.Time
	ours, busy float64 // processor seconds; macOS: top's figures added up
	machine    float64 // Linux: processor seconds at the start
	samples    int
}

func (w *sampler) loop(ctx context.Context) {
	for {
		w.sample()
		if sleep(ctx, 250*time.Millisecond) != nil {
			return
		}
	}
}

// mine are the server's processes: its descendants, those seen before and
// those in a group of theirs. Call with w.mu held.
func (w *sampler) mine(ps map[int]proc) map[int]proc {
	own, _ := syscall.Getpgid(0)
	got := map[int]proc{}
	for pid, p := range ps {
		for q, i := p, 0; i < 64; q, i = ps[q.ppid], i+1 {
			if q.pid == w.server || w.seen[q.pid] != "" && w.seen[q.pid] == q.start || w.groups[q.pgid] {
				got[pid] = p
				break
			}
			if q.ppid <= 1 {
				break
			}
		}
	}
	for pid, p := range got {
		w.seen[pid] = p.start
		if p.pgid != own && p.pgid > 1 {
			w.groups[p.pgid] = true
		}
	}
	return got
}

func (w *sampler) alive() []int {
	ps, err := processes()
	if err != nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var pids []int
	for pid, p := range w.mine(ps) {
		if !p.zombie {
			pids = append(pids, pid)
		}
	}
	return pids
}

func (w *sampler) sample() {
	ps, err := processes()
	mem, merr := readMemory()
	if err != nil || merr != nil {
		return
	}
	short := pressed()
	w.mu.Lock()
	defer w.mu.Unlock()
	mine := w.mine(ps)
	var all, rig uint64
	total, used := 0.0, 0.0
	for pid, p := range mine {
		m := memoryOf(p)
		all += m
		if pid == w.server {
			rig = m
		}
		total += p.cpu + p.kids
		if d := p.cpu - w.last[pid]; d > 0 {
			used += d
		}
		w.last[pid] = p.cpu
	}
	if runtime.GOOS == "linux" {
		// An ended child's time moves to its parent, so the sum holds.
		used = max(0, total-w.total)
		w.total = total
	}
	if w.primed {
		w.ours += used
	}
	w.primed = true
	w.mem, w.rig = all, rig
	if all >= w.peak.mem {
		w.peak.mem, w.peak.perMember = all, (all-rig)/uint64(w.n)
	}
	if w.peak.lowest == 0 || mem.available < w.peak.lowest {
		w.peak.lowest = mem.available
	}
	w.busy += math.Float64frombits(w.s.busy.Load())
	w.samples++
	if mem.available < w.s.keepFree {
		w.stop(stopped{"memory", fmt.Sprintf("only %s is available, under the %s to keep free", size(mem.available), size(w.s.keepFree))})
	} else if short {
		w.stop(stopped{"memory", "macOS reports memory pressure"})
	}
}

// begin starts a new row; end returns it.
func (w *sampler) begin() {
	w.sample()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.peak = stats{}
	w.ours, w.busy, w.samples, w.started = 0, 0, 0, time.Now()
	if runtime.GOOS == "linux" {
		w.machine = machineCPU()
	}
}

func (w *sampler) end() *stats {
	w.sample()
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.peak
	wall := max(time.Since(w.started).Seconds(), 0.001)
	t.ours = w.ours / wall
	if runtime.GOOS == "linux" {
		t.all = (machineCPU() - w.machine) / wall
	} else if w.samples > 0 {
		t.all = w.busy / float64(w.samples)
	}
	return &t
}

// now is the memory of all and of each member at the last sample.
func (w *sampler) now() (uint64, uint64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.mem, (w.mem - w.rig) / uint64(w.n)
}

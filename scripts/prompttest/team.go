package main

// One run: a rig-roll of its own in a temporary home, one team, one job.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"rigroll/internal/platform"
)

const runTime = 30 * time.Minute

type view struct {
	Spend   float64
	Waiting []struct{ Item, Decision, Kind string }
	Items   []struct{ ID, Kind, State string }
	Members []struct {
		Name, Status, Model, Thinking string
		Cost                          float64
		Lead                          bool
	}
	LeadQueue []any
	Error     string
}

type server struct {
	dir, addr, token, id string
	cmd                  *exec.Cmd
	ended                chan struct{}
}

// env is this process's own, without keys, tokens and anything that would
// point the run at the owner's hub or Pi, and with its own home.
func env(dir, owner string) []string {
	var out []string
	for _, e := range os.Environ() {
		name, _, _ := strings.Cut(e, "=")
		if strings.HasSuffix(name, "_API_KEY") || strings.Contains(name, "TOKEN") || slices.ContainsFunc(
			[]string{"RIGROLL_", "PI_", "ANTHROPIC_", "OPENAI_", "CLAUDE"}, func(p string) bool { return strings.HasPrefix(name, p) }) {
			continue
		}
		out = append(out, e)
	}
	home, _ := os.UserHomeDir()
	goenv := func(name string) string {
		b, _ := exec.Command("go", "env", name).Output()
		return name + "=" + strings.TrimSpace(string(b))
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(home, ".local", "share")
	}
	return append(out, "HOME="+filepath.Join(dir, "home"), "RIGROLL_HOME="+filepath.Join(dir, "rig-roll"), "TMPDIR="+filepath.Join(dir, "tmp"),
		"XDG_DATA_HOME="+data, "PI_CODING_AGENT_DIR="+owner, goenv("GOCACHE"), goenv("GOPATH"),
		"PATH="+filepath.Join(home, ".local", "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GIT_AUTHOR_NAME=trial", "GIT_AUTHOR_EMAIL=trial@example.invalid", "GIT_COMMITTER_NAME=trial", "GIT_COMMITTER_EMAIL=trial@example.invalid")
}

// one runs a cell and judges it. It never fails: what went wrong outside the
// team is said in the entry, with what the run cost.
func (t *trial) one(ctx context.Context, c cell) (got entry) {
	start := time.Now()
	got = entry{State: "infra", Cost: reserve, Base: t.base, Head: t.head}
	defer func() { got.Secs = time.Since(start).Seconds() }()
	j := jobs[slices.IndexFunc(jobs, func(j job) bool { return j.name == c.Job })]
	dir, err := os.MkdirTemp("", "prompttest-run-")
	if err != nil {
		got.Why, got.Cost = err.Error(), 0
		return got
	}
	// The link to the sign-in goes with the folder; what it points at stays.
	defer os.RemoveAll(dir)
	project := filepath.Join(dir, "project")
	s := &server{dir: dir, ended: make(chan struct{})}
	why, asked, models, cost, err := t.work(ctx, s, project, c, j)
	s.close()
	if asked {
		mergeWaiting(project, env(dir, t.owner))
	}
	got.Models = models
	// What the server wrote down counts, with turns that ended after the
	// last look.
	cost = max(cost, spentOn(project))
	// A run that was asked and reports no cost stays at the full reserve.
	if cost > 0 || !asked {
		got.Cost = cost
	}
	t.keepRun(c, start, project, dir)
	switch {
	case err != nil:
		got.Why = err.Error()
	case ctx.Err() != nil:
		got.Why = "interrupted"
	case cost == 0:
		got.Why = "no model answered: " + why
	default:
		ok, wrong := grade(t.data, project, j)
		got.State, got.OK, got.Why = "done", ok, strings.TrimSpace(why+" "+wrong)
	}
	return got
}

// keepRun copies a run's project and server log below the -keep folder, if
// one was given.
func (t *trial) keepRun(c cell, start time.Time, project, dir string) {
	if t.keep == "" {
		return
	}
	at := filepath.Join(t.keep, fmt.Sprintf("%s-%s-%s-%d-%d", c.Team, c.Job, c.Arm, c.Round, start.Unix()))
	os.MkdirAll(at, 0o700)
	exec.Command("cp", "-R", project, filepath.Join(dir, "server.log"), at).Run()
}

// begin starts a server with a copy of the shop and one team made from the
// template folder spec, with the config given, and names its Lead.
func (t *trial) begin(ctx context.Context, s *server, project, rigroll, spec string, config map[string]any) (lead string, err error) {
	for _, d := range []string{"home", "tmp", "project"} {
		if err := os.MkdirAll(filepath.Join(s.dir, d), 0o700); err != nil {
			return "", err
		}
	}
	if err := copyFiles(filepath.Join(t.data, "shop"), project); err != nil {
		return "", err
	}
	environ := env(s.dir, t.owner)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-qm", "the shop"}} {
		git := exec.CommandContext(ctx, "git", args...)
		git.Dir, git.Env = project, environ
		if out, err := git.CombinedOutput(); err != nil {
			return "", fmt.Errorf("git %v: %v: %s", args, err, out)
		}
	}
	if err := s.start(ctx, rigroll, environ); err != nil {
		return "", err
	}
	if err := s.call(ctx, "POST", "/api/setup/login", map[string]any{}, nil); err != nil {
		return "", err
	}
	// A link, so that only Pi ever writes the sign-in, to the one file.
	if fi, err := os.Lstat(filepath.Join(s.dir, "rig-roll", "pi-agent", "auth.json")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return "", errors.New("the sign-in was not linked")
	}
	var made struct{ ID string }
	if err := s.call(ctx, "POST", "/api/factories", map[string]any{"name": "trial", "project": project, "specDir": spec, "provider": "anthropic"}, &made); err != nil {
		return "", err
	}
	s.id = made.ID
	if err := s.call(ctx, "PATCH", "/api/f/"+s.id+"/config", config, nil); err != nil {
		return "", err
	}
	// Solo's one member leads its team, so the name is asked for.
	var team view
	if err := s.call(ctx, "GET", "/api/f/"+s.id, nil, &team); err != nil {
		return "", err
	}
	for _, m := range team.Members {
		if m.Lead {
			return m.Name, nil
		}
	}
	return "", errors.New("the team has no Lead")
}

// work starts the server, gives the team the job and waits until it is done.
// why says how it ended when that was not simply so.
func (t *trial) work(ctx context.Context, s *server, project string, c cell, j job) (why string, asked bool, models []string, cost float64, err error) {
	ctx, cancel := context.WithTimeout(ctx, runTime)
	defer cancel()
	rigroll, specs := t.rigroll, t.newDir
	if c.Arm == "old" {
		rigroll, specs = t.oldRigroll, t.oldDir
	}
	// Auto mode, so the Lead decides; no route choice, so every role runs.
	lead, err := t.begin(ctx, s, project, rigroll, filepath.Join(specs, c.Team),
		map[string]any{"auto": true, "route": false, "check": "go test ./...", "spendLimit": perRun})
	if err != nil {
		return "", false, nil, 0, err
	}
	if err := s.call(ctx, "POST", "/api/f/"+s.id+"/say", map[string]any{"member": lead, "text": j.ask, "new": true}, nil); err != nil {
		return "", false, nil, 0, err
	}
	asked = true
	quiet, stuck := 0, time.Now()
	// Merge cards rig-roll did not take a Yes for. The script merges those
	// branches itself, once the server has stopped (mergeWaiting).
	dropped := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			return "the team did not finish in " + runTime.String() + ".", asked, models, cost, nil
		case <-s.ended:
			return "", asked, models, cost, errors.New("rig-roll ended during the run")
		case <-time.After(5 * time.Second):
		}
		var v view
		if err := s.call(ctx, "GET", "/api/f/"+s.id, nil, &v); err != nil {
			if ctx.Err() != nil {
				continue
			}
			return "", asked, models, cost, err
		}
		var members float64
		working := false
		for _, m := range v.Members {
			members += m.Cost
			working = working || m.Status == "working"
			if x := m.Name + " " + m.Model + " " + m.Thinking; m.Cost > 0 && !slices.Contains(models, x) {
				models = append(models, x)
			}
		}
		cost = max(cost, v.Spend, members)
		open := false
		for _, it := range v.Items {
			// A task is a conversation with a run; work items are notes.
			open = open || it.Kind == "conversation" && it.State != "done"
		}
		cards := 0
		for _, w := range v.Waiting {
			if dropped[w.Item+" "+w.Decision] {
				open = false // only the merge is left, and it is the script's
				continue
			}
			cards++
			answer := map[string]any{"answer": "other", "text": "You decide, and say what you assumed."}
			switch {
			case w.Kind == "Spend limit":
				return "the run reached its spend limit.", asked, models, cost, nil
			case w.Kind == "Merge failed":
				return "the merge failed.", asked, models, cost, nil
			case w.Kind == "Merge" || strings.HasPrefix(w.Kind, "Decision from"):
				answer = map[string]any{"answer": "yes"}
			case w.Kind == "Team change" || w.Kind == "Retro proposal":
				answer = map[string]any{"answer": "no"}
			}
			fmt.Printf("    %s %s %s: card %q answered %s\n", c.Team, c.Job, c.Arm, w.Kind, answer["answer"])
			if err := s.call(ctx, "POST", "/api/f/"+s.id+"/decisions/"+w.Decision, answer, nil); err != nil {
				fmt.Println("   ", err)
				if w.Kind == "Merge" && strings.Contains(err.Error(), "the answer was dropped") {
					dropped[w.Item+" "+w.Decision] = true
				}
			}
		}
		busy := working || len(v.LeadQueue) > 0 || cards > 0
		if busy {
			quiet, stuck = 0, time.Now()
			continue
		}
		quiet++
		switch {
		case !open && quiet >= 4 && cost > 0:
			return "", asked, models, cost, nil
		case time.Since(stuck) > 5*time.Minute:
			return "nobody worked for 5 minutes, with the task not done. " + v.Error, asked, models, cost, nil
		}
	}
}

// mergeWaiting merges the branches whose merge card still waits, so the job is
// judged on what the team handed the owner. A branch that does not merge stays
// out, and the job fails on its own.
func mergeWaiting(project string, environ []string) {
	names, _ := filepath.Glob(filepath.Join(project, ".rig-roll", "items", "T-*.json"))
	for _, n := range names {
		var item struct {
			Branch    string
			Decisions []struct {
				Kind, Answer string
				Withdrawn    bool
			}
		}
		b, _ := os.ReadFile(n)
		json.Unmarshal(b, &item)
		for _, d := range item.Decisions {
			if d.Kind != "merge" || d.Answer != "" || d.Withdrawn || item.Branch == "" {
				continue
			}
			git := func(args ...string) error {
				cmd := exec.Command("git", args...)
				cmd.Dir, cmd.Env = project, environ
				return cmd.Run()
			}
			if git("merge", "-q", "--no-edit", item.Branch) != nil {
				git("merge", "--abort")
			}
		}
	}
}

// spentOn is what the team's state file says it spent, over all days.
func spentOn(project string) (total float64) {
	var state struct{ Spend map[string]float64 }
	b, _ := os.ReadFile(filepath.Join(project, ".rig-roll", "state.json"))
	json.Unmarshal(b, &state)
	for _, x := range state.Spend {
		total += x
	}
	return total
}

func (s *server) start(ctx context.Context, rigroll string, environ []string) error {
	log, err := os.Create(filepath.Join(s.dir, "server.log"))
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(rigroll, "serve", "--port", "0")
	cmd.Env, cmd.Stdout, cmd.Stderr, cmd.Dir = environ, log, log, s.dir
	platform.Group(cmd) // Ctrl+C reaches the script, which ends it in order
	if err := cmd.Start(); err != nil {
		return err
	}
	s.cmd = cmd
	go func() { cmd.Wait(); close(s.ended) }()
	for end := time.Now().Add(30 * time.Second); ; {
		var info struct{ Addr, Token string }
		b, _ := os.ReadFile(filepath.Join(s.dir, "rig-roll", "server.json"))
		if json.Unmarshal(b, &info); info.Addr != "" {
			s.addr, s.token = info.Addr, info.Token
			return nil
		}
		if time.Now().After(end) || ctx.Err() != nil {
			b, _ := os.ReadFile(log.Name())
			return fmt.Errorf("rig-roll did not start: %s", b)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// call sends a request to the server as its own page would.
func (s *server) call(ctx context.Context, method, path string, body, out any) error {
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://"+s.addr+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Origin", "http://"+s.addr)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Rigroll-Token", s.token)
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

// close ends the server and every process the run started: those still naming
// its folder afterwards are killed by their own ids.
func (s *server) close() {
	if s.cmd == nil {
		return
	}
	if s.addr != "" && s.call(context.Background(), "POST", "/api/shutdown", map[string]any{}, nil) == nil {
		select {
		case <-s.ended:
		case <-time.After(20 * time.Second):
		}
	}
	select {
	case <-s.ended:
	default:
		platform.Kill(s.cmd)
		<-s.ended
	}
	out, _ := exec.Command("pgrep", "-f", filepath.Base(s.dir)).Output()
	for _, p := range strings.Fields(string(out)) {
		if pid, err := strconv.Atoi(p); err == nil && pid != os.Getpid() {
			syscall.Kill(pid, syscall.SIGKILL)
		}
	}
}

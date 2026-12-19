// rig-roll runs a team of agents on a project and lets a person watch
// and talk to each of them.
package main

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed page.html
var page []byte

//go:embed fonts/*.woff2
var fonts embed.FS

//go:embed all:starter
var starter embed.FS

const usage = `rig-roll runs a team of agents on the project in this folder.

  rig-roll up "what you want done"   start the team and open its page
  rig-roll open                      open the page of the team that is running
  rig-roll stop                      stop the team

Options for up:
  --team DIR       the team folder (default: factory; a starter team is written there if it is missing)
  --model NAME     the model every agent uses (default: the one Pi uses)
  --provider NAME  the sign-in the model belongs to
  --no-open        do not open the page
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "up":
		err = up(os.Args[2:])
	case "serve":
		err = serve(os.Args[2:])
	case "open":
		err = openPage()
	case "stop":
		err = stop()
	default:
		fmt.Print(usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func stateDir(dir string) string { return filepath.Join(dir, ".rig-roll") }

// running returns the page address and the process of the team at work
// in dir, if there is one.
func running(dir string) (url string, pid int) {
	b, err := os.ReadFile(filepath.Join(stateDir(dir), "pid"))
	if err != nil {
		return "", 0
	}
	pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 0 || syscall.Kill(pid, 0) != nil {
		return "", 0
	}
	u, _ := os.ReadFile(filepath.Join(stateDir(dir), "url"))
	return strings.TrimSpace(string(u)), pid
}

func up(args []string) error {
	fl := flag.NewFlagSet("up", flag.ContinueOnError)
	team := fl.String("team", "factory", "")
	model := fl.String("model", "", "")
	provider := fl.String("provider", "", "")
	noOpen := fl.Bool("no-open", false, "")
	if err := fl.Parse(args); err != nil {
		return err
	}
	task := strings.TrimSpace(strings.Join(fl.Args(), " "))
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	if url, _ := running(dir); url != "" {
		fmt.Println("A team is already at work here: " + url)
		fmt.Println("Stop it with: rig-roll stop")
		if !*noOpen {
			exec.Command("open", url).Run()
		}
		return nil
	}
	if task == "" {
		return errors.New("Say what you want done: rig-roll up \"what you want done\"")
	}
	if _, err := os.Stat(filepath.Join(*team, "factory.yaml")); errors.Is(err, fs.ErrNotExist) {
		if err := writeStarter(*team); err != nil {
			return err
		}
		fmt.Printf("There was no team here, so I wrote a starter team of three to %s/. It is yours to change.\n", *team)
	}
	var piArgs []string
	if *provider != "" {
		piArgs = append(piArgs, "--provider", *provider)
	}
	if *model != "" {
		piArgs = append(piArgs, "--model", *model)
	}
	if _, err := loadRig(dir, *team, task, piArgs); err != nil {
		return fmt.Errorf("I cannot run the team in %s/:\n%w", *team, err)
	}
	if _, err := exec.LookPath("pi"); err != nil {
		return errors.New("I found no pi on this machine, and the agents run on Pi.")
	}
	if err := os.MkdirAll(stateDir(dir), 0o755); err != nil {
		return err
	}
	os.Remove(filepath.Join(stateDir(dir), "url"))
	log, err := os.Create(filepath.Join(stateDir(dir), "serve.log"))
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, append([]string{"serve", "--team", *team, "--task", task, "--"}, piArgs...)...)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // it outlives this terminal
	if err := cmd.Start(); err != nil {
		return err
	}
	for i := 0; i < 100; i++ {
		time.Sleep(100 * time.Millisecond)
		if url, _ := running(dir); url != "" {
			fmt.Println("The team is at work in the background. Watch and talk to it here: " + url)
			if !*noOpen {
				exec.Command("open", url).Run()
			}
			return nil
		}
	}
	return errors.New("The team did not start. What went wrong is in .rig-roll/serve.log.")
}

func writeStarter(team string) error {
	return fs.WalkDir(starter, "starter", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(team, strings.TrimPrefix(p, "starter"))
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		b, err := starter.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
}

func openPage() error {
	dir, _ := os.Getwd()
	url, _ := running(dir)
	if url == "" {
		return errors.New("No team is at work in this folder. Start one with: rig-roll up \"what you want done\"")
	}
	fmt.Println(url)
	return exec.Command("open", url).Run()
}

func stop() error {
	dir, _ := os.Getwd()
	_, pid := running(dir)
	if pid == 0 {
		fmt.Println("No team is at work in this folder.")
		return nil
	}
	// The team's process leads its own group, so this reaches every agent too.
	if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil {
		return err
	}
	fmt.Println("I stopped the team. What each agent said is kept in .rig-roll/agents/.")
	return nil
}

func serve(args []string) error {
	fl := flag.NewFlagSet("serve", flag.ContinueOnError)
	team := fl.String("team", "factory", "")
	task := fl.String("task", "", "")
	if err := fl.Parse(args); err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	r, err := loadRig(dir, *team, *task, fl.Args())
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	host := ln.Addr().String()
	origin := "http://" + host
	os.WriteFile(filepath.Join(stateDir(dir), "pid"), []byte(strconv.Itoa(os.Getpid())), 0o644)
	os.WriteFile(filepath.Join(stateDir(dir), "url"), []byte(origin+"/"), 0o644)
	defer os.Remove(filepath.Join(stateDir(dir), "url"))
	defer os.Remove(filepath.Join(stateDir(dir), "pid"))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, q *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		w.Write(page)
	})
	mux.Handle("GET /fonts/", http.FileServerFS(fonts))
	mux.HandleFunc("GET /rig", func(w http.ResponseWriter, q *http.Request) {
		type seat struct {
			*Agent
			State string `json:"state"`
		}
		var seats []seat
		for _, a := range r.Agents {
			seats = append(seats, seat{a, a.State()})
		}
		reply(w, 200, map[string]any{"task": r.Task, "team": r.TeamName, "folder": r.Dir, "agents": seats})
	})
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, q *http.Request) {
		after, _ := strconv.Atoi(q.Header.Get("Last-Event-ID"))
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		wake, done := r.subscribe()
		defer done()
		for {
			for _, e := range r.since(after) {
				b, _ := json.Marshal(e)
				fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Seq, b)
				after = e.Seq
			}
			w.(http.Flusher).Flush()
			select {
			case <-wake:
			case <-time.After(20 * time.Second):
				fmt.Fprint(w, ": still here\n\n")
			case <-q.Context().Done():
				return
			}
		}
	})
	mux.HandleFunc("POST /say", func(w http.ResponseWriter, q *http.Request) {
		// Only this page may speak to an agent, not another site open in the browser.
		if q.Header.Get("Origin") != origin {
			reply(w, 403, map[string]string{"error": "Only the team's own page can talk to an agent."})
			return
		}
		var in struct{ Agent, Text string }
		if err := json.NewDecoder(http.MaxBytesReader(w, q.Body, 1<<20)).Decode(&in); err != nil {
			reply(w, 400, map[string]string{"error": "I could not read that."})
			return
		}
		if err := r.say(in.Agent, in.Text); err != nil {
			reply(w, 409, map[string]string{"error": err.Error()})
			return
		}
		reply(w, 200, map[string]string{})
	})
	guarded := http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Host != host {
			http.Error(w, "not here", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, q)
	})

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-sig
		r.stop()
		os.Remove(filepath.Join(stateDir(dir), "url"))
		os.Remove(filepath.Join(stateDir(dir), "pid"))
		os.Exit(0)
	}()
	go r.run()
	fmt.Println("listening on " + origin)
	return http.Serve(ln, guarded)
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

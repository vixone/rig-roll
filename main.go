// rig-roll is a local hub for software factories: standing teams of Pi
// agents, each working on one project folder, watched and steered from one
// browser page.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"rigroll/internal/update"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"text/tabwriter"
	"time"

	"rigroll/internal/builder"
	"rigroll/internal/hub"
	"rigroll/internal/platform"
	"rigroll/internal/store"
	"rigroll/internal/web"
)

//go:embed all:templates
var templatesFS embed.FS

//go:embed all:factory
var ownFS embed.FS

const usage = `rig-roll: teams of Pi agents on your projects, watched from one page.

  rig-roll up                 start the server if it is not running, and open the hub
  rig-roll serve              run the server in this terminal
  rig-roll open [ID]          open the hub, or one factory
  rig-roll stop               stop the server and every member, in order
  rig-roll new --project DIR [--from TEMPLATE|DIR] [--name NAME]
                              make a factory on a project folder
  rig-roll import DIR --project DIR [--name NAME]
                              make a factory from a spec folder in another dialect
  rig-roll export ID DIR      write a factory's definition to a new folder
  rig-roll list               factories and what they are doing
  rig-roll remove ID          forget a factory; its files stay

Options for up and serve:
  --port N        the port on 127.0.0.1 (default 4600; 0 takes a free one)
  --model P/ID    the model for members that have none set, e.g. anthropic/claude-haiku-4-5
                  (default: Pi's own default)
  --strong-model P/ID
                  for new members a template marks strong (Leads); kept for later starts
  --review-model P/ID
                  for new reviewers; best on another provider than the builder
  --no-open       up only: do not open the browser

Templates: starter (Starter team), debug (Debug and fix), solo (Solo), rig-roll (rig-roll's own team).
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	args := os.Args[2:]
	var err error
	switch os.Args[1] {
	case "up":
		err = up(args)
	case "serve":
		err = serve(args)
	case "open":
		err = openCmd(args)
	case "stop":
		err = stop()
	case "new":
		err = newCmd(args, false)
	case "import":
		err = newCmd(args, true)
	case "export":
		err = exportCmd(args)
	case "list":
		err = list()
	case "remove":
		err = remove(args)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "rig-roll has no command %q.\n\n", os.Args[1])
		fmt.Print(usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// --- the running server ---

type serverInfo struct {
	PID   int    `json:"pid"`
	Addr  string `json:"addr"`
	Token string `json:"token"`
}

func infoPath() string { return filepath.Join(hub.Home(), "server.json") }

// running returns the server that answers, if there is one.
func running() (*serverInfo, bool) {
	var si serverInfo
	ok, err := store.ReadJSON(infoPath(), &si)
	if !ok || err != nil || si.Addr == "" {
		return nil, false
	}
	if si.PID > 0 && !platform.Alive(si.PID) {
		return nil, false
	}
	c := http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get("http://" + si.Addr + "/api/hub")
	if err != nil {
		return nil, false
	}
	resp.Body.Close()
	return &si, resp.StatusCode == 200
}

// call sends a request to the running server as its own page would.
func call(si *serverInfo, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "http://"+si.Addr+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Origin", "http://"+si.Addr)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("The server answered %s.", resp.Status)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

type serveFlags struct {
	port           int
	model          string
	strong, review string
	noOpen         bool
}

func parseServe(name string, args []string) (*serveFlags, error) {
	fl := flag.NewFlagSet(name, flag.ContinueOnError)
	sf := &serveFlags{}
	fl.IntVar(&sf.port, "port", 4600, "")
	fl.StringVar(&sf.model, "model", "", "")
	fl.StringVar(&sf.strong, "strong-model", "", "")
	fl.StringVar(&sf.review, "review-model", "", "")
	if name == "up" {
		fl.BoolVar(&sf.noOpen, "no-open", false, "")
	}
	fl.SetOutput(io.Discard)
	if err := fl.Parse(args); err != nil {
		return nil, fmt.Errorf("%v\n\n%s", err, usage)
	}
	if fl.NArg() > 0 {
		return nil, fmt.Errorf("rig-roll %s takes no task any more. Start the server, open a factory and tell its Lead what you want.", name)
	}
	for _, m := range []string{sf.model, sf.strong, sf.review} {
		if m != "" && !strings.Contains(m, "/") {
			return nil, fmt.Errorf("Give each model as provider/id, for example anthropic/claude-haiku-4-5.")
		}
	}
	return sf, nil
}

func up(args []string) error {
	sf, err := parseServe("up", args)
	if err != nil {
		return err
	}
	if si, ok := running(); ok {
		fmt.Println("rig-roll is running at http://" + si.Addr)
		if !sf.noOpen {
			platform.OpenURL("http://" + si.Addr + "/")
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(hub.Home(), 0o755); err != nil {
		return err
	}
	logf, err := os.OpenFile(filepath.Join(hub.Home(), "serve.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer logf.Close()
	sargs := []string{"serve", "--port", strconv.Itoa(sf.port)}
	if sf.model != "" {
		sargs = append(sargs, "--model", sf.model)
	}
	if sf.strong != "" {
		sargs = append(sargs, "--strong-model", sf.strong)
	}
	if sf.review != "" {
		sargs = append(sargs, "--review-model", sf.review)
	}
	os.Remove(infoPath())
	cmd := exec.Command(exe, sargs...)
	cmd.Stdout, cmd.Stderr = logf, logf
	platform.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			return fmt.Errorf("The server stopped at once. The end of %s:\n%s", filepath.Join(hub.Home(), "serve.log"), logTail(20))
		case <-time.After(150 * time.Millisecond):
		}
		if si, ok := running(); ok {
			fmt.Println("rig-roll is running at http://" + si.Addr)
			if !sf.noOpen {
				platform.OpenURL("http://" + si.Addr + "/")
			}
			return nil
		}
	}
	return fmt.Errorf("The server did not answer within 30 seconds. See %s.", filepath.Join(hub.Home(), "serve.log"))
}

func logTail(n int) string {
	b, _ := os.ReadFile(filepath.Join(hub.Home(), "serve.log"))
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func templates() (map[string]fs.FS, []string) {
	m := map[string]fs.FS{}
	for _, id := range []string{"starter", "debug", "solo"} {
		sub, _ := fs.Sub(templatesFS, "templates/"+id)
		m[id] = sub
	}
	own, _ := fs.Sub(ownFS, "factory")
	m["rig-roll"] = own
	return m, []string{"starter", "debug", "solo", "rig-roll"}
}

func newHub(model string) (*hub.Hub, error) {
	tiers, _ := hub.SaveTiers("", "")
	return newHubAt(model, "", nil, tiers, "")
}

// newHubAt makes the hub for a server at url; members then get the team
// tools, which call back with tokens made from key. self is rig-roll's own
// checkout, whose factory's Lead may rebuild rig-roll; "" when unknown.
func newHubAt(model, url string, key []byte, tiers map[string]string, self string) (*hub.Hub, error) {
	tpl, order := templates()
	return hub.New(hub.Options{Home: hub.Home(), Templates: tpl, Order: order, DefaultModel: model, TierModels: tiers, URL: url, AgentKey: key, SelfSource: self})
}

func serve(args []string) error {
	sf, err := parseServe("serve", args)
	if err != nil {
		return err
	}
	if si, ok := running(); ok {
		return fmt.Errorf("rig-roll is already running at http://%s (process %d). Stop it with: rig-roll stop", si.Addr, si.PID)
	}
	ln, addr, err := listen(sf.port)
	if err != nil {
		return err
	}
	key := make([]byte, 32)
	rand.Read(key)
	tiers, err := hub.SaveTiers(sf.strong, sf.review)
	if err != nil {
		ln.Close()
		return err
	}
	_, mainFile, _, _ := runtime.Caller(0)
	h, err := newHubAt(sf.model, "http://"+addr, key, tiers, update.SourceDir(mainFile))
	if err != nil {
		ln.Close()
		return err
	}
	h.Start()
	tok := make([]byte, 16)
	rand.Read(tok)
	si := serverInfo{PID: os.Getpid(), Addr: addr, Token: hex.EncodeToString(tok)}
	stopping := make(chan struct{}, 1)
	stopNow := func() {
		select {
		case stopping <- struct{}{}:
		default:
		}
	}
	srv := &web.Server{Hub: h, Host: addr, Token: si.Token, Stop: stopNow}
	// "Build and restart" on the page: the new binary replaces this one,
	// then the server stops as with rig-roll stop and starts it again. The
	// teams are stopped while the server still answers, so the page can
	// show each step ("Stopping 3 members", then "Starting").
	var restart atomic.Bool
	exe, _ := os.Executable()
	up := update.New(exe, mainFile, nil)
	up.Restart = func() {
		restart.Store(true)
		words := h.StopWords()
		up.SetStep(words)
		fmt.Println(time.Now().Format(time.RFC3339), "restart:", words)
		start := time.Now()
		h.Close()
		fmt.Println(time.Now().Format(time.RFC3339), "restart: every team stopped in", time.Since(start).Round(100*time.Millisecond))
		up.SetStep("Starting")
		stopNow()
	}
	srv.Update = up
	// A rebuild a Lead asked for: tell that Lead, and the page, that this
	// is the new build.
	h.AfterRestart(up.Running.Revision)
	btok := make([]byte, 16)
	rand.Read(btok)
	srv.BuilderToken = hex.EncodeToString(btok)
	if srv.Builder, err = builder.New(builder.Options{Hub: h, URL: "http://" + addr, Token: srv.BuilderToken}); err != nil {
		h.Close()
		ln.Close()
		return err
	}
	defer srv.Builder.Close()
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	if err := store.WriteJSON(infoPath(), si); err != nil {
		return err
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-sig:
		case <-stopping:
		}
		fmt.Println(time.Now().Format(time.RFC3339), "stopping")
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		hs.Shutdown(ctx)
		cancel()
	}()
	fmt.Println(time.Now().Format(time.RFC3339), "rig-roll is running at http://"+addr)
	err = hs.Serve(ln)
	h.Close()
	var now serverInfo
	if ok, _ := store.ReadJSON(infoPath(), &now); ok && now.PID == os.Getpid() {
		os.Remove(infoPath())
	}
	fmt.Println(time.Now().Format(time.RFC3339), "stopped")
	if restart.Load() {
		cmd := exec.Command(exe, os.Args[1:]...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		platform.Detach(cmd)
		if serr := cmd.Start(); serr != nil {
			return fmt.Errorf("The new build could not be started: %v. Start it with: rig-roll up", serr)
		}
		fmt.Println(time.Now().Format(time.RFC3339), "restarting on the new build, process", cmd.Process.Pid)
		return nil
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// listen opens the server's port on 127.0.0.1. Port 0 takes a free one
// (the test hub does); addr is the address it really got.
func listen(port int) (net.Listener, string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return nil, "", fmt.Errorf("The port %d on 127.0.0.1 is taken by another program. Stop it, or choose another port with --port.", port)
	}
	return ln, ln.Addr().String(), nil
}

func stop() error {
	si, ok := running()
	if !ok {
		fmt.Println("rig-roll is not running.")
		return nil
	}
	req, _ := http.NewRequest("POST", "http://"+si.Addr+"/api/shutdown", nil)
	req.Header.Set("X-Rigroll-Token", si.Token)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if !platform.Alive(si.PID) {
			fmt.Println("rig-roll stopped.")
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("The server (process %d) is still stopping its members after a minute.", si.PID)
}

func openCmd(args []string) error {
	si, ok := running()
	if !ok {
		return errors.New("rig-roll is not running. Start it with: rig-roll up")
	}
	u := "http://" + si.Addr + "/"
	if len(args) > 0 {
		u += "f/" + args[0]
	}
	fmt.Println(u)
	return platform.OpenURL(u)
}

// --- factories from the command line ---

func newCmd(args []string, isImport bool) error {
	name := "new"
	var src string
	if isImport {
		name = "import"
		if len(args) == 0 || strings.HasPrefix(args[0], "-") {
			return errors.New("Name the folder to import: rig-roll import DIR --project DIR")
		}
		src, args = args[0], args[1:]
	}
	fl := flag.NewFlagSet(name, flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	project := fl.String("project", "", "")
	from := fl.String("from", "starter", "")
	fname := fl.String("name", "", "")
	if err := fl.Parse(args); err != nil {
		return fmt.Errorf("%v\n\n%s", err, usage)
	}
	if *project == "" {
		return fmt.Errorf("Say which folder the factory works in: rig-roll %s --project DIR", name)
	}
	req := hub.CreateRequest{Project: *project, Name: *fname}
	if isImport {
		req.SpecDir = src
	} else if strings.ContainsAny(*from, `/\`) || *from == "." {
		req.SpecDir = *from
	} else {
		req.Template = *from
	}
	for _, p := range []*string{&req.Project, &req.SpecDir} {
		if *p != "" {
			abs, err := hub.CheckDir(*p)
			if err != nil {
				return err
			}
			*p = abs
		}
	}
	if req.Name == "" {
		req.Name = filepath.Base(req.Project)
	}
	var out hub.Created
	if si, ok := running(); ok {
		if err := call(si, "POST", "/api/factories", req, &out); err != nil {
			return err
		}
	} else {
		h, err := newHub("")
		if err != nil {
			return err
		}
		res, err := h.Create(req)
		h.Close()
		if err != nil {
			return err
		}
		out = *res
	}
	fmt.Printf("Made the factory %q (%s) on %s.\n", req.Name, out.ID, req.Project)
	if out.Reused {
		fmt.Println("The folder already had a factory definition in .rig-roll/factory; it is used as it is.")
	}
	for _, d := range out.Dropped {
		fmt.Println("Left out:", d)
	}
	if _, ok := running(); ok {
		fmt.Println("Open it with: rig-roll open", out.ID)
	} else {
		fmt.Println("Start the server with: rig-roll up")
	}
	return nil
}

func exportCmd(args []string) error {
	if len(args) != 2 {
		return errors.New("Use: rig-roll export ID DIR")
	}
	h, err := newHub("")
	if err != nil {
		return err
	}
	for _, e := range h.Entries() {
		if e.ID == args[0] {
			if err := hub.Export(e.Project, args[1]); err != nil {
				return err
			}
			fmt.Println("Wrote the definition of", e.ID, "to", args[1])
			return nil
		}
	}
	return fmt.Errorf("There is no factory %q. See: rig-roll list", args[0])
}

func list() error {
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	defer tw.Flush()
	if si, ok := running(); ok {
		var o hub.Overview
		if err := call(si, "GET", "/api/hub", nil, &o); err != nil {
			return err
		}
		if len(o.Factories) == 0 {
			fmt.Println("No factories yet. Make one with: rig-roll new --project DIR")
			return nil
		}
		fmt.Fprintln(tw, "ID\tNAME\tSTATE\tPROJECT\tDOING")
		for _, f := range o.Factories {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", f.ID, f.Name, f.Pill, f.Project, f.Activity)
		}
		return nil
	}
	h, err := newHub("")
	if err != nil {
		return err
	}
	es := h.Entries()
	if len(es) == 0 {
		fmt.Println("No factories yet. Make one with: rig-roll new --project DIR")
		return nil
	}
	fmt.Fprintln(tw, "ID\tNAME\tPROJECT\t(the server is not running)")
	for _, e := range es {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", e.ID, e.Name, e.Project)
	}
	return nil
}

func remove(args []string) error {
	if len(args) != 1 {
		return errors.New("Use: rig-roll remove ID")
	}
	if si, ok := running(); ok {
		if err := call(si, "DELETE", "/api/f/"+args[0], nil, nil); err != nil {
			return err
		}
	} else {
		h, err := newHub("")
		if err != nil {
			return err
		}
		if err := h.Remove(args[0]); err != nil {
			return err
		}
	}
	fmt.Println("Forgot", args[0]+". Its files in the project folder stay.")
	return nil
}

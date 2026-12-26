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
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"rigroll/internal/update"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"text/tabwriter"
	"time"

	"rigroll/internal/builder"
	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram"
	"rigroll/internal/factory"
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
  rig-roll key                make the key that a rig-roll on a server asks for, or
                              replace it; it is shown only once
  rig-roll new --project DIR [--from TEMPLATE|DIR] [--name NAME] [--without-hooks]
                              make a factory on a project folder
  rig-roll new --git ADDR [--branch NAME] [--token-file FILE | --key-file FILE]
                              clone a repository (https or ssh address) into the
                              projects folder, /projects in Docker and else
                              ~/rig-roll-projects, and make a factory on it, with the
                              other options of new. A private repository needs an access
                              token (https) or a deploy key (ssh), read from a file, or
                              from stdin with -. rig-roll keeps it in its home folder.
                              Every member of every team on this computer can read this
                              key. Use a key for this one repository only. Read access
                              is enough to clone; sending merged work back (Settings,
                              on the page) needs write access
  rig-roll import DIR --project DIR [--name NAME] [--without-hooks]
                              make a factory from a spec folder. rig-roll does not run
                              hooks, so a folder with hooks stops the import; with
                              --without-hooks it is imported without them
  rig-roll export ID DIR      write a factory's definition to a new folder
  rig-roll save ID FILE [--move]
                              save a whole team to one file: tasks, chats, notes,
                              decisions and git branches, also while it works. Sign-ins
                              and keys are not in it. With --move the team is held here
  rig-roll restore FILE --project DIR [--go]
                              restore a saved team into a folder that has none. It is
                              held, doing no work, until released; --go lets it work
  rig-roll release ID         let a held team work again
  rig-roll list               factories and what they are doing
  rig-roll log [--team ID] [WORDS]
                              search a team's decisions log: the newest 20 entries that
                              hold every word, or one in full by its number (E-7). The
                              team is the one of the folder you are in, or the only one
  rig-roll remove ID [--delete-files]
                              stop a factory and forget it; its files stay. With
                              --delete-files the team's own folder, .rig-roll in the
                              project, is deleted too: tasks, chats, notes, worktrees.
                              The project's files and git branches stay
  rig-roll server setup [user@]host [--port N] [--key-file FILE] [--name NAME]
                              put rig-roll on an Ubuntu or Debian server over SSH and
                              save it on your page. It shows what it installs and asks once.
                              Beta: rig-roll server was tried on a simulated server in
                              Docker, not yet on a rented one.
  rig-roll server update NAME put this computer's build of rig-roll on that server
  rig-roll server remove NAME take rig-roll off that server; it offers to save its teams
  rig-roll version            what this program was built from

Options for up and serve:
  --port N        the port on 127.0.0.1 (default 4600; 0 takes a free one)
  --listen ADDR   listen on ADDR (host:port) instead, e.g. 0.0.0.0:4600 inside Docker;
                  members still call back on 127.0.0.1
  --allow-host H  also answer the browser at H (host:port), e.g. 127.0.0.1:4600 for a
                  port Docker publishes; nothing else is answered.
                  A start that another computer could reach needs a key first: rig-roll key
  --model P/ID    the model for members that have none set, e.g. anthropic/claude-haiku-4-5
                  (default: Pi's own default)
  --strong-model P/ID
                  for new members a template marks strong (Leads); kept for later starts
  --review-model P/ID
                  for new reviewers; best on another provider than the builder
  --no-open       up only: do not open the browser

Templates: starter (Starter team), workers (Lead and workers), swarm (Swarm crew), debug (Debug and
fix), solo (Solo), research (Research), rig-roll (rig-roll's own team).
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
	case "key":
		err = keyCmd(args)
	case "new":
		err = newCmd(args, false)
	case "import":
		err = newCmd(args, true)
	case "export":
		err = exportCmd(args)
	case "save":
		err = saveCmd(args)
	case "restore":
		err = restoreCmd(args)
	case "release":
		err = releaseCmd(args)
	case "list":
		err = list()
	case "log":
		err = logCmd(args)
	case "server":
		err = serverCmd(args)
	case "remove":
		err = remove(args)
	case "version", "--version":
		fmt.Println(update.Running().Words())
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "rig-roll has no command %q.\n\n", os.Args[1])
		fmt.Print(usage)
		os.Exit(2)
	}
	if errors.Is(err, errRestart) {
		os.Exit(exitRestart)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// --- the running server ---

type serverInfo struct {
	PID   int    `json:"pid"`
	Addr  string `json:"addr"` // where the server is called on this machine
	Token string `json:"token"`
	// Allow is the address the browser uses, when it is not Addr
	// (serve --allow-host).
	Allow string `json:"allow,omitempty"`
	// Keyed says it answers only with its key, so a browser opened on it
	// would be refused.
	Keyed bool `json:"keyed,omitempty"`
}

// page is the address to open in a browser.
func (si *serverInfo) page() string {
	if si.Allow != "" {
		return "http://" + si.Allow
	}
	return "http://" + si.Addr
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
	req, err := http.NewRequest("GET", "http://"+si.Addr+"/api/hub", nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("X-Rigroll-Token", si.Token)
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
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
	req.Header.Set("X-Rigroll-Token", si.Token) // save, restore, release and a server with a key ask for it
	timeout := 30 * time.Minute
	if r, ok := body.(hub.CreateRequest); ok && r.Git != "" {
		timeout = 0 // a clone takes as long as it takes
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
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
	listen, allow  string
	model          string
	strong, review string
	noOpen         bool
}

func parseServe(name string, args []string) (*serveFlags, error) {
	fl := flag.NewFlagSet(name, flag.ContinueOnError)
	sf := &serveFlags{}
	fl.IntVar(&sf.port, "port", 4600, "")
	fl.StringVar(&sf.listen, "listen", "", "")
	fl.StringVar(&sf.allow, "allow-host", "", "")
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
	portSet := false
	fl.Visit(func(f *flag.Flag) { portSet = portSet || f.Name == "port" })
	if portSet && sf.listen != "" {
		return nil, errors.New("Give either --port or --listen, not both: --listen takes the address and the port together, e.g. --listen 0.0.0.0:4600.")
	}
	if sf.listen != "" {
		if _, _, err := net.SplitHostPort(sf.listen); err != nil {
			return nil, fmt.Errorf("--listen takes an address and a port, e.g. 0.0.0.0:4600, not %q.", sf.listen)
		}
	}
	if sf.allow != "" {
		host, port, err := net.SplitHostPort(sf.allow)
		if _, perr := strconv.Atoi(port); err != nil || perr != nil || host == "" {
			return nil, fmt.Errorf("--allow-host takes the address and the port the browser uses, e.g. 127.0.0.1:4600, not %q.", sf.allow)
		}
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
		show(si, !sf.noOpen)
		return nil
	}
	if _, err := needKey(sf); err != nil {
		return err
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
	if sf.listen != "" {
		sargs = []string{"serve", "--listen", sf.listen}
	}
	if sf.allow != "" {
		sargs = append(sargs, "--allow-host", sf.allow)
	}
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
			show(si, !sf.noOpen)
			tiersFor("", "") // the server said a damaged settings.json only in serve.log
			return nil
		}
	}
	return fmt.Errorf("The server did not answer within 30 seconds. See %s.", filepath.Join(hub.Home(), "serve.log"))
}

// show says where the running server is and opens it in the browser, unless
// it answers only with its key.
func show(si *serverInfo, open bool) {
	fmt.Println("rig-roll is running at " + si.page())
	if si.Keyed {
		fmt.Println(keyedWords)
	} else if open {
		platform.OpenURL(si.page() + "/")
	}
}

const keyedWords = "It answers only with its key, so it is not opened in a browser here."

// needKey says whether others could reach this start, and refuses it when
// there is no key yet.
func needKey(sf *serveFlags) (exposed bool, err error) {
	if !web.Reachable(sf.listen, sf.allow, inContainer()) {
		return false, nil
	}
	if web.HasKey(hub.Home()) {
		return true, nil
	}
	const why = "rig-roll did not start: it could be reached from another computer, and there is no key yet. Make one with: "
	if inContainer() {
		return true, errors.New(why + "docker compose run --rm rig-roll key")
	}
	return true, errors.New(why + "rig-roll key\nOr start it for this computer only, without --listen and --allow-host.")
}

// keyCmd makes the key, or replaces it, and shows it once.
func keyCmd(args []string) error {
	if err := ownServer("key"); err != nil {
		return err
	}
	if len(args) > 0 {
		return errors.New("Use: rig-roll key")
	}
	key, replaced, err := web.NewKey(hub.Home())
	if err != nil {
		return fmt.Errorf("The key could not be saved, so nothing changed: %w", err)
	}
	fmt.Printf("The key of this rig-roll, shown only this once:\n\n  %s\n\n", key)
	if replaced {
		fmt.Println("The old key stopped working.")
	}
	fmt.Println("Never send it over plain http across a network: use https or an SSH tunnel.")
	return nil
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
	for _, id := range []string{"starter", "workers", "swarm", "debug", "solo", "research"} {
		sub, _ := fs.Sub(templatesFS, "templates/"+id)
		m[id] = sub
	}
	own, _ := fs.Sub(ownFS, "factory")
	m["rig-roll"] = own
	return m, []string{"starter", "workers", "swarm", "debug", "solo", "research", "rig-roll"}
}

// tiersFor is hub.SaveTiers, except that a damaged settings.json is said in
// the terminal and does not stop rig-roll.
func tiersFor(strong, review string) (map[string]string, error) {
	tiers, err := hub.SaveTiers(strong, review)
	var damaged *hub.DamagedSettings
	if errors.As(err, &damaged) {
		fmt.Fprintln(os.Stderr, "rig-roll:", damaged)
		return tiers, nil
	}
	if err != nil {
		err = fmt.Errorf("The models were not saved: settings.json could not be written: %w", err)
	}
	return tiers, err
}

func newHub(model string) (*hub.Hub, error) {
	tiers, err := tiersFor("", "")
	if err != nil {
		return nil, err
	}
	return newHubAt(model, "", nil, tiers, nil, "")
}

// newHubAt makes the hub for a server at url; members then get the team
// tools, which call back with tokens made from key. self is rig-roll's own
// checkout, whose factory's Lead may rebuild rig-roll; "" when unknown.
func newHubAt(model, url string, key []byte, tiers, flags map[string]string, self string) (*hub.Hub, error) {
	tpl, order := templates()
	return hub.New(hub.Options{Home: hub.Home(), Templates: tpl, Order: order, DefaultModel: model, TierModels: tiers, FlagTiers: flags, URL: url, AgentKey: key, SelfSource: self, Keeps: keptFolders(), Projects: projectsFolder()})
}

func serve(args []string) error {
	sf, err := parseServe("serve", args)
	if err != nil {
		return err
	}
	if si, ok := running(); ok {
		return fmt.Errorf("rig-roll is already running at %s (process %d). Stop it with: rig-roll stop", si.page(), si.PID)
	}
	exposed, err := needKey(sf)
	if err != nil {
		return err
	}
	ln, addr, err := listenAt(sf.listen, sf.port)
	if err != nil {
		return err
	}
	key := make([]byte, 32)
	rand.Read(key)
	tiers, err := tiersFor(sf.strong, sf.review)
	if err != nil {
		ln.Close()
		return err
	}
	_, mainFile, _, _ := runtime.Caller(0)
	source := update.SourceFrom(os.Getenv("RIGROLL_SOURCE"), mainFile)
	flags := map[string]string{"strong": sf.strong, "review": sf.review}
	h, err := newHubAt(sf.model, "http://"+addr, key, tiers, flags, source)
	if err != nil {
		ln.Close()
		return err
	}
	h.Start()
	h.KeepModelsNew()
	tok := make([]byte, 16)
	rand.Read(tok)
	si := serverInfo{PID: os.Getpid(), Addr: addr, Token: hex.EncodeToString(tok), Allow: sf.allow, Keyed: exposed}
	stopping := make(chan struct{}, 1)
	stopNow := func() {
		select {
		case stopping <- struct{}{}:
		default:
		}
	}
	srv := &web.Server{Hub: h, Host: addr, AllowHost: sf.allow, Token: si.Token, Stop: stopNow, Container: inContainer(),
		Exposed: exposed, KeyDir: hub.Home()}
	// "Build and restart" on the page: the new binary replaces this one,
	// then the server stops as with rig-roll stop and starts it again. The
	// teams are stopped while the server still answers, so the page can
	// show each step ("Stopping 3 members", then "Starting").
	var restart atomic.Bool
	exe, _ := os.Executable()
	up := update.New(exe, mainFile, nil)
	up.Source, up.Container = source, inContainer()
	up.Restart = func() {
		restart.Store(true)
		words := h.StopWords()
		up.SetStep(words)
		fmt.Println(time.Now().Format(time.RFC3339), "restart:", words)
		start := time.Now()
		if srv.Chat != nil {
			srv.Chat.Close()
		}
		h.Close()
		fmt.Println(time.Now().Format(time.RFC3339), "restart: every team stopped in", time.Since(start).Round(100*time.Millisecond))
		up.SetStep("Starting")
		stopNow()
	}
	srv.Update = up
	up.Wait = srv.WaitForMembers
	// No ssh of a saved server is left behind, however serve ends.
	defer srv.Close()
	// In auto mode rig-roll updates itself from merged work (T-125).
	stopSelf := srv.StartSelfUpdate()
	defer stopSelf()
	// A rebuild a Lead asked for: tell that Lead, and the page, that this
	// is the new build.
	h.AfterRestart(up.Running.Revision)
	btok := make([]byte, 16)
	rand.Read(btok)
	srv.BuilderToken = hex.EncodeToString(btok)
	if srv.Builder, err = builder.New(builder.Options{Hub: h, URL: "http://" + addr, Token: srv.BuilderToken, Container: srv.Container}); err != nil {
		h.Close()
		ln.Close()
		return err
	}
	defer srv.Builder.Close()
	// The owner's phone (internal/chat). It stops before the teams do, so
	// no message of his meets a team that is stopping.
	phone, err := chat.New(chat.Options{Home: hub.Home(), Teams: h, Service: telegram.New(os.Getenv("RIGROLL_TELEGRAM_API")), CanAwake: platform.CanKeepAwake()})
	if err != nil {
		// A damaged chat.json costs the phone, not the teams.
		fmt.Println(time.Now().Format(time.RFC3339), "phone:", err)
	} else {
		srv.Chat = phone
		phone.Start()
		defer phone.Close()
	}
	// A sleeping computer stops every member and leaves the phone without an
	// answer, so it stays awake while any team works, or for the phone.
	stopAwake := h.StayAwake(10*time.Second, func() bool { return srv.Chat != nil && srv.Chat.KeepsAwake() }, platform.KeepAwake)
	defer stopAwake()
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
	fmt.Println(time.Now().Format(time.RFC3339), "rig-roll is running at "+si.page())
	err = hs.Serve(ln)
	srv.Close()
	if srv.Chat != nil {
		srv.Chat.Close()
	}
	h.Close()
	var now serverInfo
	if ok, _ := store.ReadJSON(infoPath(), &now); ok && now.PID == os.Getpid() {
		os.Remove(infoPath())
	}
	fmt.Println(time.Now().Format(time.RFC3339), "stopped")
	if restart.Load() && supervised() {
		// In the Docker image the container's first process starts the
		// new build: this one only ends, with the code that asks for it.
		fmt.Println(time.Now().Format(time.RFC3339), "restarting on the new build")
		return errRestart
	}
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
func listen(port int) (net.Listener, string, error) { return listenAt("", port) }

// listenAt opens bind (host:port, from --listen), or the port on 127.0.0.1
// when bind is "". addr is where the server is called on this machine:
// for every address (0.0.0.0, ::, or none) that is 127.0.0.1, so the
// members' tools and the command line call back inside.
func listenAt(bind string, port int) (net.Listener, string, error) {
	if bind == "" {
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			return nil, "", fmt.Errorf("The port %d on 127.0.0.1 is taken by another program. Stop it, or choose another port with --port.", port)
		}
		return ln, ln.Addr().String(), nil
	}
	ln, err := net.Listen("tcp", bind)
	if err != nil {
		return nil, "", fmt.Errorf("rig-roll cannot listen on %s: %v. Choose another address with --listen.", bind, err)
	}
	host, _, _ := net.SplitHostPort(bind)
	addr := ln.Addr().String()
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		addr = "127.0.0.1:" + strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	}
	return ln, addr, nil
}

// errRestart ends a supervised server with exitRestart, which tells the
// process above it to start rig-roll again (the Docker image's entrypoint).
var errRestart = errors.New("restart")

const exitRestart = 75

// supervised says a process above rig-roll starts it again when it ends
// with exitRestart (RIGROLL_SUPERVISED=1, set by the Docker image's
// entrypoint), so a restart must not leave a detached process of its own.
func supervised() bool { return os.Getenv("RIGROLL_SUPERVISED") == "1" }

// inContainer says rig-roll runs in its Docker image, which sets
// RIGROLL_DOCKER=1.
func inContainer() bool { return os.Getenv("RIGROLL_DOCKER") == "1" }

// keptFolders are where a factory's folder may be in the Docker image: what
// is elsewhere in the container is lost with it. In the development way
// rig-roll's own checkout is one too. Natively none, which means anywhere.
func keptFolders() []string {
	if !inContainer() {
		return nil
	}
	keeps := []string{"/projects"}
	if src := os.Getenv("RIGROLL_SOURCE"); src != "" {
		keeps = append(keeps, src)
	}
	return keeps
}

// projectsFolder is where a git address is cloned into.
func projectsFolder() string {
	if inContainer() {
		return "/projects"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "rig-roll-projects")
}

// ownServer refuses a command that would stop or change the rig-roll that
// runs the member whose shell this is: that shell's RIGROLL_URL is its
// address. It stops mistakes, not a member that wants to get round it.
func ownServer(command string) error {
	u, err := url.Parse(os.Getenv("RIGROLL_URL"))
	if err != nil || u.Host == "" {
		return nil
	}
	// server.json is read directly: a server that does not answer now is
	// refused too.
	var si serverInfo
	if ok, _ := store.ReadJSON(infoPath(), &si); !ok || si.Addr != u.Host {
		return nil
	}
	const whose = "This shell belongs to a member of a team that this rig-roll runs, "
	if command == "key" {
		return errors.New(whose + "so rig-roll key changed nothing. Only the owner makes or replaces the key, in their own terminal. " +
			"To try the command, give a folder of your own: RIGROLL_HOME=<folder> rig-roll key")
	}
	if command == "stop" {
		return errors.New(whose + "so rig-roll did not stop it. Only the owner stops it, in their own terminal. " +
			"To stop a test server of your own, give the RIGROLL_HOME you started it with: RIGROLL_HOME=<folder> rig-roll stop")
	}
	if strings.HasPrefix(command, "server ") {
		return fmt.Errorf(whose+"so rig-roll %s changed nothing. Only the owner sets up, updates or removes a server, in their own terminal.", command)
	}
	return fmt.Errorf(whose+"so rig-roll %s changed nothing. Make or remove teams on the page, or ask your Lead. "+
		"To try the command, start a test server of your own with RIGROLL_HOME=<folder> rig-roll up --port 0, "+
		"then put the same RIGROLL_HOME=<folder> before the command.", command)
}

func stop() error {
	if err := ownServer("stop"); err != nil {
		return err
	}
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
	u := si.page() + "/"
	if len(args) > 0 {
		u += "f/" + args[0]
	}
	fmt.Println(u)
	if si.Keyed {
		fmt.Println(keyedWords)
		return nil
	}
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
	if err := ownServer(name); err != nil {
		return err
	}
	fl := flag.NewFlagSet(name, flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	project := fl.String("project", "", "")
	from := fl.String("from", "starter", "")
	fname := fl.String("name", "", "")
	withoutHooks := fl.Bool("without-hooks", false, "")
	var clone gitFlags
	if !isImport {
		clone.add(fl)
	}
	if err := fl.Parse(args); err != nil {
		return fmt.Errorf("%v\n\n%s", err, usage)
	}
	if clone != (gitFlags{}) && clone.git == "" {
		return errors.New("--branch, --token-file and --key-file go with --git ADDR.")
	}
	if *project == "" && clone.git == "" {
		return fmt.Errorf("Say which folder the factory works in: rig-roll %s --project DIR", name)
	}
	req := hub.CreateRequest{Project: *project, Name: *fname, WithoutHooks: *withoutHooks}
	if isImport {
		req.SpecDir = src
	} else if strings.ContainsAny(*from, `/\`) || *from == "." {
		req.SpecDir = *from
	} else {
		req.Template = *from
	}
	var err error
	if clone.git != "" {
		if err := clone.fill(&req); err != nil {
			return err
		}
	} else {
		// The project folder need not exist yet; a relative one is from here.
		if !strings.HasPrefix(req.Project, "~") {
			abs, err := filepath.Abs(req.Project)
			if err != nil {
				return err
			}
			req.Project = abs
		}
		if req.Project, _, err = hub.Folder(req.Project); err != nil {
			return err
		}
	}
	if req.SpecDir != "" {
		if req.SpecDir, err = hub.CheckDir(req.SpecDir); err != nil {
			return err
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
		stopClones := stopOnInterrupt(h, req.Git != "")
		res, err := h.Create(req)
		stopClones()
		h.Close()
		if err != nil {
			return err
		}
		out = *res
	}
	fmt.Printf("Made the factory %q (%s) on %s.\n", req.Name, out.ID, out.Project)
	if out.Reused {
		fmt.Println("The folder already had a factory definition in .rig-roll/factory; it is used as it is.")
	}
	for _, d := range out.Dropped {
		fmt.Println("Left out:", d)
	}
	for _, n := range out.Notes {
		fmt.Println(n)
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

// --- a whole team to one file and back ---

// words reads a command's plain words and its flags, in any order.
func words(fl *flag.FlagSet, args []string, n int, use string) ([]string, error) {
	fl.SetOutput(io.Discard)
	var plain []string
	for {
		if err := fl.Parse(args); err != nil {
			return nil, errors.New("Use: " + use)
		}
		if fl.NArg() == 0 {
			break
		}
		plain, args = append(plain, fl.Arg(0)), fl.Args()[1:]
	}
	if len(plain) != n {
		return nil, errors.New("Use: " + use)
	}
	return plain, nil
}

// changingServer is the running server that a command which changes teams
// goes through, or nil when none runs.
func changingServer() (*serverInfo, error) {
	if si, ok := running(); ok {
		return si, nil
	}
	var si serverInfo
	if ok, _ := store.ReadJSON(infoPath(), &si); ok && si.PID > 0 && platform.Alive(si.PID) {
		return nil, fmt.Errorf("rig-roll seems to be running (process %d) but does not answer, so nothing was done. Try again, or stop it first with: rig-roll stop", si.PID)
	}
	return nil, nil
}

func saveCmd(args []string) error {
	fl := flag.NewFlagSet("save", flag.ContinueOnError)
	move := fl.Bool("move", false, "")
	in, err := words(fl, args, 2, "rig-roll save ID FILE [--move]")
	if err != nil {
		return err
	}
	if *move {
		if err := ownServer("save --move"); err != nil {
			return err
		}
	}
	id := in[0]
	file, err := filepath.Abs(in[1])
	if err != nil {
		return err
	}
	si, err := changingServer()
	if err != nil {
		return err
	}
	start := time.Now()
	out := &hub.SavedTeam{}
	if si != nil {
		err = call(si, "POST", "/api/save", map[string]any{"id": id, "file": file, "move": *move}, out)
	} else {
		var h *hub.Hub
		if h, err = newHub(""); err == nil {
			out, err = h.SaveTeam(id, file, *move)
		}
	}
	if err != nil {
		return err
	}
	fmt.Printf("Saved %s to %s (%.1f MB in %s).\n", out.ID, out.File, float64(out.Bytes)/1e6, time.Since(start).Round(100*time.Millisecond))
	for _, w := range out.Warnings {
		fmt.Println(w)
	}
	fmt.Println("Sign-ins and keys are not in the file. It holds everything the team wrote, so only you can read it.")
	if out.Held {
		fmt.Printf("The team is held here now and does no work. To let it work here again: rig-roll release %s\n", out.ID)
	}
	return nil
}

func restoreCmd(args []string) error {
	const use = "rig-roll restore FILE --project DIR [--go]"
	fl := flag.NewFlagSet("restore", flag.ContinueOnError)
	project := fl.String("project", "", "")
	goOn := fl.Bool("go", false, "")
	in, err := words(fl, args, 1, use)
	if err != nil || *project == "" {
		return errors.New("Use: " + use)
	}
	if err := ownServer("restore"); err != nil {
		return err
	}
	file, err := filepath.Abs(in[0])
	if err != nil {
		return err
	}
	dir := *project
	if !strings.HasPrefix(dir, "~") { // the hub reads ~ itself
		if dir, err = filepath.Abs(dir); err != nil {
			return err
		}
	}
	si, err := changingServer()
	if err != nil {
		return err
	}
	out := &hub.RestoredTeam{}
	if si != nil {
		err = call(si, "POST", "/api/restore", map[string]any{"file": file, "project": dir, "go": *goOn}, out)
	} else {
		var h *hub.Hub
		if h, err = newHub(""); err == nil {
			out, err = h.RestoreTeam(file, dir, *goOn)
		}
	}
	if err != nil {
		return err
	}
	fmt.Printf("Restored the team %q (%s) into %s.\n", out.Name, out.ID, out.Project)
	for _, n := range out.Notes {
		fmt.Println(n)
	}
	who := "the model providers the team uses"
	if len(out.SignIns) > 0 {
		who = strings.Join(out.SignIns, ", ")
	}
	fmt.Printf("Pi's sign-ins and API keys are not in the file. On this computer, sign in to: %s.\n", who)
	if len(out.Packages) > 0 {
		fmt.Printf("Install again, on the team's page: %s.\n", strings.Join(out.Packages, ", "))
	}
	fmt.Println("Also not in the file: the project's git remotes, hooks and settings, and links to other teams.")
	if out.Held {
		fmt.Printf("The team is held and does no work until you run: rig-roll release %s\n", out.ID)
		fmt.Println("Release it only when the team it was saved from works no more: no lock reaches from one computer to another.")
	} else {
		fmt.Println("The team goes on now. See that the team it was saved from works no more: no lock reaches from one computer to another.")
	}
	if si == nil {
		fmt.Println("rig-roll is not running. Start it with: rig-roll up")
	}
	return nil
}

func releaseCmd(args []string) error {
	in, err := words(flag.NewFlagSet("release", flag.ContinueOnError), args, 1, "rig-roll release ID")
	if err != nil {
		return err
	}
	if err := ownServer("release"); err != nil {
		return err
	}
	si, err := changingServer()
	if err != nil {
		return err
	}
	if si != nil {
		err = call(si, "POST", "/api/release", map[string]any{"id": in[0]}, nil)
	} else {
		var h *hub.Hub
		if h, err = newHub(""); err == nil {
			err = h.Release(in[0])
		}
	}
	if err != nil {
		return err
	}
	fmt.Println(in[0], "works again. See that no other copy of this team works on the same tasks.")
	return nil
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

// logCmd prints what a team's decisions log says. It reads the file itself,
// so it works with the server stopped.
func logCmd(args []string) error {
	fl := flag.NewFlagSet("log", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	id := fl.String("team", "", "")
	if err := fl.Parse(args); err != nil {
		return fmt.Errorf("%v\nUse: rig-roll log [--team ID] [WORDS]", err)
	}
	h, err := newHub("")
	if err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	e, err := logTeam(h.Entries(), *id, dir)
	if err != nil {
		return err
	}
	q := factory.LogQuery{Words: strings.Join(fl.Args(), " ")}
	if logIDRe.MatchString(strings.TrimSpace(q.Words)) {
		q = factory.LogQuery{ID: q.Words}
	}
	out, err := factory.SearchLog(e.Project, q)
	if err != nil {
		return err
	}
	fmt.Printf("%s (%s)\n%s\n", e.Name, e.ID, out)
	return nil
}

var logIDRe = regexp.MustCompile("^[Ee]-[0-9]+$")

// logTeam is the team log reads: the one named, else the one whose project
// dir is in (the innermost), else the only one.
func logTeam(es []hub.Entry, id, dir string) (hub.Entry, error) {
	var in hub.Entry
	dir = realPath(dir)
	for _, e := range es {
		if e.ID == id {
			return e, nil
		}
		rel, err := filepath.Rel(realPath(e.Project), dir)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && len(e.Project) > len(in.Project) {
			in = e
		}
	}
	switch {
	case id != "":
		return in, fmt.Errorf("There is no factory %q. See: rig-roll list", id)
	case in.ID != "":
		return in, nil
	case len(es) == 1:
		return es[0], nil
	case len(es) == 0:
		return in, errors.New("No factories yet. Make one with: rig-roll new --project DIR")
	}
	return in, errors.New("This folder has no team. Name one with --team ID; rig-roll list shows them.")
}

// realPath is a path without symlinks, or as it is when it cannot be read.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

func remove(args []string) error {
	if err := ownServer("remove"); err != nil {
		return err
	}
	id, files := "", false
	for _, a := range args {
		switch {
		case a == "--delete-files" || a == "-delete-files":
			files = true
		case strings.HasPrefix(a, "-") || id != "":
			return errors.New("Use: rig-roll remove ID [--delete-files]")
		default:
			id = a
		}
	}
	if id == "" {
		return errors.New("Use: rig-roll remove ID [--delete-files]")
	}
	if si, ok := running(); ok {
		path := "/api/f/" + url.PathEscape(id)
		if files {
			path += "?files=delete"
		}
		var out struct{ Deleted bool }
		if err := call(si, "DELETE", path, nil, &out); err != nil {
			return err
		}
		if files && !out.Deleted {
			return fmt.Errorf("Forgot %s, but the running server is an older build that does not delete files: they are still in the project's .rig-roll folder.", id)
		}
	} else {
		var si serverInfo
		if ok, _ := store.ReadJSON(infoPath(), &si); files && ok && si.PID > 0 && platform.Alive(si.PID) {
			// Its teams may be at work in the folder.
			return fmt.Errorf("rig-roll seems to be running (process %d) but does not answer, so nothing was deleted. Try again, or stop it first with: rig-roll stop", si.PID)
		}
		h, err := newHub("")
		if err != nil {
			return err
		}
		do := h.Remove
		if files {
			do = h.RemoveWithFiles
		}
		if err := do(id); err != nil {
			return err
		}
	}
	if files {
		fmt.Println("Forgot", id, "and deleted its files. The project's own files and its git branches stay.")
	} else {
		fmt.Println("Forgot", id+". Its files in the project folder stay.")
	}
	return nil
}

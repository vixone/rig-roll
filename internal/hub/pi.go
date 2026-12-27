package hub

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun"
)

// testedPi is the Pi version rig-roll was built and checked against.
const testedPi = "1.11.0"

// minNode is the Node.js version Pi needs.
const minNode = "22.19.0"

// piPackage is the npm package that installs Pi.
const piPackage = "@earendil-works/pi-coding-agent"

// AgentDir is the Pi agent directory rig-roll owns. Members run with it
// (--agent-dir), so nothing rig-roll needs depends on the owner's own Pi
// settings, extensions or packages.
func (h *Hub) AgentDir() string { return filepath.Join(h.opt.Home, "pi-agent") }

// cleanSettings is what rig-roll writes as the agent directory's
// settings.json: Pi's plain defaults, no packages, quiet start.
const cleanSettings = `{
  "quietStartup": true,
  "defaultTools": ["read", "bash", "edit", "write", "grep", "find", "ls"]
}
`

// ensureAgentDir makes rig-roll's agent directory with plain settings. An
// existing settings.json is left alone, so the owner may change it.
func (h *Hub) ensureAgentDir() error {
	dir := h.AgentDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	p := filepath.Join(dir, "settings.json")
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return os.WriteFile(p, []byte(cleanSettings), 0o600)
	}
	return nil
}

// Setup is what the first run checks: Pi, Node.js and the login.
type Setup struct {
	Pi          string `json:"pi"`          // installed version, "" when missing
	PiOK        bool   `json:"piOk"`        // installed and not older than testedPi
	Tested      string `json:"tested"`      // testedPi
	Node        string `json:"node"`        // installed Node.js version, "" when missing
	NodeOK      bool   `json:"nodeOk"`      // at least minNode
	Install     string `json:"install"`     // the command that installs Pi
	Login       string `json:"login"`       // "linked", "own", "available" (the owner's Pi has one), "none"
	OwnerAuth   string `json:"ownerAuth"`   // the owner's own Pi login file
	AgentDir    string `json:"agentDir"`    // rig-roll's agent directory
	SignIn      string `json:"signIn"`      // the command to sign in for rig-roll alone
	Ready       bool   `json:"ready"`       // nothing is missing
	Fake        bool   `json:"fake"`        // RIGROLL_PI points at another program
	InstallBusy bool   `json:"installBusy"` // an install is running
	InstallLog  string `json:"installLog"`  // the end of the last install's output
	Projects    string `json:"projects"`    // the folder a git address is cloned into
}

var versionRE = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

func version(s string) []int {
	m := versionRE.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	out := make([]int, 3)
	for i := range out {
		out[i], _ = strconv.Atoi(m[i+1])
	}
	return out
}

// atLeast reports whether version a is b or newer.
func atLeast(a, b string) bool {
	va, vb := version(a), version(b)
	if va == nil || vb == nil {
		return false
	}
	for i := 0; i < 3; i++ {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	return true
}

func run(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ownerAuth is the login file of the owner's own Pi.
func ownerAuth() string {
	if d := os.Getenv("PI_CODING_AGENT_DIR"); d != "" {
		return filepath.Join(d, "auth.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".pi", "agent", "auth.json")
}

// CheckSetup looks at Pi, Node.js and the login.
func (h *Hub) CheckSetup() Setup {
	s := Setup{Tested: testedPi, AgentDir: h.AgentDir(), OwnerAuth: ownerAuth(), Projects: h.opt.Projects}
	cmd := pirun.Command()
	s.Fake = cmd[0] != "pi"
	if v := version(run(cmd[0], append(cmd[1:], "--version")...)); v != nil {
		s.Pi = fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2])
	}
	s.PiOK = atLeast(s.Pi, testedPi)
	if v := version(run("node", "--version")); v != nil {
		s.Node = fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2])
	}
	s.NodeOK = atLeast(s.Node, minNode)
	s.Install = "npm install -g --ignore-scripts " + piPackage
	s.SignIn = h.signIn()
	own := filepath.Join(h.AgentDir(), "auth.json")
	fi, err := os.Lstat(own)
	// A hard link is made where symlinks are not allowed.
	linked := err == nil && (fi.Mode()&os.ModeSymlink != 0 || ofs.SameFile(own, s.OwnerAuth))
	switch {
	case linked && hasLogin(own):
		s.Login = "linked"
	case !linked && err == nil && fi.Size() > 2:
		s.Login = "own"
	default:
		s.Login = "none"
		if hasLogin(s.OwnerAuth) {
			s.Login = "available"
		}
	}
	if s.Fake {
		s.Login = "own"
	}
	h.imu.Lock()
	s.InstallBusy, s.InstallLog = h.installing, h.installLog
	h.imu.Unlock()
	s.Ready = s.PiOK && (s.Login == "linked" || s.Login == "own" || envKey() || modelsKey(h.AgentDir()))
	return s
}

// hasLogin reports whether a login file, followed through a link, holds one:
// signing out leaves "{}".
func hasLogin(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Size() > 2
}

// envKey reports whether a provider key is in the server's environment,
// which Pi also signs in with.
func envKey() bool {
	for _, k := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY"} {
		if os.Getenv(k) != "" {
			return true
		}
	}
	return false
}

func (h *Hub) signIn() string {
	return signInCommand(h.AgentDir(), os.Getenv("RIGROLL_DOCKER") == "1")
}

// signInCommand is the command that signs Pi in for rig-roll alone. In the
// Docker image it runs inside the container, from the folder of the
// compose file on the owner's computer.
func signInCommand(agentDir string, container bool) string {
	c := "pi --agent-dir " + quote(agentDir) + "   (then type /login)"
	if container {
		c = "docker compose exec -it rig-roll " + c
	}
	return c
}

func quote(p string) string {
	if strings.ContainsAny(p, " '\"") {
		return strconv.Quote(p)
	}
	return p
}

// LinkLogin makes rig-roll's members use the owner's own Pi login. The file
// is linked, not copied, so tokens live in one place; Pi locks the resolved
// file, so refreshes from both directories are safe.
func (h *Hub) LinkLogin() error {
	src := ownerAuth()
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("There is no Pi login at %s to use.", src)
	}
	if err := h.ensureAgentDir(); err != nil {
		return err
	}
	dst := filepath.Join(h.AgentDir(), "auth.json")
	if fi, err := os.Lstat(dst); err == nil {
		if fi.Mode()&os.ModeSymlink == 0 && fi.Size() > 2 {
			return fmt.Errorf("rig-roll already has its own login in %s. Remove that file first if you want to use your Pi login instead.", dst)
		}
		os.Remove(dst)
	}
	if err := os.Symlink(src, dst); err != nil {
		return fmt.Errorf("The login could not be linked (%v). Sign in for rig-roll instead: %s", err, h.signIn())
	}
	return nil
}

// InstallPi runs the npm command that installs Pi, in the background.
func (h *Hub) InstallPi() error {
	if _, err := exec.LookPath("npm"); err != nil {
		return fmt.Errorf("npm is not installed. Install Node.js %s or newer first (https://nodejs.org), then try again.", minNode)
	}
	h.imu.Lock()
	defer h.imu.Unlock()
	if h.installing {
		return errors.New("Pi is already being installed.")
	}
	h.installing, h.installLog = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		out, err := exec.CommandContext(ctx, "npm", "install", "-g", "--ignore-scripts", piPackage).CombinedOutput()
		text := strings.TrimSpace(string(out))
		if len(text) > 3000 {
			text = strings.ToValidUTF8(text[len(text)-3000:], "")
		}
		if err != nil {
			text += "\n\nThe install failed: " + err.Error()
			if strings.Contains(text, "EACCES") {
				text += "\nnpm may need a folder you can write to; see https://docs.npmjs.com/resolving-eacces-permissions-errors-when-installing-packages-globally"
			}
		}
		h.imu.Lock()
		h.installing, h.installLog = false, text
		h.imu.Unlock()
		h.notify()
	}()
	return nil
}

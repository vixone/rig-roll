package hub

import (
	"bytes"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"rigroll/internal/platform"
	"rigroll/internal/worktree"
)

// A new factory can start from a git address: the repository is cloned into
// the projects folder, and a token or deploy key for it is kept in rig-roll's
// home folder, under keys/<factory id>/.

// GitSource is the git address a new factory is cloned from, in place of a
// project folder, with what a private repository needs.
type GitSource struct {
	Git       string `json:"git,omitempty"`
	Branch    string `json:"branch,omitempty"`
	Token     string `json:"token,omitempty"`     // https
	DeployKey string `json:"deployKey,omitempty"` // ssh: the key itself
	// SendTo turns "Send merged work to" on for the new team: a branch at
	// the address. Empty, as it is unless the owner names one, is off.
	SendTo string `json:"sendTo,omitempty"`
}

// CloneTarget is the folder address would be cloned into, or why it cannot be.
func (h *Hub) CloneTarget(address string) (worktree.Address, string, error) {
	a, err := worktree.ParseAddress(address)
	if err != nil {
		return a, "", err
	}
	if h.opt.Projects == "" {
		return a, "", errors.New("This rig-roll has no folder to clone into.")
	}
	dir, err := filepath.Abs(filepath.Join(h.opt.Projects, a.Name))
	if err != nil {
		return a, "", err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return a, dir, h.targetFreeLocked(dir)
}

// targetFreeLocked says why nothing can be cloned into dir, or nil. The
// caller holds h.mu.
func (h *Hub) targetFreeLocked(dir string) error {
	if h.cloning[dir] {
		return fmt.Errorf("A repository is being cloned into %s just now. Wait until that is done.", dir)
	}
	if err := h.freeLocked(dir); err != nil {
		return err
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s is there already, so nothing is cloned and it stays as it is. Make the team on it as a project folder, or move it away.", dir)
	}
	return nil
}

// cloningLocked refuses a team on a folder a clone is filling, since a failed
// clone takes that folder away. The caller holds h.mu.
func (h *Hub) cloningLocked(project string) error {
	for dir := range h.cloning {
		if worktree.SamePath(dir, project) || worktree.Inside(dir, project) {
			return fmt.Errorf("rig-roll is cloning into %s just now. Try again when that is done.", dir)
		}
	}
	return nil
}

// StopClones stops every clone under way, which then leaves nothing, and
// starts no new one.
func (h *Hub) StopClones() {
	h.mu.Lock()
	h.closing = true
	h.mu.Unlock()
	h.cancel()
}

// reserve makes the empty folder a clone fills. done ends the reservation,
// and after a failure takes away the folder and a projects folder made for it.
func (h *Hub) reserve(dir string) (done func(failed bool), err error) {
	h.cmu.Lock() // no factory is being made on the folder meanwhile
	defer h.cmu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closing {
		return nil, errors.New("rig-roll is stopping. Make the factory once it runs again.")
	}
	if err := h.targetFreeLocked(dir); err != nil {
		return nil, err
	}
	root := filepath.Dir(dir)
	_, statErr := os.Stat(root)
	ours := errors.Is(statErr, fs.ErrNotExist)
	drop := func() {
		if ours {
			os.Remove(root) // only an empty folder goes
		}
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("The projects folder %s could not be made: %v", root, err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		drop()
		return nil, fmt.Errorf("The folder %s could not be made: %v", dir, err)
	}
	h.cloning[dir] = true
	h.clones.Add(1)
	return func(failed bool) {
		if failed {
			platform.DeleteFolder(dir)
			drop()
		}
		h.mu.Lock()
		delete(h.cloning, dir)
		h.mu.Unlock()
		h.clones.Done()
	}, nil
}

// createFromGit clones req.Git and makes the factory on the clone. After a
// failure nothing of the clone, the team or the key is left.
func (h *Hub) createFromGit(req CreateRequest) (_ *Created, failed error) {
	// What can be refused without the clone is refused before it.
	req.Name, req.Branch = strings.TrimSpace(req.Name), strings.TrimSpace(req.Branch)
	if req.Name == "" {
		return nil, errors.New("Give the factory a name.")
	}
	if strings.TrimSpace(req.Project) != "" {
		return nil, errors.New("Give a project folder or a git address, not both.")
	}
	a, dir, err := h.CloneTarget(req.Git)
	if err != nil {
		return nil, err
	}
	req.Git = a.URL
	if strings.HasPrefix(req.Branch, "-") || strings.ContainsFunc(req.Branch, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return nil, fmt.Errorf("%q is not a branch name.", req.Branch)
	}
	if req.SendTo = strings.TrimSpace(req.SendTo); req.SendTo != "" {
		if err := worktree.CheckBranchName(req.SendTo); err != nil {
			return nil, err
		}
	}
	secretName, secret, err := gitSecret(a, req.GitSource)
	if err != nil {
		return nil, err
	}
	src, err := h.source(req)
	if err != nil {
		return nil, err
	}
	if err := checkImport(src, req.WithoutHooks); err != nil {
		return nil, err
	}

	done, err := h.reserve(dir)
	if err != nil {
		return nil, err
	}
	defer func() { done(failed != nil) }()

	// The key waits under a name with this process's number until the factory
	// has its id (sweepKeys clears up after a process that died).
	var acc worktree.Access
	stage := ""
	if secret != nil {
		keys, err := filepath.Abs(h.keysDir())
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(keys, 0o700); err != nil {
			return nil, fmt.Errorf("The key could not be kept: %v", err)
		}
		os.Chmod(keys, 0o700)
		if stage, err = os.MkdirTemp(keys, fmt.Sprintf(".new-%d-", os.Getpid())); err != nil {
			return nil, fmt.Errorf("The key could not be kept: %v", err)
		}
		defer os.RemoveAll(stage) // nothing is left there once it has its place
		file := filepath.Join(stage, secretName)
		if err := os.WriteFile(file, secret, 0o600); err != nil {
			return nil, fmt.Errorf("The key could not be kept: %v", err)
		}
		if a.SSH {
			acc = worktree.Access{KeyFile: file, KnownHosts: filepath.Join(stage, "known_hosts")}
		} else {
			acc = worktree.Access{TokenFile: file}
		}
	}
	if err := worktree.Clone(h.ctx, a, req.Branch, dir, acc); err != nil {
		return nil, err
	}

	h.cmu.Lock()
	defer h.cmu.Unlock()
	req.Project = dir
	out, err := h.create(req, true)
	if err != nil {
		return nil, err
	}
	if stage != "" {
		kept := filepath.Join(h.keysDir(), out.ID)
		os.RemoveAll(kept)
		if err := os.Rename(stage, kept); err != nil {
			out.Notes = append(out.Notes, fmt.Sprintf("The team was made, but its git key could not be kept: %v.", err))
		}
	}
	if req.SendTo != "" { // after the key has its place
		if f := h.Factory(out.ID); f != nil {
			if _, err := f.SetSendTo(req.SendTo); err != nil {
				out.Notes = append(out.Notes, "The team was made, but sending merged work was not turned on: "+err.Error())
			}
		}
	}
	return out, nil
}

// gitSecret checks the token or key given for a, and names the file it is
// kept in. Its errors never repeat it.
func gitSecret(a worktree.Address, from GitSource) (name string, data []byte, err error) {
	token, key := strings.TrimSpace(from.Token), strings.TrimSpace(from.DeployKey)
	switch {
	case a.SSH && token != "":
		return "", nil, errors.New("An access token goes with an https address. For ssh, give a deploy key.")
	case !a.SSH && key != "":
		return "", nil, errors.New("A deploy key goes with an ssh address. For https, give an access token.")
	case token != "":
		if strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
			return "", nil, errors.New("The access token must be one line with no spaces.")
		}
		return "token", []byte(token), nil
	case key == "":
		return "", nil, nil
	}
	data = []byte(strings.ReplaceAll(key, "\r\n", "\n") + "\n")
	b, _ := pem.Decode(data)
	if b == nil || !strings.HasSuffix(b.Type, "PRIVATE KEY") {
		return "", nil, errors.New("That is not a private key. Give the private half of the deploy key: the file without .pub.")
	}
	plain, openssh := bytes.CutPrefix(b.Bytes, []byte("openssh-key-v1\x00"))
	if strings.HasPrefix(b.Type, "ENCRYPTED") || strings.Contains(b.Headers["Proc-Type"], "ENCRYPTED") ||
		openssh && !bytes.HasPrefix(plain, []byte("\x00\x00\x00\x04none")) {
		return "", nil, errors.New("This key has a passphrase, which rig-roll cannot type. Make a deploy key without one: ssh-keygen -t ed25519 -N \"\" -f deploy-key")
	}
	return "deploy-key", data, nil
}

func (h *Hub) keysDir() string { return filepath.Join(h.opt.Home, "keys") }

// sweepKeys removes the keys staged by a clone whose process has died. It
// runs at Start, when no clone of this process is under way.
func (h *Hub) sweepKeys() {
	staged, _ := filepath.Glob(filepath.Join(h.keysDir(), ".new-*"))
	for _, d := range staged {
		pid, err := strconv.Atoi(strings.Split(filepath.Base(d), "-")[1])
		if err == nil && (pid == os.Getpid() || !platform.Alive(pid)) {
			os.RemoveAll(d)
		}
	}
}

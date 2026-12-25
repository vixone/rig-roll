package hub

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"rigroll/internal/worktree"
)

// SetGitKey keeps a new token or deploy key for a team's git address, in
// place of the one it had, and has what waits there sent again.
func (h *Hub) SetGitKey(id string, from GitSource) error {
	f := h.Factory(id)
	if f == nil {
		return errors.New("There is no such team.")
	}
	v := f.SendTo()
	if v.Address == "" {
		return errors.New(v.Cannot)
	}
	a, err := worktree.ParseAddress(v.Address)
	if err != nil {
		return err
	}
	name, data, err := gitSecret(a, from)
	if err != nil {
		return err
	}
	if data == nil {
		return errors.New("Give the new access token or deploy key.")
	}
	keys := h.keysDir()
	dir := filepath.Join(keys, id)
	keep := func() error {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		os.Chmod(keys, 0o700)
		// The file is made readable only by the owner, and takes the old
		// one's place in one step.
		tmp, err := os.CreateTemp(dir, ".new-*")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name()) // nothing is there once it has its place
		_, err = tmp.Write(data)
		if err = errors.Join(err, tmp.Close()); err != nil {
			return err
		}
		return os.Rename(tmp.Name(), filepath.Join(dir, name))
	}
	if err := keep(); err != nil {
		return fmt.Errorf("The key could not be kept: %v.", err)
	}
	f.KeyKept()
	return nil
}

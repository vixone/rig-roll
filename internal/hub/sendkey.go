package hub

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"rigroll/internal/store"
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
		// The file is readable only by the owner, and takes the old one's
		// place in one step.
		return store.WriteFile(filepath.Join(dir, name), data)
	}
	if err := keep(); err != nil {
		return fmt.Errorf("The key could not be kept: %v.", err)
	}
	f.KeyKept()
	return nil
}

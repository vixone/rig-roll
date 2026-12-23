package hub

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Folder is Folder for a new factory: a hub that keeps only some folders, as
// rig-roll in Docker does, refuses every other.
func (h *Hub) Folder(p string) (dir string, isNew bool, err error) {
	dir, isNew, err = Folder(p)
	if err != nil || len(h.opt.Keeps) == 0 || h.keeps(dir) {
		return dir, isNew, err
	}
	return "", false, fmt.Errorf("%s cannot be used: rig-roll runs in Docker, and a factory's folder must be under %s.", dir, strings.Join(h.opt.Keeps, " or "))
}

// keeps says dir is in a kept folder, both as it is spelled and where its
// symlinks lead.
func (h *Hub) keeps(dir string) bool {
	real, err := resolve(dir)
	if err != nil {
		return false // a symlink that leads nowhere
	}
	named, led := false, false
	for _, root := range h.opt.Keeps {
		named = named || within(root, dir)
		if r, err := resolve(root); err == nil {
			led = led || within(r, real)
		}
	}
	return named && led
}

// within says p is root or is in it.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && filepath.IsLocal(rel)
}

// resolve is p with the symlinks of the part of it that is there followed.
func resolve(p string) (string, error) {
	rest := ""
	for {
		if _, err := os.Lstat(p); err == nil || p == filepath.Dir(p) {
			real, err := filepath.EvalSymlinks(p)
			return filepath.Join(real, rest), err
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = filepath.Dir(p)
	}
}

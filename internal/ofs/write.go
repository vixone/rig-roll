package ofs

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Write copies an immutable OFS revision to a fresh directory. The result is
// validated as Load does, by the version the folder declares.
func Write(src, dst, revision string) (*Factory, error) {
	if dst == "" {
		return nil, fmt.Errorf("provide a destination directory")
	}
	dst, err := filepath.Abs(dst)
	if err != nil {
		return nil, err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(dst))
	if err != nil {
		return nil, err
	}
	parent, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	return WriteAt(src, parent, filepath.Base(dst), revision)
}

// WriteAt is Write with a destination parent already opened by the caller.
// Writes and cleanup stay under that directory even if its path moves.
func WriteAt(src string, parent *os.Root, name, revision string) (*Factory, error) {
	if name != filepath.Base(name) || name == "." || name == ".." || !filepath.IsLocal(name) {
		return nil, fmt.Errorf("provide a single export directory name")
	}
	sourceInfo, err := os.Lstat(src)
	if err != nil {
		return nil, err
	}
	if !sourceInfo.IsDir() {
		return nil, fmt.Errorf("the source must be a directory, not a symlink")
	}
	for dir := parent.Name(); ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		if os.SameFile(sourceInfo, info) {
			return nil, fmt.Errorf("the destination must be outside the source tree")
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	root, err := os.OpenRoot(src)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := parent.Mkdir(name, 0o700); err != nil {
		return nil, err
	}
	dest, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	defer dest.Close()
	created, err := dest.Stat(".")
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			if current, err := parent.Lstat(name); err == nil && os.SameFile(created, current) {
				parent.RemoveAll(name)
			}
		}
	}()
	if err := copyTree(root.FS(), dest); err != nil {
		return nil, err
	}
	readBack := func() (*Factory, error) {
		current, err := os.Lstat(dest.Name())
		if err != nil || !os.SameFile(created, current) {
			return nil, fmt.Errorf("the export directory moved during writing")
		}
		return Load(dest.Name())
	}
	f, err := readBack()
	if err != nil {
		return nil, err
	}
	if f.Revision != revision {
		return nil, fmt.Errorf("the copy does not match the registered revision")
	}
	keep = true
	return f, nil
}

func copyTree(src fs.FS, dst *os.Root) error {
	return fs.WalkDir(src, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == "." {
			return err
		}
		name, err := filepath.Localize(path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return dst.Mkdir(name, 0o700)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%q is not a regular file", path)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		in, err := src.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := dst.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		if err == nil {
			err = out.Chmod(0o600 | info.Mode().Perm()&0o111)
		}
		closeErr := out.Close()
		if err != nil {
			return err
		}
		return closeErr
	})
}

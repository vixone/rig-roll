package ofs

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// WorkerPromptEdit replaces the Markdown body of one worker, leaving its
// frontmatter and every other file alone. An empty prompt clears the body.
type WorkerPromptEdit struct {
	Worker string `json:"worker"`
	Prompt string `json:"prompt"`
}

// Write copies an immutable OFS revision to a fresh directory, optionally
// editing a worker prompt in the copy. The result is validated as OFS 0.1.
func Write(src, dst, revision string, edit *WorkerPromptEdit) (*Factory, error) {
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
	return WriteAt(src, parent, filepath.Base(dst), revision, edit)
}

// WriteAt is Write with a destination parent already opened by the caller.
// Writes and cleanup stay under that directory even if its path moves.
func WriteAt(src string, parent *os.Root, name, revision string, edit *WorkerPromptEdit) (*Factory, error) {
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
	if edit != nil {
		if f.Workers[edit.Worker] == nil {
			return nil, fmt.Errorf("unknown worker %q", edit.Worker)
		}
		if err := writeWorkerPrompt(dest, *edit); err != nil {
			return nil, err
		}
		f, err = readBack()
		if err != nil {
			return nil, err
		}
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

func writeWorkerPrompt(root *os.Root, edit WorkerPromptEdit) error {
	file := filepath.FromSlash(workerFile(edit.Worker))
	data, err := root.ReadFile(file)
	if err != nil {
		return err
	}
	// The loader already validated the fences. Find the end of the second
	// one without normalizing the original YAML or its line endings.
	source := string(data)
	for start := 0; start < len(source); {
		end := start + strings.IndexAny(source[start:], "\r\n")
		if end < start {
			end = len(source)
		}
		next := end
		if strings.HasPrefix(source[end:], "\r\n") {
			next += 2
		} else if end < len(source) {
			next++
		}
		if start > 0 && source[start:end] == "---" {
			prefix := source[:next]
			if end == next && edit.Prompt != "" {
				prefix += "\n"
			}
			return root.WriteFile(file, []byte(prefix+edit.Prompt), 0o600)
		}
		start = next
	}
	return fmt.Errorf("worker %q has no closing frontmatter fence", edit.Worker)
}

package platform

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// DeleteFolder deletes a folder, also one that holds read-only folders, and
// says what kept it from it.
func DeleteFolder(folder string) error {
	err := os.RemoveAll(folder)
	for try := 0; try < 3; try++ {
		if _, serr := os.Lstat(folder); errors.Is(serr, fs.ErrNotExist) {
			return nil
		}
		// Folders without write permission (Go's module cache has them), or
		// a request that was still writing when its program stopped.
		filepath.WalkDir(folder, func(p string, d fs.DirEntry, werr error) error {
			if werr == nil && d.IsDir() {
				os.Chmod(p, 0o700)
			}
			return nil
		})
		time.Sleep(50 * time.Millisecond)
		err = os.RemoveAll(folder)
	}
	return err
}

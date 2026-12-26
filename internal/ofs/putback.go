package ofs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// writeFile writes a file of the live definition; a test makes it fail.
var writeFile = os.WriteFile

// putBack makes each file under root hold what want has for it again, where
// nil is a file that was not there. It tries them all and returns those that
// do not end up so, with the first reason. A write that failed but left the
// file as wanted does not count.
func putBack(root string, want map[string][]byte) (left []string, why error) {
	for _, rel := range slices.Sorted(maps.Keys(want)) {
		p, b := filepath.Join(root, filepath.FromSlash(rel)), want[rel]
		var err error
		if b == nil {
			if err = os.Remove(p); errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		} else if err = writeFile(p, b, 0o644); err != nil {
			if now, rerr := os.ReadFile(p); rerr == nil && bytes.Equal(now, b) {
				err = nil
			}
		}
		if err != nil {
			left = append(left, rel)
			if why == nil {
				why = err
			}
		}
	}
	return left, why
}

// afterFailure puts the files back and says how that went: NothingChanged,
// or which files are left changed and where the old ones are kept.
func afterFailure(root string, want map[string][]byte, kept string) string {
	left, _ := putBack(root, want)
	if len(left) == 0 {
		return NothingChanged
	}
	return fmt.Sprintf("These files could not be put back and are left changed: %s. The files of before the update are kept in %s.", strings.Join(left, ", "), kept)
}

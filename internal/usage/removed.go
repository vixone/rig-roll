package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rigroll/internal/store"
)

// A session file that is deleted leaves its summary behind, so that no
// figure changes: what was spent, when, on which tools. The summary has the
// name of its session file, not only the session's id: a conversation that
// is started again under the same id has a file and a summary of its own.

// ErrRemoved is given for a conversation of which only the summary is left.
var ErrRemoved = errors.New("This conversation's text was removed 30 days after its task was done. What it cost still counts.")

// Keep writes the summary of the session file at path to the folder to. It
// is called before the file is deleted: after an error it must stay.
func Keep(path, to string) error {
	name := filepath.Base(path)
	if SessionID(name) == "" {
		return nil // not a session: it has no figures
	}
	f := summarise(path)
	if f == nil {
		return fmt.Errorf("%s could not be read, so its cost cannot be kept", name)
	}
	return store.WriteJSON(filepath.Join(to, strings.TrimSuffix(name, ".jsonl")+".json"), f.sum)
}

// sessionOf is the name of the session file a summary is of.
func sessionOf(summary string) string {
	if s, ok := strings.CutSuffix(summary, ".json"); ok {
		return s + ".jsonl"
	}
	return ""
}

// removed lists the summaries of deleted files.
func (x *Index) removed() []os.DirEntry {
	if x.Removed == "" {
		return nil
	}
	entries, _ := os.ReadDir(x.Removed)
	return entries
}

// readRemoved reads the summary of a session file that is gone, by the
// file's name, or nil.
func (x *Index) readRemoved(name string) *file {
	if x.Removed == "" {
		return nil
	}
	path := filepath.Join(x.Removed, strings.TrimSuffix(name, ".jsonl")+".json")
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	b, err := os.ReadFile(path)
	s := &Session{}
	if err != nil || json.Unmarshal(b, s) != nil {
		return nil
	}
	return &file{size: info.Size(), changed: info.ModTime(), sum: s}
}

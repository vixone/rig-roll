package fake

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The extensions given with -e do here what their "// fakepi:" lines say:
//
//	tools a b             brings these tools
//	broken                does not load: Pi ends over it at start
//	broken-with-session   the same, but only in a Pi that keeps a session
//	confirm               asks the person at the screen before each answer
//	compacts              cuts a turn off to shorten the session
//	errors                fails while a turn runs
//	dies                  takes Pi down while a turn runs
type extension struct {
	path  string
	marks map[string]bool
	tools []string
}

var (
	extensions []extension
	answers    = make(chan bool, 1) // was the question turned down
)

// loadExtensions reads the marks; with own-probe.ts among them it says which
// tools the others brought, as that file does in Pi.
func loadExtensions(args []string) {
	probe := false
	for i := 0; i+1 < len(args); i++ {
		if args[i] != "-e" {
			continue
		}
		e := extension{path: args[i+1], marks: map[string]bool{}}
		probe = probe || filepath.Base(e.path) == "own-probe.ts"
		raw, err := os.ReadFile(e.path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if words, ok := strings.CutPrefix(strings.TrimSpace(line), "// fakepi: "); ok {
				f := strings.Fields(words)
				e.marks[f[0]] = true
				if f[0] == "tools" {
					e.tools = f[1:]
				}
			}
		}
		if e.marks["broken"] || e.marks["broken-with-session"] && !slices.Contains(args, "--no-session") {
			fmt.Fprintf(os.Stderr, "Error: Failed to load extension %q: broken on purpose\n", e.path)
			os.Exit(1)
		}
		extensions = append(extensions, e)
	}
	if !probe {
		return
	}
	tools := []map[string]string{{"name": "read", "path": ""}}
	for _, e := range extensions {
		for _, t := range e.tools {
			tools = append(tools, map[string]string{"name": t, "path": e.path})
		}
	}
	b, _ := json.Marshal(tools)
	emit(map[string]any{"type": "extension_ui_request", "id": "probe", "method": "notify", "message": "rigroll-probe:" + string(b)})
}

func marked(mark string) string {
	for _, e := range extensions {
		if e.marks[mark] {
			return e.path
		}
	}
	return ""
}

// extensionsAct is what they do in a turn; it reports whether one cut it off.
func extensionsAct() (cut bool) {
	if p := marked("dies"); p != "" {
		fmt.Fprintf(os.Stderr, "TypeError: boom\n    at %s:1:1\n", p)
		os.Exit(1)
	}
	if p := marked("errors"); p != "" {
		emit(map[string]any{"type": "extension_error", "extensionPath": p, "event": "turn_start", "error": "boom on purpose"})
	}
	if marked("confirm") != "" {
		emit(map[string]any{"type": "extension_ui_request", "id": "ext-ask", "method": "confirm", "title": "Sure?", "message": "Go on?"})
		select {
		case <-answers:
		case <-time.After(time.Hour): // nobody answered: the member hangs
		}
	}
	return marked("compacts") != ""
}

// extensionsAfter is what Pi says after a turn one of them cut off.
func extensionsAfter() {
	if marked("compacts") == "" {
		return
	}
	emit(map[string]any{"type": "compaction_start", "reason": "manual"})
	emit(map[string]any{"type": "compaction_end", "reason": "manual"})
}

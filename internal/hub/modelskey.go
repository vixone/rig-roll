package hub

// A provider the owner added in Pi's models.json signs in with its own key
// there (T-183). Pi offers such a provider only when it has one.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Pi's utils/json.js: models.json may hold // comments and trailing commas.
var (
	jsonComment = regexp.MustCompile(`"(?:\\.|[^"\\])*"|//[^\n]*`)
	jsonComma   = regexp.MustCompile(`"(?:\\.|[^"\\])*"|,\s*[}\]]`)
)

// modelsKey reports whether a provider in agentDir's models.json has a key.
// A key is text, "$NAME" from the environment, or "!command".
// shortcut: a "!command" counts without running it; if it fails, the task
// that needs it says so.
func modelsKey(agentDir string) bool {
	b, err := os.ReadFile(filepath.Join(agentDir, "models.json"))
	if err != nil {
		return false
	}
	keepText := func(cut func(string) string) func([]byte) []byte {
		return func(m []byte) []byte {
			if m[0] == '"' {
				return m
			}
			return []byte(cut(string(m)))
		}
	}
	b = jsonComment.ReplaceAllFunc(bytes.TrimPrefix(b, []byte("\ufeff")), keepText(func(string) string { return "" }))
	b = jsonComma.ReplaceAllFunc(b, keepText(func(m string) string { return m[1:] }))
	var f struct {
		Providers map[string]struct {
			APIKey string `json:"apiKey"`
		} `json:"providers"`
	}
	if json.Unmarshal(b, &f) != nil {
		return false
	}
	for _, p := range f.Providers {
		if strings.HasPrefix(p.APIKey, "!") || os.Expand(p.APIKey, os.Getenv) != "" {
			return true
		}
	}
	return false
}

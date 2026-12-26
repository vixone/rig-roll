package offered

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Own lists what the owner's Pi loads for every project: packages of each
// kind with their extensions only, and the extensions folder, but nothing
// rig-roll offers itself.
func TestOwnListsWhatTheOwnersPiLoads(t *testing.T) {
	pi, local := t.TempDir(), t.TempDir()
	write := func(path, text string) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	npm := filepath.Join(pi, "npm", "node_modules")
	write(filepath.Join(npm, "@me", "tail", "package.json"), `{"name":"@me/tail","version":"1.2.0","pi":{"extensions":["./ext"],"skills":["./skills"]}}`)
	write(filepath.Join(npm, "@me", "tail", "ext", "a.ts"), "")
	write(filepath.Join(npm, "@me", "tail", "skills", "s", "SKILL.md"), "")
	write(filepath.Join(npm, "pi-web-access", "package.json"), `{"name":"pi-web-access","pi":{"extensions":["./index.ts"]}}`)
	write(filepath.Join(npm, "pi-web-access", "index.ts"), "")
	write(filepath.Join(npm, "only-skills", "package.json"), `{"name":"only-skills","pi":{"skills":["./skills"]}}`)
	write(filepath.Join(npm, "off", "extensions", "x.ts"), "")
	write(filepath.Join(pi, "git", "github.com", "me", "kit", "extensions", "one.ts"), "")
	write(filepath.Join(pi, "git", "github.com", "me", "kit", "extensions", "two", "index.ts"), "")
	write(filepath.Join(local, "extensions", "one.ts"), "")
	write(filepath.Join(local, "extensions", "no.ts"), "")
	write(filepath.Join(pi, "extensions", "mine.ts"), "")
	write(filepath.Join(pi, "extensions", "dir", "index.js"), "")
	write(filepath.Join(pi, "extensions", "switched-off.ts"), "")
	write(filepath.Join(pi, "extensions", "notes.md"), "")
	write(filepath.Join(pi, "settings.json"), `{"extensions":["-extensions/switched-off.ts"],"packages":[
		"npm:@me/tail@^1", "npm:pi-web-access", "npm:only-skills", {"source":"npm:off","extensions":[]},
		"git:github.com/me/kit@v2", "npm:not-installed",
		{"source":"`+local+`","extensions":["!no.ts"]}]}`)

	var got []string
	for _, e := range Own(pi) {
		var files []string
		for _, f := range e.Files {
			rel, _ := filepath.Rel(e.Root, f)
			files = append(files, rel)
		}
		got = append(got, e.Name+" "+e.ID+" ["+strings.Join(files, " ")+"] "+e.From)
	}
	want := []string{
		"tail npm:@me/tail [ext/a.ts] npm:@me/tail 1.2.0 · from your Pi",
		"kit git:github.com/me/kit [extensions/one.ts extensions/two/index.ts] git:github.com/me/kit · from your Pi",
		filepath.Base(local) + " " + local + " [extensions/one.ts] " + local + " · a folder your Pi loads",
		"dir " + filepath.Join(pi, "extensions", "dir") + " [index.js] your Pi's extensions folder",
		"mine " + filepath.Join(pi, "extensions", "mine.ts") + " [.] your Pi's extensions folder",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

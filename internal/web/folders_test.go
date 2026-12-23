package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rigroll/internal/builder"
)

func (e *env) folders(path string, browse bool) folderList {
	e.t.Helper()
	resp, b := e.do("POST", "/api/folders", e.origin(), map[string]any{"path": path, "browse": browse}, nil)
	if resp.StatusCode != 200 {
		e.t.Fatalf("folders: %d %s", resp.StatusCode, b)
	}
	var out folderList
	json.Unmarshal(b, &out)
	return out
}

func TestTheFolderListGivesFolderNamesOnly(t *testing.T) {
	e := start(t)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "alpha"), 0o755)
	os.MkdirAll(filepath.Join(dir, ".hidden"), 0o755)
	os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("the secret"), 0o644)
	os.Symlink(filepath.Join(dir, "alpha"), filepath.Join(dir, "beta"))
	os.Symlink(filepath.Join(dir, "secret.txt"), filepath.Join(dir, "gamma"))

	got := e.folders(dir, true)
	want := folderList{State: "exists", Path: dir, At: dir, Parent: filepath.Dir(dir), Folders: []string{"alpha", "beta"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	_, b := e.do("POST", "/api/folders", e.origin(), map[string]any{"path": dir, "browse": true}, nil)
	if strings.Contains(string(b), "secret") {
		t.Fatalf("a file shows: %s", b)
	}
	// What the line says, without the list.
	for path, state := range map[string]string{"": "empty", dir: "exists", filepath.Join(dir, "a", "b"): "new", "code/x": "bad", filepath.Join(dir, "secret.txt"): "bad"} {
		if got := e.folders(path, false); got.State != state || got.At != "" || got.Folders != nil {
			t.Errorf("%q: %+v", path, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); err == nil {
		t.Fatal("asking about a folder made it")
	}
}

func TestBrowseStartsAtHomeOrInDockerAtProjects(t *testing.T) {
	e := start(t)
	home, projects := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	old := projectsDir
	projectsDir = projects
	t.Cleanup(func() { projectsDir = old })
	for _, line := range []string{"", "~/not/there"} {
		if got := e.folders(line, true); got.At != home {
			t.Errorf("%q starts at %s", line, got.At)
		}
	}
	e.srv.Container = true
	if got := e.folders("", true); got.At != projects {
		t.Errorf("in Docker it starts at %s", got.At)
	}
}

func TestTheFolderListAnswersOnlyThePage(t *testing.T) {
	e := start(t)
	body := map[string]any{"path": "", "browse": true}
	for _, origin := range []string{"", "http://evil.example", "null"} {
		if resp, _ := e.do("POST", "/api/folders", origin, body, nil); resp.StatusCode != http.StatusForbidden {
			t.Errorf("Origin %q: %d", origin, resp.StatusCode)
		}
	}
	if resp, _ := e.hostDo("POST", "/api/folders", "evil.example", "http://evil.example", body); resp.StatusCode != http.StatusForbidden {
		t.Errorf("another Host: %d", resp.StatusCode)
	}
	if resp, _ := e.do("GET", "/api/folders", "", nil, nil); resp.StatusCode == 200 {
		t.Error("a GET answers")
	}
}

func startBuilder(t *testing.T) (*env, *builder.Builder) {
	t.Helper()
	e := start(t)
	b, err := builder.New(builder.Options{Hub: e.hub, URL: "http://" + e.host, Token: "builder-secret"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	e.srv.Builder, e.srv.BuilderToken = b, "builder-secret"
	return e, b
}

func TestTheFormMakesAMissingFolder(t *testing.T) {
	e := start(t)
	dir := filepath.Join(t.TempDir(), "code", "rust")
	resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": "Rust", "project": dir, "template": "starter"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
}

// The builder's Pi is told what the line says, and writes into it.
func TestTheFolderLineAndTheBuilder(t *testing.T) {
	e, b := startBuilder(t)
	c, _ := b.Open("factory")
	root := t.TempDir()
	tool := func(name string, body any) string {
		resp, out := e.do("POST", "/api/builder/tool/"+name, "", body, map[string]string{"Authorization": "Bearer builder-secret", "X-Rigroll-Chat": c.ID})
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", name, resp.StatusCode, out)
		}
		return string(out)
	}
	typed := filepath.Join(root, "code") + "/"
	b.SetLine(c.ID, typed)
	tool("set_folder", map[string]any{"folder": filepath.Join(root, "code")})
	if got, _ := b.Get(c.ID); got.Folder != typed {
		t.Fatalf("the owner's spelling changed: %q", got.Folder)
	}
	named := filepath.Join(root, "code", "rust")
	if out := tool("set_folder", map[string]any{"folder": named}); !strings.Contains(out, "does not exist yet") {
		t.Fatalf("set_folder: %s", out)
	}
	if got, _ := b.Get(c.ID); got.Folder != named {
		t.Fatalf("line: %q", got.Folder)
	}
	// Launch from the chat: two missing levels, and the line counts.
	tool("propose_factory", map[string]any{"name": "Rust", "folder": named, "template": "starter"})
	if _, err := os.Stat(filepath.Join(root, "code")); err == nil {
		t.Fatal("a proposal made the folder")
	}
	last := filepath.Join(root, "work", "rust")
	resp, out := e.do("POST", "/api/builder/chats/"+c.ID+"/confirm", e.origin(), map[string]string{"name": "Rust", "folder": last}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("confirm: %d %s", resp.StatusCode, out)
	}
	if _, err := os.Stat(filepath.Join(last, ".git")); err != nil || len(e.hub.Entries()) != 1 || e.hub.Entries()[0].Project != last {
		t.Fatalf("launched: %v %+v", err, e.hub.Entries())
	}
}

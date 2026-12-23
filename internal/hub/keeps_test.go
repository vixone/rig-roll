package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAHubInDockerRefusesFoldersItDoesNotKeep(t *testing.T) {
	base := t.TempDir()
	projects, source, out := filepath.Join(base, "projects"), filepath.Join(base, "rig-roll"), filepath.Join(base, "out")
	for _, d := range []string{filepath.Join(projects, "app"), source, out, projects + "-old"} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"way-out": out, "dangling": filepath.Join(base, "nothing"), "way-in": filepath.Join(projects, "app")} {
		if err := os.Symlink(to, filepath.Join(projects, link)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", base)
	user := &Hub{opt: Options{Keeps: []string{projects}}}
	dev := &Hub{opt: Options{Keeps: []string{projects, source}}}
	native := &Hub{}
	outside := []string{"~", "~/code/x", base, "/", out, projects + "-old", projects + "/../out",
		projects + "/way-out", projects + "/way-out/new", projects + "/dangling", projects + "/dangling/new"}
	for _, p := range append([]string{source, source + "/x"}, outside...) {
		if dir, _, err := user.Folder(p); err == nil || !strings.HasSuffix(err.Error(), "a factory's folder must be under "+projects+".") {
			t.Errorf("%s: %q %v, want refused", p, dir, err)
		}
	}
	for _, p := range outside {
		if _, _, err := dev.Folder(p); err == nil || !strings.HasSuffix(err.Error(), "must be under "+projects+" or "+source+".") {
			t.Errorf("development, %s: %v, want refused", p, err)
		}
	}
	for _, p := range []string{projects, projects + "/app", projects + "/new/deeper", projects + "/way-in"} {
		if _, _, err := user.Folder(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, p := range []string{source, source + "/x"} {
		if _, _, err := dev.Folder(p); err != nil {
			t.Errorf("development, %s: %v", p, err)
		}
	}
	for _, p := range append([]string{source}, outside...) {
		if _, _, err := native.Folder(p); err != nil {
			t.Errorf("natively, %s: %v", p, err)
		}
	}
	_, _, err := user.Folder("~/code/x")
	want := filepath.Join(base, "code", "x") + " cannot be used: rig-roll runs in Docker, and a factory's folder must be under " + projects + "."
	if err == nil || err.Error() != want {
		t.Fatalf("got %v\nwant %s", err, want)
	}
}

func TestCreateKeepsToTheKeptFoldersAndTellsTheTeam(t *testing.T) {
	native, src := newFolderHub(t)
	base := t.TempDir()
	projects := filepath.Join(base, "projects")
	h, err := New(Options{Home: t.TempDir(), Keeps: []string{projects}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	refused := filepath.Join(base, "code", "app")
	if _, err := h.Create(CreateRequest{Name: "Out", Project: refused, SpecDir: src}); err == nil || !strings.Contains(err.Error(), "must be under "+projects) {
		t.Fatalf("Create outside: %v", err)
	}
	if there(filepath.Dir(refused)) {
		t.Fatal("a refused folder was made")
	}
	for where, hub := range map[string]*Hub{"in Docker": h, "natively": native} {
		made, err := hub.Create(CreateRequest{Name: "In", Project: filepath.Join(projects, where), SpecDir: src})
		if err != nil {
			t.Fatal(err)
		}
		f := hub.Factory(made.ID)
		f.Say("lead", "Hello", "")
		var prompt []byte
		waitFor(t, "the Lead's prompt", func() bool {
			prompt, err = os.ReadFile(filepath.Join(f.Dir(), "run", "lead.prompt.md"))
			return err == nil
		})
		if got := strings.Contains(string(prompt), "## Where you run"); got != (where == "in Docker") {
			t.Errorf("%s: the Lead's prompt names the container: %v", where, got)
		}
	}
}

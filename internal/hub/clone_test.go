package hub

import (
	"encoding/base64"
	"encoding/pem"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/gittest"
	"rigroll/internal/pirun/pitest"
)

// deployKey is something shaped like a private key with no passphrase, or
// one with: no test hands it to a real ssh.
func deployKey(cipher string) string {
	body := "openssh-key-v1\x00\x00\x00\x00" + string(rune(len(cipher))) + cipher + "S3CRETKEYBYTES"
	return string(pem.EncodeToMemory(&pem.Block{Type: "OPENSSH PRIVATE KEY", Bytes: []byte(body)}))
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// cloneHub is a hub with the starter template that clones into a projects
// folder which is not there yet, and the folder the remotes are served from.
func cloneHub(t *testing.T) (h *Hub, remotes, projects string) {
	t.Helper()
	remotes = t.TempDir()
	gittest.Bare(t, remotes, "o/app.git")
	projects = filepath.Join(t.TempDir(), "projects")
	h, err := New(Options{Home: t.TempDir(), Projects: projects, Templates: map[string]fs.FS{"starter": os.DirFS("../../templates/starter")}, Order: []string{"starter"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h, remotes, projects
}

// leftIn are the files under dir that hold any of secrets.
func leftIn(t *testing.T, dir string, secrets ...string) (found []string) {
	t.Helper()
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			b, _ := os.ReadFile(p)
			for _, s := range secrets {
				if strings.Contains(string(b), s) {
					found = append(found, p)
				}
			}
		}
		return nil
	})
	return found
}

func TestANewTeamFromAGitAddress(t *testing.T) {
	h, remotes, projects := cloneHub(t)
	gittest.SSH(t, remotes)
	log := pitest.Use(t)
	key := deployKey("none")
	secret := strings.Split(key, "\n")[1]
	made, err := h.Create(CreateRequest{Name: "App", Template: "starter", GitSource: GitSource{Git: "git@host:o/app.git", Branch: "dev", DeployKey: strings.ReplaceAll(key, "\n", "\r\n")}})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(projects, "app")
	if made.Project != dir || !there(filepath.Join(dir, "dev.txt")) || h.Factory(made.ID) == nil {
		t.Fatalf("made %+v", made)
	}
	e := h.Entries()[0]
	if e.Project != dir || e.Git != "git@host:o/app.git" || e.Branch != "dev" {
		t.Fatalf("entry %+v", e)
	}
	// The key is rig-roll's, the owner's alone, and in no other place.
	kept := filepath.Join(h.Home(), "keys", made.ID, "deploy-key")
	if b, err := os.ReadFile(kept); err != nil || string(b) != key {
		t.Fatalf("kept key %q %v", b, err)
	}
	for p, mode := range map[string]os.FileMode{kept: 0o600, filepath.Dir(kept): 0o700, filepath.Join(h.Home(), "keys"): 0o700} {
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != mode {
			t.Errorf("%s: %v %v, want %v", p, st.Mode(), err, mode)
		}
	}
	// A member starts, so there is a prompt to look in.
	if _, err := h.Factory(made.ID).Say("lead", "Hello", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the Lead hears it", func() bool { b, _ := os.ReadFile(log); return strings.Contains(string(b), "Hello") })
	if b, _ := os.ReadFile(log); strings.Contains(string(b), secret) {
		t.Error("the key was sent to a member")
	}
	out := filepath.Join(t.TempDir(), "spec")
	if err := Export(dir, out); err != nil {
		t.Fatal(err)
	}
	if found := append(leftIn(t, projects, secret), leftIn(t, out, secret)...); len(found) != 0 {
		t.Errorf("the key is in %v", found)
	}
	if found := leftIn(t, h.Home(), secret); len(found) != 1 || found[0] != kept {
		t.Errorf("the key is in %v", found)
	}
	// Removing the factory takes its key and leaves the clone.
	if err := h.Remove(made.ID); err != nil {
		t.Fatal(err)
	}
	if there(filepath.Dir(kept)) || !there(filepath.Join(dir, "dev.txt")) {
		t.Errorf("after Remove: key folder %v, clone %v", there(filepath.Dir(kept)), there(filepath.Join(dir, "dev.txt")))
	}
}

func TestANewTeamWithAnAccessToken(t *testing.T) {
	h, remotes, projects := cloneHub(t)
	url := gittest.HTTPS(t, remotes, "s3cret-token")
	made, err := h.Create(CreateRequest{Name: "App", GitSource: GitSource{Git: url + "/o/app.git", Token: " s3cret-token\n"}})
	if err != nil {
		t.Fatal(err)
	}
	if !there(filepath.Join(projects, "app", "README.md")) || there(filepath.Join(projects, "app", "dev.txt")) {
		t.Error("not the default branch")
	}
	kept := filepath.Join(h.Home(), "keys", made.ID, "token")
	if found := append(leftIn(t, projects, "s3cret"), leftIn(t, h.Home(), "s3cret")...); len(found) != 1 || found[0] != kept {
		t.Errorf("the token is in %v", found)
	}
}

func TestAFailedCloneLeavesNothing(t *testing.T) {
	h, remotes, projects := cloneHub(t)
	gittest.SSH(t, remotes)
	key := deployKey("none")
	nothing := func(what string) {
		t.Helper()
		staged, _ := filepath.Glob(filepath.Join(h.Home(), "keys", "*"))
		if there(projects) || len(staged) != 0 || len(h.Entries()) != 0 {
			t.Errorf("%s left: projects %v, keys %v, entries %v", what, there(projects), staged, h.Entries())
		}
	}
	ssh := func(git, branch string) GitSource { return GitSource{Git: git, Branch: branch, DeployKey: key} }
	// A definition committed in the repository that cannot run.
	gittest.Bare(t, remotes, "o/broken.git")
	work := t.TempDir()
	gitOut(t, work, "clone", "-q", filepath.Join(remotes, "o", "broken.git"), "w")
	write(t, filepath.Join(work, "w", ".rig-roll", "factory", "factory.yaml"), "name: [\n")
	gitOut(t, filepath.Join(work, "w"), "add", "-f", ".rig-roll")
	gitOut(t, filepath.Join(work, "w"), "commit", "-q", "-m", "broken")
	gitOut(t, filepath.Join(work, "w"), "push", "-q")

	for _, c := range []struct {
		from GitSource
		want string
	}{
		{ssh("git@host:o/nothing.git", ""), "There is no repository"},
		{ssh("denied@host:o/app.git", ""), "The deploy key was refused"},
		{ssh("git@gone:o/app.git", ""), "cannot reach the server"},
		{ssh("git@host:o/app.git", "nope"), "no branch"},
		{ssh("git@host:o/app.git", "-x"), "not a branch name"},
		{ssh("git@host:o/broken.git", ""), "was not made"},
		{GitSource{Git: "/srv/app"}, "not a git address"},
		{GitSource{Git: "git@host:o/app.git", Token: "t"}, "For ssh, give a deploy key"},
		{GitSource{Git: "https://host/app", DeployKey: key}, "give an access token"},
		{GitSource{Git: "https://host/app", Token: "a b"}, "one line"},
		{GitSource{Git: "git@host:o/app.git", DeployKey: "ssh-ed25519 AAAA me"}, "not a private key"},
		{GitSource{Git: "git@host:o/app.git", DeployKey: deployKey("aes256-ctr")}, "passphrase"},
		{GitSource{Git: "git@host:o/app.git", DeployKey: string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Headers: map[string]string{"Proc-Type": "4,ENCRYPTED"}, Bytes: []byte(base64.StdEncoding.EncodeToString([]byte("x")))}))}, "passphrase"},
	} {
		made, err := h.Create(CreateRequest{Name: "App", GitSource: c.from})
		if made != nil || err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "S3CRET") {
			t.Errorf("%s %s: %+v %v, want %q", c.from.Git, c.from.Branch, made, err, c.want)
		}
		nothing(c.want)
	}
	for _, req := range []CreateRequest{
		{GitSource: GitSource{Git: "git@host:o/app.git"}},
		{Name: "App", Template: "none", GitSource: GitSource{Git: "git@host:o/app.git"}},
		{Name: "App", Project: t.TempDir(), GitSource: GitSource{Git: "git@host:o/app.git"}},
		{Name: "App", Project: t.TempDir(), GitSource: GitSource{Branch: "dev"}},
	} {
		if _, err := h.Create(req); err == nil {
			t.Errorf("%+v was made", req)
		}
		nothing("a bad request")
	}

	// No room: git stops half way through.
	bin := t.TempDir()
	write(t, filepath.Join(bin, "git"), "#!/bin/sh\nfor a; do last=$a; done\nmkdir -p \"$last/.git\" && echo half > \"$last/.git/pack\"\necho 'fatal: write error: No space left on device' >&2\nexit 128\n")
	os.Chmod(filepath.Join(bin, "git"), 0o755)
	path := os.Getenv("PATH")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	if _, err := h.Create(CreateRequest{Name: "App", GitSource: ssh("git@host:o/app.git", "")}); err == nil || !strings.Contains(err.Error(), "no room left") {
		t.Errorf("no room: %v", err)
	}
	nothing("no room")
	os.Setenv("PATH", path)

	// A folder that is there already is not touched.
	mine := filepath.Join(projects, "app", "mine.txt")
	write(t, mine, "mine\n")
	if _, err := h.Create(CreateRequest{Name: "App", GitSource: ssh("git@host:o/app.git", "")}); err == nil || !strings.Contains(err.Error(), "is there already") {
		t.Errorf("existing folder: %v", err)
	}
	if b, _ := os.ReadFile(mine); string(b) != "mine\n" || len(h.Entries()) != 0 {
		t.Error("the folder was changed")
	}
}

func TestACloneUnderWayKeepsItsFolderAndStopsWithTheHub(t *testing.T) {
	h, _, projects := cloneHub(t)
	bin, started := t.TempDir(), filepath.Join(t.TempDir(), "started")
	write(t, filepath.Join(bin, "git"), "#!/bin/sh\n: > '"+started+"'\nsleep 60\n")
	os.Chmod(filepath.Join(bin, "git"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	req := CreateRequest{Name: "App", GitSource: GitSource{Git: "https://host/app.git", Token: "t0ken"}}
	done := make(chan error)
	go func() { _, err := h.Create(req); done <- err }()
	waitFor(t, "git runs", func() bool { return there(started) })
	if _, err := h.Create(req); err == nil || !strings.Contains(err.Error(), "being cloned") {
		t.Errorf("the same address meanwhile: %v", err)
	}
	dir := filepath.Join(projects, "app")
	if _, err := h.Create(CreateRequest{Name: "Folder", Project: dir}); err == nil || !strings.Contains(err.Error(), "cloning into") {
		t.Errorf("its folder meanwhile: %v", err)
	}
	h.Close()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "stopping") {
		t.Errorf("the clone: %v", err)
	}
	if staged, _ := filepath.Glob(filepath.Join(h.Home(), "keys", "*")); there(projects) || len(staged) != 0 {
		t.Errorf("left: %v %v", there(projects), staged)
	}
}

func TestStartSweepsAKeyADeadCloneLeft(t *testing.T) {
	h, _, _ := cloneHub(t)
	dead := filepath.Join(h.Home(), "keys", ".new-999999999-1", "token")
	write(t, dead, "old")
	h.Start()
	if there(filepath.Dir(dead)) {
		t.Error("the key a dead process staged is still there")
	}
}

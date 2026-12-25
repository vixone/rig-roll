package worktree

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/gittest"
)

func TestGitAddresses(t *testing.T) {
	for in, name := range map[string]string{
		"https://github.com/owner/app.git":    "app",
		" https://host:8443/a/b/My.App/ ":     "My.App",
		"ssh://git@host:2222/owner/app.git":   "app",
		"git@github.com:owner/app.git":        "app",
		"git@host:app":                        "app",
		"https://host/owner/-we%20ird%3B.git": "we-ird",
	} {
		a, err := ParseAddress(in)
		if err != nil || a.Name != name || a.SSH == strings.HasPrefix(strings.TrimSpace(in), "https") {
			t.Errorf("%q: %+v %v, want %s", in, a, err, name)
		}
	}
	for _, in := range []string{"", "/srv/app", "app", "file:///srv/app", "http://host/app", "git://host/app", "ext::sh -c id",
		"-oProxyCommand=id", "--upload-pack=id", "ssh://-oProxyCommand=id/app", "git@-host:app", "https://host", "https://host/..",
		"https://host/app?token=s3cret", "https://ho=st/app", "host:owner/app",
		"https://s3cret@host/app", "https://me:s3cret@host/app", "ssh://git:s3cret@host/app"} {
		if a, err := ParseAddress(in); err == nil {
			t.Errorf("%q was taken: %+v", in, a)
		} else if strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%q: the error says the password: %v", in, err)
		}
	}
}

func address(t *testing.T, s string) Address {
	t.Helper()
	a, err := ParseAddress(s)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestCloneOverSSHAndItsPlainReasons(t *testing.T) {
	root := t.TempDir()
	gittest.Bare(t, root, "o/app.git")
	log := gittest.SSH(t, root)
	ctx := context.Background()
	for branch, devFile := range map[string]bool{"": false, "dev": true} {
		dir := filepath.Join(t.TempDir(), "app")
		if err := Clone(ctx, address(t, "git@host:o/app.git"), branch, dir, Access{}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "dev.txt")); (err == nil) != devFile {
			t.Errorf("branch %q: dev.txt %v", branch, err)
		}
	}
	// A deploy key: ssh takes it and nothing else of the owner's.
	keys := filepath.Join(t.TempDir(), "my keys")
	acc := Access{KeyFile: filepath.Join(keys, "deploy-key"), KnownHosts: filepath.Join(keys, "known_hosts")}
	if err := Clone(ctx, address(t, "ssh://git@host/o/app.git"), "", filepath.Join(t.TempDir(), "app"), acc); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(log)
	for _, want := range []string{"-F\nnone\n-i\n" + acc.KeyFile + "\n", "IdentitiesOnly=yes", "IdentityAgent=none", "BatchMode=yes", "StrictHostKeyChecking=accept-new", `UserKnownHostsFile="` + acc.KnownHosts + `"`} {
		if !strings.Contains(string(args), want) {
			t.Errorf("ssh did not get %q:\n%s", want, args)
		}
	}

	for _, c := range []struct{ address, branch, want string }{
		{"git@host:o/nothing.git", "", "There is no repository at git@host:o/nothing.git"},
		{"denied@host:o/app.git", "", "No access to denied@host:o/app.git"},
		{"git@gone:o/app.git", "", "cannot reach the server"},
		{"git@host:o/app.git", "nope", `has no branch "nope"`},
		{"git@host:o/app.git", "v1", `"v1" is a tag`},
	} {
		err := Clone(ctx, address(t, c.address), c.branch, filepath.Join(t.TempDir(), "x"), Access{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: %v, want %q", c.address, c.branch, err, c.want)
		}
	}

	run(t, root, "init", "-q", "--bare", "empty.git")
	if err := Clone(ctx, address(t, "git@host:empty.git"), "", filepath.Join(t.TempDir(), "x"), Access{}); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("empty repository: %v", err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if err := Clone(stopped, address(t, "git@host:o/app.git"), "", filepath.Join(t.TempDir(), "x"), Access{}); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Errorf("stopped: %v", err)
	}
}

func TestCloneOverHTTPSWithAToken(t *testing.T) {
	root := t.TempDir()
	gittest.Bare(t, root, "app.git")
	url := gittest.HTTPS(t, root, "s3cret-token")
	secrets := t.TempDir()
	token, wrong := filepath.Join(secrets, "token"), filepath.Join(secrets, "wrong")
	os.WriteFile(token, []byte("s3cret-token"), 0o600)
	os.WriteFile(wrong, []byte("s3cret-wrong"), 0o600)
	dir := filepath.Join(t.TempDir(), "app")
	if err := Clone(context.Background(), address(t, url+"/app.git"), "", dir, Access{TokenFile: token}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if strings.Contains(string(cfg), "s3cret") || strings.Contains(string(cfg), "credential") {
		t.Errorf("the token is in the config:\n%s", cfg)
	}
	for file, want := range map[string]string{"": "give an access token", wrong: "The access token was refused"} {
		err := Clone(context.Background(), address(t, url+"/app.git"), "", filepath.Join(t.TempDir(), "x"), Access{TokenFile: file})
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("token file %q: %v, want %q", file, err, want)
		}
	}
}

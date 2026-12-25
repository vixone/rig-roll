package gittest

import (
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Bare makes a bare repository at root/path with the branch main (README.md),
// the branch dev (also dev.txt) and the tag v1. path ends in .git.
func Bare(t testing.TB, root, path string) {
	t.Helper()
	src := t.TempDir()
	Repo(t, src)
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
		cmd.Dir, cmd.Env = dir, env()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run(src, "tag", "v1")
	run(src, "checkout", "-q", "-b", "dev")
	if err := os.WriteFile(filepath.Join(src, "dev.txt"), []byte("dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(src, "add", ".")
	run(src, "commit", "-q", "-m", "dev")
	run(src, "checkout", "-q", "main")
	run(root, "clone", "-q", "--bare", src, path)
}

// SSH puts a stand-in ssh first on the PATH that serves the repositories
// under root, and returns the file its arguments are noted in. The user
// "denied" is refused, and the host "gone" is not found.
func SSH(t *testing.T, root string) (log string) {
	t.Helper()
	bin := t.TempDir()
	log = filepath.Join(bin, "args")
	script := `#!/bin/sh
printf '%s\n' "$@" >> '` + log + `'
for a; do
  case "$a" in
    denied@*) echo "denied@host: Permission denied (publickey)." >&2; exit 255 ;;
    *@gone) echo "ssh: Could not resolve hostname gone: nodename nor servname provided" >&2; exit 255 ;;
  esac
  last=$a
done
eval "set -- $last"
exec git "${1#git-}" '` + root + `'/"${2#/}"
`
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	// The developer's own ssh and git settings stay out.
	t.Setenv("GIT_SSH_COMMAND", "")
	os.Unsetenv("GIT_SSH_COMMAND")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	return log
}

// HTTPS serves the repositories under root over TLS, to whoever gives token
// as the password of x-access-token (an empty token asks for none), and
// returns the server's address. git is told not to check its certificate.
func HTTPS(t *testing.T, root, token string) string {
	t.Helper()
	out, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Skip("git is not installed")
	}
	backend := &cgi.Handler{Path: filepath.Join(strings.TrimSpace(string(out)), "git-http-backend"),
		Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}}
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, _ := r.BasicAuth(); token != "" && (user != "x-access-token" || pass != token) {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	t.Setenv("GIT_SSL_NO_VERIFY", "true")
	t.Setenv("NO_PROXY", "127.0.0.1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	return ts.URL
}

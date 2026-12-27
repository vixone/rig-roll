package worktree

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"rigroll/internal/gittest"
)

// commit writes one file in the checkout at dir and commits it.
func commit(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", name)
	run(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", name)
	return run(t, dir, "rev-parse", "HEAD")
}

func TestFetchPushAndForwardNeverByForce(t *testing.T) {
	root := t.TempDir()
	gittest.Bare(t, root, "app.git")
	bare := filepath.Join(root, "app.git")
	url := gittest.HTTPS(t, root, "s3cret-token")
	run(t, bare, "config", "http.receivepack", "true")
	token := filepath.Join(t.TempDir(), "token")
	os.WriteFile(token, []byte("s3cret-token"), 0o600)
	a := address(t, url+"/app.git")
	acc := Access{TokenFile: token}
	ctx := context.Background()
	mine, theirs := filepath.Join(t.TempDir(), "mine"), filepath.Join(t.TempDir(), "theirs")
	for _, d := range []string{mine, theirs} {
		if err := Clone(ctx, a, "", d, acc); err != nil {
			t.Fatal(err)
		}
	}
	if o, err := OriginAddress(mine); err != nil || o.URL != a.URL {
		t.Fatalf("origin: %+v %v", o, err)
	}
	if got, err := Fetch(ctx, mine, a, acc, "nothing"); got != "" || err != nil {
		t.Errorf("a missing branch: %q %v", got, err)
	}

	first := commit(t, mine, "one.txt")
	if err := Push(ctx, mine, a, acc, first, "main"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, bare, "rev-parse", "main"); got != first {
		t.Errorf("sent %s, the address has %s", first, got)
	}

	// Theirs does not have it: refused, and nothing is overwritten.
	other := commit(t, theirs, "two.txt")
	var re *RemoteError
	if err := Push(ctx, theirs, a, acc, other, "main"); !errors.As(err, &re) || re.Kind != Rejected {
		t.Errorf("push of diverged work: %v", err)
	}
	if got := run(t, bare, "rev-parse", "main"); got != first {
		t.Errorf("the address moved to %s", got)
	}

	got, err := Fetch(ctx, theirs, a, acc, "main")
	if err != nil || got != first {
		t.Fatalf("fetch: %q %v", got, err)
	}
	if err := Forward(theirs, got); err == nil {
		t.Error("moved forward although both sides have commits")
	}
	if err := MergeCommit(theirs, got, "main at the address"); err != nil {
		t.Fatal(err)
	}
	if !Contains(theirs, "main", first) || !Contains(theirs, "main", other) {
		t.Error("a commit was lost in the merge")
	}

	// A wrong key and no connection are told apart.
	os.WriteFile(token, []byte("s3cret-wrong"), 0o600)
	err = Push(ctx, mine, a, acc, first, "other")
	if !errors.As(err, &re) || re.Kind != Refused {
		t.Errorf("wrong token: %v", err)
	}
	gone := address(t, "https://127.0.0.1:1/app.git")
	if _, err := Fetch(ctx, mine, gone, acc, "main"); !errors.As(err, &re) || re.Kind != Unreachable {
		t.Errorf("unreachable: %v", err)
	}
}

// Nothing is pushed here: remoteKind sorts what git said into a kind of
// failure.
func TestPushOverSSHSaysWhyItWasRefused(t *testing.T) {
	for said, kind := range map[string]RemoteKind{
		"ERROR: The key you are authenticating with has been marked as read only.\nfatal: Could not read from remote repository.":                          Refused,
		"git@host: Permission denied (publickey).\nfatal: Could not read from remote repository.":                                                          Refused,
		"remote: error: GH006: Protected branch update failed.\n ! [remote rejected] main -> main (protected branch hook declined)\nerror: failed to push": Refused,
		" ! [rejected]        abc -> main (fetch first)\nerror: failed to push some refs":                                                                  Rejected,
		"ssh: Could not resolve hostname gone: nodename nor servname provided\nfatal: Could not read from remote repository.":                              Unreachable,
		"ssh: connect to host x port 22: Connection refused":                                                                                               Unreachable,
		"error: RPC failed; curl 56 Recv failure: Connection reset by peer\nfatal: the remote end hung up unexpectedly":                                    Unreachable,
	} {
		if got := remoteKind(said); got != kind {
			t.Errorf("%q: %v, want %v", said, got, kind)
		}
	}
}

func TestBranchNames(t *testing.T) {
	for _, ok := range []string{"main", "team/work", "v2.x"} {
		if err := CheckBranchName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-f", "+main", "a b", "a..b", "a:b", "refs/heads/x", "HEAD", "@", "a^", "a/"} {
		if err := CheckBranchName(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

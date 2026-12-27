package main

import (
	"os"
	"strings"
	"testing"
)

// Started by up in TestUpHandsItsFlagsToServe, the test binary only notes
// what it was asked to run.
func init() {
	if out := os.Getenv("RIGROLL_TEST_UP_ARGS"); out != "" && len(os.Args) > 1 && os.Args[1] == "serve" {
		os.WriteFile(out, []byte(strings.Join(os.Args[2:], "\n")), 0o600)
		os.Exit(0)
	}
}

// What up is given reaches the server it starts, all but --no-open.
func TestUpHandsItsFlagsToServe(t *testing.T) {
	models := []string{"--model", "a/one", "--strong-model", "a/two", "--review-model", "a/three"}
	for _, args := range [][]string{
		append([]string{"--port", "4611", "--no-open"}, models...),
		{"--listen", "127.0.0.1:4612", "--allow-host", "127.0.0.1:4613", "--no-open"},
	} {
		t.Setenv("RIGROLL_HOME", t.TempDir())
		out := t.TempDir() + "/args"
		t.Setenv("RIGROLL_TEST_UP_ARGS", out)
		if err := up(args); err == nil || !strings.Contains(err.Error(), "The server stopped at once") {
			t.Fatalf("%v: %v", args, err)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		want, err := parseServe("up", args)
		if err != nil {
			t.Fatal(err)
		}
		got, err := parseServe("serve", strings.Split(string(b), "\n"))
		if err != nil {
			t.Fatalf("serve refused %q: %v", b, err)
		}
		if got.port != want.port || got.listen != want.listen || got.allow != want.allow ||
			got.model != want.model || got.strong != want.strong || got.review != want.review {
			t.Errorf("up %v started serve %q", args, b)
		}
	}
	if _, err := parseServe("serve", []string{"--no-open"}); err == nil {
		t.Error("serve took --no-open")
	}
}

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

// The test's images have names of their own, and cleaning up removes what
// this run made and no more. Docker is a script that notes what it is asked.
func TestImageCleanUp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in docker is a shell script")
	}
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(`#!/bin/sh
echo "$*" >> '`+calls+`'
case "$1" in images) printf 'sha256:aa\nsha256:bb\nsha256:aa\n';; esac
`), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	for _, kept := range []bool{false, true} {
		os.Remove(calls)
		work, tries, *keep = t.TempDir(), nil, kept
		for _, p := range []string{"rigroll-test-a", "rigroll-test-b"} {
			tr, err := newTry(&try{dir: work, project: p, files: []string{"compose.yaml"}})
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(tr.files[len(tr.files)-1])
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), "image: "+p+":test\n") || strings.Contains(string(b), "rig-roll:local") {
				t.Fatalf("the image file of %s:\n%s", p, b)
			}
		}
		if err := cleanUp(); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(calls)
		_, err := os.Stat(work)
		if kept {
			if len(got) != 0 || err != nil {
				t.Fatalf("-keep: the clone %v, docker was asked:\n%s", err, got)
			}
			continue
		}
		if !os.IsNotExist(err) {
			t.Fatalf("the clone is still there: %v", err)
		}
		var want string
		for _, p := range []string{"rigroll-test-a", "rigroll-test-b"} {
			want += "compose -p " + p + " -f compose.yaml -f " + filepath.Join(work, p+".image.yaml") + " down -v\n" +
				"images -a -q --no-trunc --filter label=com.docker.compose.project=" + p + "\n" +
				"image rm sha256:aa\nimage rm sha256:bb\n"
		}
		if string(got) != want {
			t.Fatalf("docker was asked:\n%s\nwant:\n%s", got, want)
		}
	}
	*keep = false
}

package factory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestTheLeadsFilesWaitForThePhone(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	const limit = 100
	for name, text := range map[string]string{"plan.md": "the plan", "empty.md": "", "big.md": strings.Repeat("x", limit+1)} {
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	}
	if _, err := f.CreateTaskIn(f.Lead(), "Design", "Design it.", "", "backlog"); err != nil {
		t.Fatal(err)
	}
	say := func(member, path, about string, limit int, want ...string) {
		t.Helper()
		// A relative path would be from the member's own folder.
		got, err := f.SendFile(member, filepath.Join(dir, path), "the design", about, limit)
		if err != nil {
			got = err.Error()
		}
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Fatalf("send_file %s by %s about %q: %q lacks %q", path, member, about, got, w)
			}
		}
	}

	say("lead", "plan.md", "T-1", limit, "on T-1", "also being sent to the owner's phone")
	it := item(t, f, "T-1")
	last := it.Blocks[len(it.Blocks)-1]
	if last.Text != "the design" || len(last.Files) != 1 || !strings.HasSuffix(last.Files[0], "plan.md") {
		t.Fatalf("on the task: %+v", last)
	}

	// It waits over a restart, and can be read.
	f.Close()
	f = open(t, dir)
	files := f.PhoneFiles()
	if len(files) != 1 || files[0].Caption != "the design" || files[0].Ref == "" {
		t.Fatalf("waiting: %+v", files)
	}
	if data, err := f.ReadPhoneFile(files[0].Path, limit); err != nil || string(data) != "the plan" {
		t.Fatalf("read: %q %v", data, err)
	}
	if data, err := f.ReadPhoneFile(files[0].Path, 3); err != nil || len(data) != 4 {
		t.Fatalf("a file over the limit is read no further: %q %v", data, err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(outside, []byte("x"), 0o644)
	for _, path := range []string{outside, dir, filepath.Join(dir, "no.md")} {
		if _, err := f.ReadPhoneFile(path, limit); err == nil {
			t.Fatalf("%s was read for the phone", path)
		}
	}
	if err := f.PhoneFileSent(files[0].Ref); err != nil || len(f.PhoneFiles()) != 0 {
		t.Fatalf("after it was taken: %v %+v", err, f.PhoneFiles())
	}

	// Who and what does not go to the phone.
	say("builder", "plan.md", "T-1", limit, "does not go to the owner's phone", "only the Lead's")
	say("lead", "plan.md", "", 0, "in your live session", "does not go to a phone")
	say("lead", "plan.md", "T-99", limit, "There is no item T-99.")
	say("lead", ".", "", limit, "is not a file")
	if got := f.PhoneFiles(); len(got) != 0 {
		t.Fatalf("lined up: %+v", got)
	}

	// The phone gets a line in place of these, so they are lined up too.
	say("lead", "empty.md", "", limit, "since it is empty", "one line")
	say("lead", "big.md", "", limit, "since it is larger than", "one line")
	var names []string
	for _, x := range f.PhoneFiles() {
		names = append(names, filepath.Base(x.Path))
	}
	if !slices.Equal(names, []string{"empty.md", "big.md"}) {
		t.Fatalf("lined up: %v", names)
	}

	f.mu.Lock()
	err := f.archive("T-1")
	f.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	say("lead", "plan.md", "T-1", limit, "archive")
}
